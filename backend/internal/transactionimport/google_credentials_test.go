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
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGoogleServiceAccountAssertionHasOnlyReadOnlyScope(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	assertion, err := googleServiceAccountAssertion("import@example.invalid", "test-key-id", key, time.Unix(1_800_000_000, 0))
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(assertion, ".")
	if len(parts) != 3 {
		t.Fatalf("JWT segments=%d", len(parts))
	}
	claimsJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims map[string]any
	if json.Unmarshal(claimsJSON, &claims) != nil || claims["scope"] != googleSheetsReadOnlyScope || claims["aud"] != googleOAuthTokenURL {
		t.Fatalf("unexpected readonly claims: %s", claimsJSON)
	}
	unsigned := parts[0] + "." + parts[1]
	digest := sha256.Sum256([]byte(unsigned))
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], signature) != nil {
		t.Fatal("service account assertion signature did not verify")
	}
}

func TestGoogleCredentialsRejectsWritableScopeFallbackAndLooseKeyFile(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	private := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	content, err := json.Marshal(googleServiceAccountKey{ClientEmail: "import@example.invalid", PrivateKeyID: "test-key-id", PrivateKey: string(private), TokenURI: "https://example.invalid/token"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "service-account.json")
	if err := os.WriteFile(path, content, 0600); err != nil {
		t.Fatal(err)
	}
	credentials := &ServiceAccountReadOnlyCredentials{Path: path}
	if _, err := credentials.ReadOnlyAccessToken(context.Background()); err == nil {
		t.Fatal("unapproved token endpoint was accepted")
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := credentials.ReadOnlyAccessToken(context.Background()); err == nil {
		t.Fatal("group/world-readable credential file was accepted")
	}
}
