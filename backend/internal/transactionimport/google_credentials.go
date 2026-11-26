package transactionimport

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	googleSheetsReadOnlyScope = "https://www.googleapis.com/auth/spreadsheets.readonly"
	googleOAuthTokenURL       = "https://oauth2.googleapis.com/token"
)

// ServiceAccountReadOnlyCredentials mints only the Sheets read-only scope. It
// rejects loose or symlinked key files and never falls back to exporter tokens.
type ServiceAccountReadOnlyCredentials struct {
	Path       string
	HTTPClient *http.Client

	mu        sync.Mutex
	token     string
	expiresAt time.Time
}

type googleServiceAccountKey struct {
	ClientEmail  string `json:"client_email"`
	PrivateKeyID string `json:"private_key_id"`
	PrivateKey   string `json:"private_key"`
	TokenURI     string `json:"token_uri"`
}

func (c *ServiceAccountReadOnlyCredentials) ReadOnlyAccessToken(ctx context.Context) (string, error) {
	if c == nil || strings.TrimSpace(c.Path) == "" {
		return "", ErrGoogleSheetsAuth
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Until(c.expiresAt) > 45*time.Second {
		return c.token, nil
	}
	info, err := os.Lstat(c.Path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() <= 0 || info.Size() > 64<<10 {
		return "", ErrGoogleSheetsAuth
	}
	encoded, err := os.ReadFile(c.Path)
	if err != nil {
		return "", ErrGoogleSheetsAuth
	}
	var key googleServiceAccountKey
	if json.Unmarshal(encoded, &key) != nil || key.ClientEmail == "" || key.PrivateKeyID == "" || key.TokenURI != googleOAuthTokenURL {
		return "", ErrGoogleSheetsAuth
	}
	block, _ := pem.Decode([]byte(key.PrivateKey))
	if block == nil {
		return "", ErrGoogleSheetsAuth
	}
	var privateKey *rsa.PrivateKey
	if parsed, parseErr := x509.ParsePKCS8PrivateKey(block.Bytes); parseErr == nil {
		privateKey, _ = parsed.(*rsa.PrivateKey)
	} else {
		privateKey, _ = x509.ParsePKCS1PrivateKey(block.Bytes)
	}
	if privateKey == nil {
		return "", ErrGoogleSheetsAuth
	}
	now := time.Now().UTC()
	assertion, err := googleServiceAccountAssertion(key.ClientEmail, key.PrivateKeyID, privateKey, now)
	if err != nil {
		return "", ErrGoogleSheetsAuth
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, googleOAuthTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", ErrGoogleSheetsAuth
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	client := c.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	response, err := client.Do(request)
	if err != nil {
		return "", ErrGoogleSheetsAuth
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return "", ErrGoogleSheetsAuth
	}
	var token struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	decoder := json.NewDecoder(io.LimitReader(response.Body, 1<<20))
	if decoder.Decode(&token) != nil || token.AccessToken == "" || token.ExpiresIn < 60 || token.ExpiresIn > 3600 || !strings.EqualFold(token.TokenType, "Bearer") {
		return "", ErrGoogleSheetsAuth
	}
	c.token = token.AccessToken
	c.expiresAt = now.Add(time.Duration(token.ExpiresIn) * time.Second)
	return c.token, nil
}

func googleServiceAccountAssertion(email, keyID string, key *rsa.PrivateKey, now time.Time) (string, error) {
	if email == "" || keyID == "" || key == nil {
		return "", ErrGoogleSheetsAuth
	}
	header, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": keyID})
	claims, err := json.Marshal(map[string]any{"iss": email, "scope": googleSheetsReadOnlyScope, "aud": googleOAuthTokenURL, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()})
	if err != nil {
		return "", err
	}
	encode := base64.RawURLEncoding.EncodeToString
	unsigned := encode(header) + "." + encode(claims)
	digest := sha256.Sum256([]byte(unsigned))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign readonly google assertion: %w", err)
	}
	return unsigned + "." + encode(signature), nil
}

var _ GoogleSheetsCredentialSource = (*ServiceAccountReadOnlyCredentials)(nil)
