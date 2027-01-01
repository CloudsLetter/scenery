package auth

import (
	"crypto/tls"
	"net/http/httptest"
	"testing"
)

func TestIsHTTPSOnlyTrustsForwardedProtoBehindProxy(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-Forwarded-Proto", "https")
	if isHTTPS(r, false) {
		t.Fatal("untrusted X-Forwarded-Proto must be ignored")
	}
	if !isHTTPS(r, true) {
		t.Fatal("trusted proxy X-Forwarded-Proto=https must be accepted")
	}
	r.Header.Del("X-Forwarded-Proto")
	r.TLS = &tls.ConnectionState{}
	if !isHTTPS(r, false) {
		t.Fatal("direct TLS must count as HTTPS")
	}
}

func TestDummyHashMatchesArgon2Parameters(t *testing.T) {
	if dummyEncodedHash == "" {
		t.Fatal("dummy hash not initialized")
	}
	ok, err := VerifyPassword("not-the-dummy", dummyEncodedHash)
	if err != nil || ok {
		t.Fatalf("dummy verify: ok=%v err=%v", ok, err)
	}
}
