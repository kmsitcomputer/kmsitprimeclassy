package api

import "testing"

func TestSMTPConfigValueReadsIntegerPortBeforeAndAfterSave(t *testing.T) {
	if got := smtpConfigValue(map[string]any{"port": 465}, map[string]any{}, "port"); got != "465" {
		t.Fatalf("new integer port = %q, want %q", got, "465")
	}
	if got := smtpConfigValue(map[string]any{}, map[string]any{"port": 587}, "port"); got != "587" {
		t.Fatalf("stored integer port = %q, want %q", got, "587")
	}
}
