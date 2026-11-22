package api

import "testing"

func TestPublicOTPChallengeContainsOnlyNonSecretFields(t *testing.T) {
	result := publicOTPChallenge(7, "2026-11-23T10:00:00.000000Z", 5)
	if len(result) != 3 {
		t.Fatalf("public OTP response has %d fields, want exactly 3", len(result))
	}
	for _, key := range []string{"challenge_id", "expires_at", "max_attempts"} {
		if _, ok := result[key]; !ok {
			t.Errorf("public OTP response is missing %q", key)
		}
	}
	for _, key := range []string{"code", "email", "recipient", "otp"} {
		if _, ok := result[key]; ok {
			t.Errorf("public OTP response unexpectedly contains %q", key)
		}
	}
}
