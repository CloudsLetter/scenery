package auth

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"entgo.io/ent/dialect"

	"scenery/server/internal/db"
)

func testClient(t *testing.T) *db.DB {
	t.Helper()
	d, err := db.Open(context.Background(), db.Options{
		Driver: dialect.SQLite,
		DSN:    filepath.Join(t.TempDir(), "auth-test.db"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := db.Migrate(context.Background(), d.SQL); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestTokenLifecycle(t *testing.T) {
	d := testClient(t)
	ctx := context.Background()
	u, err := CreateUser(ctx, d.Client, "tokener", "tok@example.com", "password12345", "member")
	if err != nil {
		t.Fatal(err)
	}

	id, prefix, plain, err := CreateToken(ctx, d.Client, u.ID, "picgo", []string{ScopeImagesWrite}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if prefix != plain[:len(prefix)] {
		t.Fatal("prefix must be the head of the plaintext")
	}

	ident, err := ValidateToken(ctx, d.Client, plain)
	if err != nil {
		t.Fatal(err)
	}
	if ident.UserID != u.ID || ident.AuthType != AuthTypeToken {
		t.Fatalf("identity: %+v", ident)
	}
	// images:write token cannot read images, cannot admin.
	if ident.HasScope(ScopeImagesRead) {
		t.Fatal("token granted images:read without the scope")
	}
	if !ident.HasScope(ScopeImagesWrite) {
		t.Fatal("token missing images:write")
	}
	if ident.IsAdmin() {
		t.Fatal("member token must not be admin")
	}

	// Unknown scope rejected at creation.
	if _, _, _, err := CreateToken(ctx, d.Client, u.ID, "bad", []string{"nonsense"}, nil); err == nil {
		t.Fatal("unknown scope accepted")
	}

	// Revocation is immediate.
	if err := RevokeToken(ctx, d.Client, u.ID, id); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateToken(ctx, d.Client, plain); err == nil {
		t.Fatal("revoked token still valid")
	}
	// Re-revoke → not found.
	if err := RevokeToken(ctx, d.Client, u.ID, id); err != ErrTokenNotFound {
		t.Fatalf("re-revoke err = %v", err)
	}
}

func TestTokenExpiry(t *testing.T) {
	d := testClient(t)
	ctx := context.Background()
	u, _ := CreateUser(ctx, d.Client, "expirer", "exp@example.com", "password12345", "member")
	past := time.Now().UTC().Add(-time.Hour)
	_, _, plain, err := CreateToken(ctx, d.Client, u.ID, "old", []string{ScopeImagesRead}, &past)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateToken(ctx, d.Client, plain); err == nil {
		t.Fatal("expired token accepted")
	}
}

func TestSessionIdentityScopeMatrix(t *testing.T) {
	// Sessions carry full user authority regardless of scope name.
	id := &Identity{AuthType: AuthTypeSession, Role: "member"}
	if !id.HasScope(ScopeImagesWrite) || !id.HasScope(ScopeAlbumsRead) {
		t.Fatal("session identity must pass owner scopes")
	}
	// Token identity requires explicit scope.
	tok := &Identity{AuthType: AuthTypeToken, Role: "member", Scopes: []string{ScopeImagesWrite}}
	if tok.HasScope(ScopeImagesRead) {
		t.Fatal("scope escalation")
	}
	// Admin scope on a member token is inert.
	adminTok := &Identity{AuthType: AuthTypeToken, Role: "member", Scopes: []string{ScopeAdmin}}
	if adminTok.HasScope(ScopeAdmin) {
		t.Fatal("admin scope granted to member role")
	}
}
