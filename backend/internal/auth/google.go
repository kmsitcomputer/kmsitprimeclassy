package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/kmsitcomputer/primeclassy-go/internal/db"
	"github.com/kmsitcomputer/primeclassy-go/internal/httpx"
)

// GoogleFailure is a browser-facing Google sign-in result. Code matches the SPA's
// auth.google.errors catalogue.
type GoogleFailure struct {
	Code string
}

func (e *GoogleFailure) Error() string { return e.Code }

// GoogleAccount is the verified OpenID profile for one completed authorization.
type GoogleAccount struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	Mode          string
	Referral      string
	LinkUserID    int64
}

// ConsumeGoogle finishes login, registration, or an explicit account link.
// The second result is "linked" when the profile page should show the success flag.
func (s *Service) ConsumeGoogle(ctx context.Context, account GoogleAccount, meta ClientMeta) (*User, string, error) {
	account.Email = strings.TrimSpace(account.Email)
	account.Subject = strings.TrimSpace(account.Subject)
	account.Mode = strings.TrimSpace(account.Mode)
	if account.Mode != "register" && account.Mode != "link" {
		account.Mode = "login"
	}
	if account.Subject == "" || account.Email == "" {
		return nil, "", &GoogleFailure{Code: "provider_error"}
	}
	if !account.EmailVerified {
		return nil, "", &GoogleFailure{Code: "email_unverified"}
	}

	var user *User
	var flag string
	err := s.database.Tx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		switch account.Mode {
		case "link":
			linked, err := s.linkGoogle(ctx, tx, account)
			user, flag = linked, "linked"
			return err
		case "register":
			created, err := s.registerGoogle(ctx, tx, account, meta)
			user = created
			return err
		default:
			found, err := s.loginGoogle(ctx, tx, account, meta)
			user = found
			return err
		}
	})
	if err != nil {
		return nil, "", err
	}
	if account.Mode == "register" && user != nil {
		_, _ = s.notifyRegistration(ctx, user)
	}
	return user, flag, nil
}

func (s *Service) loginGoogle(ctx context.Context, tx *sql.Tx, account GoogleAccount, meta ClientMeta) (*User, error) {
	user, err := s.userByGoogleSubject(ctx, tx, account.Subject)
	if err != nil {
		return nil, err
	}
	if user == nil {
		existing, err := FindUserByIdentifier(ctx, tx, account.Email)
		if err != nil && !errors.Is(err, ErrUserNotFound) {
			return nil, err
		}
		if existing != nil {
			if existing.Role == RoleKonsumen {
				return nil, &GoogleFailure{Code: "local_account_exists"}
			}
			return nil, &GoogleFailure{Code: "email_in_use"}
		}
		return nil, &GoogleFailure{Code: "registration_required"}
	}
	if user.Status != "active" {
		return nil, &GoogleFailure{Code: "account_unavailable"}
	}
	if err := s.touchGoogleIdentity(ctx, tx, user.ID, account); err != nil {
		return nil, err
	}
	if err := s.auditTx(ctx, tx, user.ID, user.ID, user.Role, "auth.login", meta, map[string]any{"actor_role": user.Role, "provider": "google"}); err != nil {
		return nil, err
	}
	return user, nil
}

func (s *Service) linkGoogle(ctx context.Context, tx *sql.Tx, account GoogleAccount) (*User, error) {
	if account.LinkUserID == 0 {
		return nil, &GoogleFailure{Code: "login_required"}
	}
	user, err := FindUserByID(ctx, tx, account.LinkUserID)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return nil, &GoogleFailure{Code: "login_required"}
		}
		return nil, err
	}
	if user.Status != "active" || user.Role != RoleKonsumen {
		return nil, &GoogleFailure{Code: "login_required"}
	}
	var existing int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_social_identities WHERE user_id = ? AND provider = 'google'`, user.ID).Scan(&existing); err != nil {
		return nil, err
	}
	if existing > 0 {
		return nil, &GoogleFailure{Code: "already_linked"}
	}
	owner, err := s.userByGoogleSubject(ctx, tx, account.Subject)
	if err != nil {
		return nil, err
	}
	if owner != nil && owner.ID != user.ID {
		return nil, &GoogleFailure{Code: "identity_in_use"}
	}
	if err := s.insertGoogleIdentity(ctx, tx, user.ID, account); err != nil {
		return nil, err
	}
	return user, nil
}

func (s *Service) registerGoogle(ctx context.Context, tx *sql.Tx, account GoogleAccount, meta ClientMeta) (*User, error) {
	if existing, err := s.userByGoogleSubject(ctx, tx, account.Subject); err != nil {
		return nil, err
	} else if existing != nil {
		if existing.Status != "active" {
			return nil, &GoogleFailure{Code: "account_unavailable"}
		}
		if err := s.touchGoogleIdentity(ctx, tx, existing.ID, account); err != nil {
			return nil, err
		}
		return existing, nil
	}
	if existing, err := FindUserByIdentifier(ctx, tx, account.Email); err != nil && !errors.Is(err, ErrUserNotFound) {
		return nil, err
	} else if existing != nil {
		if existing.Role == RoleKonsumen {
			return nil, &GoogleFailure{Code: "local_account_exists"}
		}
		return nil, &GoogleFailure{Code: "email_in_use"}
	}

	chain, err := s.resolveReferralChain(ctx, tx, account.Referral)
	if err != nil {
		var httpErr *httpx.Error
		if errors.As(err, &httpErr) {
			return nil, &GoogleFailure{Code: "invalid_referral"}
		}
		return nil, err
	}
	var roleID int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM roles WHERE slug = 'konsumen' LIMIT 1`).Scan(&roleID); err != nil {
		return nil, err
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	hash, err := HashPassword(hex.EncodeToString(secret))
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(account.Name)
	if name == "" {
		name = account.Email
	}
	if len(name) > 150 {
		name = name[:150]
	}
	now := time.Now().UTC()
	res, err := tx.ExecContext(ctx, `INSERT INTO users
		(role_id, parent_id, agent_id, korsal_id, sales_id, name, email, phone, password, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, NULL, ?, 'active', ?, ?)`,
		roleID, chain.ParentID, chain.AgentID, chain.KorsalID, chain.SalesID, name, account.Email, hash, now, now)
	if err != nil {
		if db.IsDuplicateKey(err) {
			return nil, &GoogleFailure{Code: "email_in_use"}
		}
		return nil, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}
	parentID := chain.ParentID
	if err := attachClosures(ctx, tx, id, &parentID); err != nil {
		return nil, err
	}
	if err := s.insertGoogleIdentity(ctx, tx, id, account); err != nil {
		return nil, err
	}
	user, err := FindUserByID(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := s.auditTx(ctx, tx, user.ID, user.ID, user.Role, "auth.registered", meta, map[string]any{"actor_role": user.Role, "provider": "google"}); err != nil {
		return nil, err
	}
	return user, nil
}

func (s *Service) userByGoogleSubject(ctx context.Context, tx *sql.Tx, subject string) (*User, error) {
	var userID int64
	err := tx.QueryRowContext(ctx, `SELECT user_id FROM user_social_identities WHERE provider = 'google' AND provider_user_id = ? LIMIT 1`, subject).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	user, err := FindUserByID(ctx, tx, userID)
	if errors.Is(err, ErrUserNotFound) {
		return nil, nil
	}
	return user, err
}

func (s *Service) insertGoogleIdentity(ctx context.Context, tx *sql.Tx, userID int64, account GoogleAccount) error {
	now := time.Now().UTC()
	_, err := tx.ExecContext(ctx, `INSERT INTO user_social_identities
		(user_id, provider, provider_user_id, provider_email, last_login_at, created_at, updated_at)
		VALUES (?, 'google', ?, ?, ?, ?, ?)`, userID, account.Subject, account.Email, now, now, now)
	if err != nil && db.IsDuplicateKey(err) {
		return &GoogleFailure{Code: "identity_in_use"}
	}
	return err
}

func (s *Service) touchGoogleIdentity(ctx context.Context, tx *sql.Tx, userID int64, account GoogleAccount) error {
	_, err := tx.ExecContext(ctx, `UPDATE user_social_identities
		SET provider_email = ?, last_login_at = ?, updated_at = ? WHERE user_id = ? AND provider = 'google' AND provider_user_id = ?`,
		account.Email, time.Now().UTC(), time.Now().UTC(), userID, account.Subject)
	return err
}
