package consent

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"os"
	"testing"

	"github.com/kmsitcomputer/primeclassy-go/internal/config"
	"github.com/kmsitcomputer/primeclassy-go/internal/db"
)

func TestConsentOTPLifecycleWithTestingDatabase(t *testing.T) {
	path := os.Getenv("GO_ENV_FILE")
	if path == "" {
		t.Skip("GO_ENV_FILE required for isolated MariaDB integration")
	}
	cfg, err := config.Load(config.FileGetter(path))
	if err != nil {
		t.Fatal("cannot load testing database configuration")
	}
	if cfg.Env != config.EnvTesting || cfg.DB.Database != "primeclassy_testing" {
		t.Fatal("requires primeclassy_testing in the testing environment")
	}

	ctx := context.Background()
	database, err := db.Open(ctx, cfg.DB)
	if err != nil {
		t.Fatal("cannot open testing database")
	}
	t.Cleanup(func() { _ = database.Close() })
	var actor, foreign Actor
	rows, err := database.QueryContext(ctx, `SELECT u.id FROM users u JOIN roles r ON r.id=u.role_id
		WHERE r.slug='agen' AND u.deleted_at IS NULL AND u.status='active' ORDER BY u.id LIMIT 2`)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []*Actor{&actor, &foreign} {
		if !rows.Next() || rows.Scan(&a.ID) != nil {
			rows.Close()
			t.Fatal("requires two active Agen fixtures")
		}
		a.AgentID, a.Role = a.ID, "agen"
	}
	rows.Close()
	var consumerRole int64
	if err := database.QueryRowContext(ctx, "SELECT id FROM roles WHERE slug='konsumen'").Scan(&consumerRole); err != nil {
		t.Fatal(err)
	}
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	fixtureEmail := fmt.Sprintf("imp011-consent-%x@example.invalid", nonce)
	result, err := database.ExecContext(ctx, `INSERT INTO users
		(role_id,agent_id,parent_id,name,email,email_verified_at,password,status,created_at,updated_at)
		VALUES (?,?,?,'IMP011 Consent OTP QA',?,UTC_TIMESTAMP(),'!disabled','active',UTC_TIMESTAMP(),UTC_TIMESTAMP())`,
		consumerRole, actor.ID, actor.ID, fixtureEmail)
	if err != nil {
		t.Fatal("cannot insert synthetic OTP subject")
	}
	subject, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := database.ExecContext(ctx, "DELETE FROM identity_otp_challenges WHERE subject_user_id=? AND purpose=?", subject, PurposeAssisted); err != nil {
			t.Error("cannot clean synthetic OTP challenges")
		}
		if _, err := database.ExecContext(ctx, "DELETE FROM users WHERE id=? AND email=?", subject, fixtureEmail); err != nil {
			t.Error("cannot clean synthetic OTP subject")
		}
	})

	service := New(database, "imp011-test-only-key")
	expectStatus := func(err error, status int) {
		t.Helper()
		var domain *DomainError
		if !errors.As(err, &domain) || domain.Status != status {
			t.Fatalf("expected consent error with HTTP %d", status)
		}
	}
	issue := func() *OTPChallenge {
		t.Helper()
		challenge, err := service.IssueOtp(ctx, actor, subject, PurposeAssisted)
		if err != nil {
			t.Fatal("OTP issue failed")
		}
		return challenge
	}

	_, err = service.IssueOtp(ctx, foreign, subject, PurposeAssisted)
	expectStatus(err, http.StatusForbidden)
	first := issue()
	_, err = service.VerifyOtp(ctx, foreign, first.ID, first.Code)
	expectStatus(err, http.StatusForbidden)
	wrong := "0" + first.Code[1:]
	if wrong == first.Code {
		wrong = "1" + first.Code[1:]
	}
	_, err = service.VerifyOtp(ctx, actor, first.ID, wrong)
	expectStatus(err, http.StatusUnprocessableEntity)
	res, err := service.VerifyOtp(ctx, actor, first.ID, first.Code)
	if err != nil || res["verified_at"] == nil {
		t.Fatal("valid OTP did not verify")
	}
	_, err = service.VerifyOtp(ctx, actor, first.ID, first.Code)
	expectStatus(err, http.StatusUnprocessableEntity)
	var attempts int
	var verified bool
	if err := database.QueryRowContext(ctx, "SELECT attempts,verified_at IS NOT NULL FROM identity_otp_challenges WHERE id=?", first.ID).Scan(&attempts, &verified); err != nil || attempts != 2 || !verified {
		t.Fatal("OTP attempts or verification were not persisted correctly")
	}

	previous := issue()
	current := issue()
	_, err = service.VerifyOtp(ctx, actor, previous.ID, previous.Code)
	expectStatus(err, http.StatusUnprocessableEntity)
	var invalidated bool
	if err := database.QueryRowContext(ctx, "SELECT invalidated_at IS NOT NULL FROM identity_otp_challenges WHERE id=?", previous.ID).Scan(&invalidated); err != nil || !invalidated {
		t.Fatal("resend did not invalidate the previous challenge")
	}
	_, err = service.IssueOtp(ctx, actor, subject, PurposeAssisted)
	expectStatus(err, http.StatusTooManyRequests)
	if _, err := database.ExecContext(ctx, "UPDATE identity_otp_challenges SET expires_at=UTC_TIMESTAMP()-INTERVAL 1 SECOND WHERE id=?", current.ID); err != nil {
		t.Fatal("cannot age synthetic challenge")
	}
	_, err = service.VerifyOtp(ctx, actor, current.ID, current.Code)
	expectStatus(err, http.StatusUnprocessableEntity)
	if err.Error() != "Kode kedaluwarsa. Minta kode baru." {
		t.Fatal("expired challenge was not identified")
	}
}
