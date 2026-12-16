package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/auth"
	"github.com/kmsitcomputer/primeclassy-go/internal/cryptox"
)

const googleFlowCookie = "pc_go_oauth"

var (
	googleTokenEndpoint    = "https://oauth2.googleapis.com/token"
	googleUserInfoEndpoint = "https://openidconnect.googleapis.com/v1/userinfo"
)

// Google OAuth browser redirects (GoogleAuthController). The routes use the SPA's
// session so the OAuth state survives redirect → callback. Config resolution is
// agent → global row → .env fallback, exactly like GoogleAuthConfigService.

func randomToken(n int) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	out := make([]byte, n)
	for i := range out {
		v, _ := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		out[i] = alphabet[v.Int64()]
	}
	return string(out)
}

type googleSettings struct {
	IsEnabled    bool
	ClientID     string
	ClientSecret string
	RedirectURI  string
	FrontendURL  string
}

func (g googleSettings) configured() bool {
	return g.IsEnabled && g.ClientID != "" && g.ClientSecret != ""
}

func (s *Server) googleResolvedForAgent(agentID int64) googleSettings {
	// agent-scoped row first
	if agentID > 0 {
		var clientID, clientSecret string
		row := s.database.QueryRow(`SELECT client_id, client_secret FROM agent_google_auth_configs
			WHERE agent_id = ?`, agentID)
		if err := row.Scan(&clientID, &clientSecret); err == nil && clientID != "" {
			return googleSettings{IsEnabled: true, ClientID: clientID, ClientSecret: clientSecret}
		}
	}
	// global single row (SINGLE_ROW_ID = 1)
	var enabled bool
	var clientID, clientSecret string
	row := s.database.QueryRow(`SELECT is_enabled, client_id, client_secret
		FROM google_auth_settings WHERE id = 1`)
	if err := row.Scan(&enabled, &clientID, &clientSecret); err == nil && clientID != "" {
		return googleSettings{IsEnabled: enabled, ClientID: clientID, ClientSecret: clientSecret}
	}
	// .env fallback
	return googleSettings{
		IsEnabled:    os.Getenv("GOOGLE_CLIENT_ID") != "",
		ClientID:     os.Getenv("GOOGLE_CLIENT_ID"),
		ClientSecret: os.Getenv("GOOGLE_CLIENT_SECRET"),
		FrontendURL:  os.Getenv("GOOGLE_FRONTEND_URL"),
	}
}

func googleFrontendBase() string {
	return strings.TrimRight(os.Getenv("GOOGLE_FRONTEND_URL"), "/")
}

func (s *Server) googleToSpa(w http.ResponseWriter, r *http.Request, path string, query url.Values) {
	http.Redirect(w, r, googleFrontendBase()+path+"?"+query.Encode(), http.StatusFound)
}

func googlePathFor(mode string) string {
	switch mode {
	case "register":
		return "/register"
	case "link":
		return "/profile"
	default:
		return "/login"
	}
}

// handleGoogleRedirect ports GoogleAuthController::redirect. Mode-specific gates
// (link session eligibility, register referral chain) run BEFORE the configuration
// check — the reference fails fast exactly in that order.
func (s *Server) handleGoogleRedirect(w http.ResponseWriter, r *http.Request) {
	mode := r.URL.Query().Get("mode")
	switch mode {
	case "register", "link", "login":
	default:
		mode = "login"
	}
	referral := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("referral_code")))

	if mode == "link" {
		// Explicit link requires an eligible konsumen session (web guard).
		actor := UserFrom(r.Context())
		eligible := actor != nil && actor.Status == "active" && actor.Role == "konsumen"
		if !eligible {
			s.googleToSpa(w, r, googlePathFor(mode), url.Values{"google_error": {"login_required"}})
			return
		}
	} else if mode == "register" {
		// Fail fast on the registration chain BEFORE sending the user to Google.
		if referral != "" {
			var cnt int
			_ = s.database.QueryRow(`SELECT COUNT(*) FROM users u JOIN roles r ON r.id = u.role_id
				WHERE r.slug IN ('agen','korsal','korsal-kurir-sub','sales','sales-kurir-sub','sales-kurir') AND u.status = 'active'
				AND u.referral_code = ?`, referral).Scan(&cnt)
			if cnt == 0 {
				s.googleToSpa(w, r, googlePathFor(mode), url.Values{"google_error": {"invalid_referral"}})
				return
			}
		} else {
			var agentID sql.NullInt64
			_ = s.database.QueryRow(`SELECT u.agent_id FROM users u JOIN roles r ON r.id = u.role_id
				WHERE r.slug = 'agen' AND u.status = 'active' AND u.agent_id IS NOT NULL
				ORDER BY u.id LIMIT 1`).Scan(&agentID)
			if !agentID.Valid {
				s.googleToSpa(w, r, googlePathFor(mode), url.Values{"google_error": {"default_agent_unavailable"}})
				return
			}
		}
	}

	settings := s.googleResolvedForAgent(0)
	if !settings.configured() {
		s.googleToSpa(w, r, googlePathFor(mode), url.Values{"google_error": {"not_configured"}})
		return
	}
	redirectURI := settings.RedirectURI
	if redirectURI == "" {
		redirectURI = strings.TrimRight(s.cfg.PublicURL, "/") + "/api/v1/auth/google/callback"
	}
	if redirectURI == "/api/v1/auth/google/callback" {
		redirectURI = strings.TrimRight(os.Getenv("APP_URL"), "/") + "/api/v1/auth/google/callback"
	}
	flow, err := beginGoogleFlow(mode, referral)
	if err != nil {
		s.googleToSpa(w, r, googlePathFor(mode), url.Values{"google_error": {"provider_error"}})
		return
	}
	if mode == "link" {
		if actor := UserFrom(r.Context()); actor != nil {
			flow.LinkUserID = actor.ID
		}
	}
	flow.RedirectURI = redirectURI
	sealed, err := sealGoogleFlow(s.cfg.AppKey, flow)
	if err != nil {
		s.googleToSpa(w, r, googlePathFor(mode), url.Values{"google_error": {"provider_error"}})
		return
	}
	s.writeGoogleFlowCookie(w, sealed)
	http.Redirect(w, r, flow.authorizationURL(settings.ClientID), http.StatusFound)
}

// handleGoogleCallback completes the authorization code flow and opens a session.
func (s *Server) handleGoogleCallback(w http.ResponseWriter, r *http.Request) {
	flow, ok := openGoogleFlow(s.cfg.AppKey, googleFlowCookieValue(r), time.Now())
	s.clearGoogleFlowCookie(w)
	if !ok {
		s.googleToSpa(w, r, "/login", url.Values{"google_error": {"invalid_state"}})
		return
	}
	path := googlePathFor(flow.Mode)
	if reason := strings.TrimSpace(r.URL.Query().Get("error")); reason != "" {
		code := "provider_error"
		if reason == "access_denied" {
			code = "google_denied"
		}
		s.googleToSpa(w, r, path, url.Values{"google_error": {code}})
		return
	}
	if subtle.ConstantTimeCompare([]byte(flow.State), []byte(r.URL.Query().Get("state"))) != 1 {
		s.googleToSpa(w, r, path, url.Values{"google_error": {"invalid_state"}})
		return
	}
	settings := s.googleResolvedForAgent(0)
	secret, err := settings.secret(s.cfg.AppKey)
	if err != nil || !settings.configured() {
		s.googleToSpa(w, r, path, url.Values{"google_error": {"not_configured"}})
		return
	}
	account, err := exchangeGoogleCode(r.Context(), settings.ClientID, secret, flow, r.URL.Query().Get("code"))
	if err != nil {
		s.googleToSpa(w, r, path, url.Values{"google_error": {"provider_error"}})
		return
	}
	account.Mode = flow.Mode
	account.Referral = flow.Referral
	account.LinkUserID = flow.LinkUserID
	user, flag, err := s.identity.ConsumeGoogle(r.Context(), account, clientMetaFrom(r.Context()))
	if err != nil {
		var failure *auth.GoogleFailure
		if errors.As(err, &failure) {
			s.googleToSpa(w, r, path, url.Values{"google_error": {failure.Code}})
			return
		}
		s.googleToSpa(w, r, path, url.Values{"google_error": {"provider_error"}})
		return
	}
	if flag == "linked" {
		s.googleToSpa(w, r, "/profile", url.Values{"google": {"linked"}})
		return
	}
	session, err := s.sessions.Rotate(r.Context(), SessionFrom(r.Context()), &user.ID)
	if err != nil {
		s.googleToSpa(w, r, path, url.Values{"google_error": {"provider_error"}})
		return
	}
	s.sessions.WriteCookies(w, session)
	dest := "/dashboard"
	if user.Role == auth.RoleKonsumen {
		dest = "/"
	}
	http.Redirect(w, r, dest, http.StatusFound)
}

func (g googleSettings) secret(appKey string) (string, error) {
	secret := strings.TrimSpace(g.ClientSecret)
	if strings.HasPrefix(secret, "eyJ") {
		plain, err := cryptox.DecryptString(appKey, secret)
		if err != nil {
			return "", err
		}
		secret = strings.TrimSpace(plain)
	}
	if secret == "" {
		return "", cryptox.ErrDecrypt
	}
	return secret, nil
}

type googleFlow struct {
	State       string `json:"state"`
	Nonce       string `json:"nonce"`
	Verifier    string `json:"verifier"`
	Mode        string `json:"mode"`
	Referral    string `json:"referral"`
	RedirectURI string `json:"redirect_uri"`
	LinkUserID  int64  `json:"link_user_id"`
	Expires     int64  `json:"expires"`
}

func beginGoogleFlow(mode, referral string) (googleFlow, error) {
	state, err := randomSecret(32)
	if err != nil {
		return googleFlow{}, err
	}
	nonce, err := randomSecret(32)
	if err != nil {
		return googleFlow{}, err
	}
	verifier, err := randomSecret(48)
	if err != nil {
		return googleFlow{}, err
	}
	return googleFlow{
		State: state, Nonce: nonce, Verifier: verifier, Mode: mode, Referral: referral,
		Expires: time.Now().Add(10 * time.Minute).Unix(),
	}, nil
}

func randomSecret(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func (f googleFlow) authorizationURL(clientID string) string {
	sum := sha256.Sum256([]byte(f.Verifier))
	q := url.Values{}
	q.Set("client_id", clientID)
	q.Set("redirect_uri", f.RedirectURI)
	q.Set("response_type", "code")
	q.Set("scope", "openid email profile")
	q.Set("state", f.State)
	q.Set("nonce", f.Nonce)
	q.Set("code_challenge", base64.RawURLEncoding.EncodeToString(sum[:]))
	q.Set("code_challenge_method", "S256")
	q.Set("prompt", "select_account")
	return "https://accounts.google.com/o/oauth2/v2/auth?" + q.Encode()
}

func sealGoogleFlow(appKey string, flow googleFlow) (string, error) {
	if strings.TrimSpace(appKey) == "" {
		return "", cryptox.ErrDecrypt
	}
	body, err := json.Marshal(flow)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, []byte(appKey))
	mac.Write(body)
	return base64.RawURLEncoding.EncodeToString(body) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

func openGoogleFlow(appKey, sealed string, now time.Time) (googleFlow, bool) {
	parts := strings.Split(sealed, ".")
	if len(parts) != 2 || strings.TrimSpace(appKey) == "" {
		return googleFlow{}, false
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return googleFlow{}, false
	}
	got, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return googleFlow{}, false
	}
	mac := hmac.New(sha256.New, []byte(appKey))
	mac.Write(body)
	if subtle.ConstantTimeCompare(got, mac.Sum(nil)) != 1 {
		return googleFlow{}, false
	}
	var flow googleFlow
	if err := json.Unmarshal(body, &flow); err != nil || flow.State == "" || flow.Verifier == "" {
		return googleFlow{}, false
	}
	if flow.Expires < now.Unix() {
		return googleFlow{}, false
	}
	return flow, true
}

func (s *Server) writeGoogleFlowCookie(w http.ResponseWriter, value string) {
	http.SetCookie(w, &http.Cookie{
		Name: googleFlowCookie, Value: value, Path: "/", MaxAge: 600,
		HttpOnly: true, Secure: s.cfg.Session.Secure, SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearGoogleFlowCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: googleFlowCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.cfg.Session.Secure, SameSite: http.SameSiteLaxMode,
	})
}

func googleFlowCookieValue(r *http.Request) string {
	cookie, err := r.Cookie(googleFlowCookie)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func exchangeGoogleCode(ctx context.Context, clientID, clientSecret string, flow googleFlow, code string) (auth.GoogleAccount, error) {
	if strings.TrimSpace(code) == "" {
		return auth.GoogleAccount{}, cryptox.ErrDecrypt
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("client_id", clientID)
	form.Set("client_secret", clientSecret)
	form.Set("redirect_uri", flow.RedirectURI)
	form.Set("code_verifier", flow.Verifier)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, googleTokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return auth.GoogleAccount{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	client := &http.Client{Timeout: 10 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return auth.GoogleAccount{}, err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		return auth.GoogleAccount{}, cryptox.ErrDecrypt
	}
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &token); err != nil || token.AccessToken == "" {
		return auth.GoogleAccount{}, cryptox.ErrDecrypt
	}
	infoReq, err := http.NewRequestWithContext(ctx, http.MethodGet, googleUserInfoEndpoint, nil)
	if err != nil {
		return auth.GoogleAccount{}, err
	}
	infoReq.Header.Set("Authorization", "Bearer "+token.AccessToken)
	infoRes, err := client.Do(infoReq)
	if err != nil {
		return auth.GoogleAccount{}, err
	}
	defer infoRes.Body.Close()
	infoBody, _ := io.ReadAll(io.LimitReader(infoRes.Body, 1<<20))
	if infoRes.StatusCode != http.StatusOK {
		return auth.GoogleAccount{}, cryptox.ErrDecrypt
	}
	var profile struct {
		Sub           string `json:"sub"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
	}
	if err := json.Unmarshal(infoBody, &profile); err != nil {
		return auth.GoogleAccount{}, err
	}
	return auth.GoogleAccount{Subject: profile.Sub, Email: profile.Email, EmailVerified: profile.EmailVerified, Name: profile.Name}, nil
}
