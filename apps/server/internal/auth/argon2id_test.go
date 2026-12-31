package auth

import (
	"strings"
	"testing"
)

func TestHashVerifyRoundtrip(t *testing.T) {
	h, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "argon2id$") {
		t.Fatalf("unexpected prefix: %q", h[:20])
	}
	ok, err := VerifyPassword("correct horse battery staple", h)
	if err != nil || !ok {
		t.Fatalf("verify: ok=%v err=%v", ok, err)
	}
	ok, err = VerifyPassword("wrong password", h)
	if err != nil || ok {
		t.Fatalf("wrong password accepted: ok=%v err=%v", ok, err)
	}
}

func TestVerifyMalformed(t *testing.T) {
	bad := []string{
		"",
		"plaintext",
		"argon2id$",
		"$argon2id$v=19$m=65536,t=3,p=4$c2FsdA$a2V5",
		"argon2id$v=999$m=65536,t=3,p=4$c2FsdA$a2V5",
		"argon2id$v=19$m=999999999,t=99,p=99$c2FsdA$a2V5",
	}
	for _, b := range bad {
		if _, err := VerifyPassword("x", b); err == nil {
			t.Fatalf("expected error for %q", b)
		}
	}
}

func TestValidateUsernamePasswordEmail(t *testing.T) {
	if err := ValidateUsername("ab"); err == nil {
		t.Fatal("short username accepted")
	}
	if err := ValidateUsername("valid_name-1"); err != nil {
		t.Fatalf("valid username rejected: %v", err)
	}
	if err := ValidateUsername("UpperCase"); err == nil {
		t.Fatal("uppercase username accepted")
	}
	if err := ValidatePassword("short"); err == nil {
		t.Fatal("short password accepted")
	}
	if _, err := ValidateEmail("not-an-email"); err == nil {
		t.Fatal("bad email accepted")
	}
	if got, err := ValidateEmail("a@b.co"); err != nil || got != "a@b.co" {
		t.Fatalf("email: %v %v", got, err)
	}
}
