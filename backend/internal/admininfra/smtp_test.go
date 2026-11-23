package admininfra

import (
	"context"
	"strings"
	"testing"
)

func TestSMTPTestingRecipientGuard(t *testing.T) {
	t.Setenv("APP_ENV", "testing")
	const allowed = "qa@example.test"
	t.Setenv("SMTP_TEST_RECIPIENT", allowed)
	if !smtpRecipientAllowed(allowed) {
		t.Fatal("the configured mailbox must be allowed")
	}
	for _, recipient := range []string{"other@example.test", "QA <" + allowed + ">", allowed + ",other@example.test", allowed + "\r\nBcc: other@example.test"} {
		if smtpRecipientAllowed(recipient) {
			t.Fatal("the guard allowed a different address or a non-bare recipient")
		}
	}
	// A nil DB makes the test fail if either delivery path touches settings
	// before rejecting a syntactically valid but unauthorized recipient.
	service := New(nil, "")
	for _, send := range []func(context.Context, string, string, string) (bool, string, error){
		service.SendTransactionalMail, service.SendAccountMail, service.SendRegisteredAccountMail, service.SendSMTPTest,
	} {
		sent, detail, err := send(context.Background(), "other@example.test", "test", "test")
		if sent || detail != "recipient_not_allowed" || err != nil {
			t.Fatalf("send bypassed guard: sent=%v detail=%q error=%v", sent, detail, err)
		}
	}
	t.Setenv("SMTP_TEST_RECIPIENT", "")
	if smtpRecipientAllowed(allowed) {
		t.Fatal("an explicitly empty allowlist must reject sends")
	}
	t.Setenv("APP_ENV", "production")
	if !smtpRecipientAllowed(allowed) {
		t.Fatal("the testing allowlist unexpectedly changed production behavior")
	}
}

func TestRedactSMTPSecrets(t *testing.T) {
	got := redactSMTPError("login user-secret failed for smtp://user-secret:pass-secret@mail.invalid", "user-secret", "pass-secret")
	for _, secret := range []string{"user-secret", "pass-secret"} {
		if strings.Contains(got, secret) {
			t.Fatalf("SMTP credential %q leaked in %q", secret, got)
		}
	}
}
