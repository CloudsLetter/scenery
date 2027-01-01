package auth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"scenery/server/internal/config"
)

func TestOIDCStateRoundTripAndTamper(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")
	st := oidcState{
		State:    "state-1",
		Nonce:    "nonce-1",
		Verifier: "verifier-1",
		Expires:  time.Now().Add(time.Minute).Unix(),
	}
	signed, err := signOIDCState(secret, st)
	if err != nil {
		t.Fatal(err)
	}
	got, err := verifyOIDCState(secret, signed)
	if err != nil {
		t.Fatalf("verify valid state: %v", err)
	}
	if got.State != st.State || got.Nonce != st.Nonce || got.Verifier != st.Verifier {
		t.Fatalf("state mismatch: %+v", got)
	}
	if _, err := verifyOIDCState(secret, signed+"x"); err == nil {
		t.Fatal("expected tampered state to fail")
	}
	expired, _ := signOIDCState(secret, oidcState{
		State: "s", Nonce: "n", Verifier: "v", Expires: time.Now().Add(-time.Second).Unix(),
	})
	if _, err := verifyOIDCState(secret, expired); err == nil {
		t.Fatal("expected expired state to fail")
	}
}

func makeIDToken(t *testing.T, key *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	header, _ := json.Marshal(map[string]any{"alg": "RS256", "kid": kid, "typ": "JWT"})
	payload, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(payload)
	h := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, h[:])
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func TestOIDCVerifyIDToken(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	provider := &OIDCProvider{
		cfg: config.OIDCConfig{
			Enabled:  true,
			Issuer:   "https://idp.example.com",
			ClientID: "scenery-client",
		},
		secret:  []byte("0123456789abcdef0123456789abcdef"),
		keys:    []oidcKey{{Kid: "k1", Alg: "RS256", Pub: &key.PublicKey}},
		fetched: time.Now(),
	}
	claims := map[string]any{
		"iss":                "https://idp.example.com",
		"sub":                "user-123",
		"aud":                "scenery-client",
		"exp":                time.Now().Add(time.Hour).Unix(),
		"iat":                time.Now().Unix(),
		"nonce":              "nonce-abc",
		"email":              "user@example.com",
		"email_verified":     true,
		"preferred_username": "user-abc",
	}
	token := makeIDToken(t, key, "k1", claims)
	got, err := provider.VerifyIDToken(context.Background(), token, "nonce-abc")
	if err != nil {
		t.Fatalf("verify token: %v", err)
	}
	if got.Subject != "user-123" || got.Email != "user@example.com" || !bool(got.EmailVerified) {
		t.Fatalf("unexpected claims: %+v", got)
	}

	// Wrong nonce.
	if _, err := provider.VerifyIDToken(context.Background(), token, "other-nonce"); err == nil {
		t.Fatal("expected nonce mismatch")
	}
	// Wrong audience.
	badAud := makeIDToken(t, key, "k1", map[string]any{
		"iss": "https://idp.example.com", "sub": "u", "aud": "other-client",
		"exp": time.Now().Add(time.Hour).Unix(), "nonce": "nonce-abc",
	})
	if _, err := provider.VerifyIDToken(context.Background(), badAud, "nonce-abc"); err == nil {
		t.Fatal("expected audience mismatch")
	}
	// Expired token.
	expired := makeIDToken(t, key, "k1", map[string]any{
		"iss": "https://idp.example.com", "sub": "u", "aud": "scenery-client",
		"exp": time.Now().Add(-time.Hour).Unix(), "nonce": "nonce-abc",
	})
	if _, err := provider.VerifyIDToken(context.Background(), expired, "nonce-abc"); err == nil {
		t.Fatal("expected expired token")
	}
	// Tampered signature.
	parts := strings.Split(token, ".")
	if _, err := provider.VerifyIDToken(context.Background(), parts[0]+"."+parts[1]+".AAAA", "nonce-abc"); err == nil {
		t.Fatal("expected bad signature")
	}
}
