package api

import (
	"strings"
	"testing"
	"time"
)

func TestGoogleFlowCookieRoundTrip(t *testing.T) {
	flow, err := beginGoogleFlow("login", "")
	if err != nil {
		t.Fatal(err)
	}
	flow.RedirectURI = "https://primeccookies.com/api/v1/auth/google/callback"
	sealed, err := sealGoogleFlow("test-key", flow)
	if err != nil {
		t.Fatal(err)
	}
	opened, ok := openGoogleFlow("test-key", sealed, time.Now())
	if !ok || opened.State != flow.State || opened.Verifier != flow.Verifier {
		t.Fatalf("opened = %+v ok=%v", opened, ok)
	}
	if _, ok := openGoogleFlow("other-key", sealed, time.Now()); ok {
		t.Fatal("accepted a cookie sealed with a different key")
	}
	tampered := sealed[:len(sealed)-2] + "aa"
	if _, ok := openGoogleFlow("test-key", tampered, time.Now()); ok {
		t.Fatal("accepted a tampered cookie")
	}
	flow.Expires = time.Now().Add(-time.Minute).Unix()
	expired, err := sealGoogleFlow("test-key", flow)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := openGoogleFlow("test-key", expired, time.Now()); ok {
		t.Fatal("accepted an expired flow")
	}
	if !strings.Contains(flow.authorizationURL("client"), "code_challenge_method=S256") {
		t.Fatal("authorization URL is missing PKCE")
	}
}
