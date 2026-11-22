package api

import (
	"context"
	"errors"

	"github.com/kmsitcomputer/primeclassy-go/internal/admininfra"
)

var errOTPEmailUnavailable = errors.New("email OTP delivery unavailable")

// deliverOTPEmail sends a one-time code only through the configured transactional
// SMTP channel. The caller must not include the code in an API response or log.
func (s *Server) deliverOTPEmail(ctx context.Context, recipient, code string) error {
	infra := admininfra.New(s.database, s.cfg.AppKey)
	settings, err := infra.Snapshot(ctx, "smtp")
	if err != nil || settings["enabled"] != true || settings["complete"] != true || settings["transactional_enabled"] != true {
		return errOTPEmailUnavailable
	}
	sent, _, err := infra.SendTransactionalMail(ctx, recipient,
		"Kode verifikasi PrimeClassy", "Kode verifikasi Anda: "+code+"\nKode berlaku selama 10 menit. Jangan bagikan kode ini kepada siapa pun.")
	if err != nil || !sent {
		return errOTPEmailUnavailable
	}
	return nil
}

func (s *Server) invalidateOTPChallenge(ctx context.Context, challengeID int64) {
	_, _ = s.database.ExecContext(ctx, `UPDATE identity_otp_challenges SET invalidated_at=UTC_TIMESTAMP(6),
		updated_at=UTC_TIMESTAMP(6) WHERE id=? AND consumed_at IS NULL AND invalidated_at IS NULL`, challengeID)
}

func publicOTPChallenge(challengeID int64, expiresAt string, maxAttempts int) map[string]any {
	return map[string]any{"challenge_id": challengeID, "expires_at": expiresAt, "max_attempts": maxAttempts}
}
