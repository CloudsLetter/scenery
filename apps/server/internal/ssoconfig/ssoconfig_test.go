package ssoconfig

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"scenery/server/ent/systemsetting"
	"scenery/server/internal/config"
	"scenery/server/internal/db"
)

func newTestStore(t *testing.T, env config.OIDCConfig) (*Store, *db.DB) {
	t.Helper()
	dir := t.TempDir()
	d, err := db.Open(context.Background(), db.Options{
		Driver: "sqlite3",
		DSN:    filepath.Join(dir, "test.db"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(context.Background(), d.SQL); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	key := make([]byte, 32)
	for i := range key {
		key[i] = 0x24
	}
	return New(d.Client, key, env), d
}

func TestValidationHelpers(t *testing.T) {
	if got, err := normalizeIssuer("https://idp.example.com/"); err != nil || got != "https://idp.example.com" {
		t.Fatalf("https issuer: %q %v", got, err)
	}
	if got, err := normalizeIssuer("http://127.0.0.1:8080/"); err != nil || got != "http://127.0.0.1:8080" {
		t.Fatalf("loopback http issuer: %q %v", got, err)
	}
	if got, err := normalizeIssuer("http://localhost:8080"); err != nil || got != "http://localhost:8080" {
		t.Fatalf("localhost http issuer: %q %v", got, err)
	}
	for _, bad := range []string{"not-a-url", "ftp://idp.example.com", "http://idp.example.com", "https://user:pass@idp.example.com", "https://idp.example.com?x=1"} {
		if _, err := normalizeIssuer(bad); err == nil {
			t.Fatalf("invalid issuer accepted: %q", bad)
		}
	}
	if got, err := normalizeScopes("email"); err != nil || got != "openid email" {
		t.Fatalf("scopes normalize: %q %v", got, err)
	}
	if _, err := normalizeScopes("openid bad;scope"); err == nil {
		t.Fatal("invalid scope accepted")
	}
	if got, err := normalizeDomains([]string{"@Example.com", "corp.example.com", "example.com"}); err != nil ||
		len(got) != 2 || got[0] != "example.com" || got[1] != "corp.example.com" {
		t.Fatalf("domains normalize: %v %v", got, err)
	}
	if _, err := normalizeDomains([]string{"bad domain"}); err == nil {
		t.Fatal("invalid domain accepted")
	}
}

func TestUpdateEncryptsSecretAndEffectiveResolves(t *testing.T) {
	ctx := context.Background()
	store, d := newTestStore(t, config.OIDCConfig{})
	const secret = "unit-secret-value"
	view, err := store.Update(ctx, Patch{
		Enabled:      boolPtr(true),
		Issuer:       strPtr("https://idp.example.com/"),
		ClientID:     strPtr("client"),
		ClientSecret: strPtr(secret),
		DisplayName:  strPtr("Unit SSO"),
	}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if !view.Enabled || !view.HasClientSecret || view.Source != SourceDB || view.DisplayName != "Unit SSO" {
		t.Fatalf("view: %+v", view)
	}
	row, err := d.SystemSetting.Query().Where(systemsetting.ID(Key)).Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(row.ValueJSON, secret) || !strings.Contains(row.ValueJSON, "client_secret_encrypted") {
		t.Fatalf("secret not encrypted: %s", row.ValueJSON)
	}
	eff, err := store.Effective(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if eff.Config.ClientSecret != secret || eff.Config.Issuer != "https://idp.example.com" || eff.Source != SourceDB {
		t.Fatalf("effective: %+v", eff)
	}

	// Blank secret preserves, clear removes after disabling.
	_, err = store.Update(ctx, Patch{ClientSecret: strPtr("  ")}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	eff, err = store.Effective(ctx)
	if err != nil || eff.Config.ClientSecret != secret {
		t.Fatalf("blank secret did not preserve: %+v err=%v", eff.Config, err)
	}
	if _, err := store.Update(ctx, Patch{ClearClientSecret: boolPtr(true)}, "admin"); err == nil {
		t.Fatal("clearing while enabled must fail validation")
	}
	view, err = store.Update(ctx, Patch{Enabled: boolPtr(false), ClearClientSecret: boolPtr(true)}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if view.HasClientSecret {
		t.Fatal("secret should be cleared")
	}
	if _, err := store.Update(ctx, Patch{Enabled: boolPtr(true)}, "admin"); err == nil {
		t.Fatal("enabling without secret must fail")
	}
}

func TestEffectiveEnvFallback(t *testing.T) {
	ctx := context.Background()
	env := config.OIDCConfig{
		Enabled: true, Issuer: "https://env.example.com", ClientID: "env-client",
		ClientSecret: "env-secret", Scopes: "openid email", DisplayName: "Env",
		AllowedDomains: []string{"example.com"}, AutoCreate: true,
	}
	store, _ := newTestStore(t, env)
	view, err := store.View(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if view.Source != SourceEnv || !view.Enabled || !view.HasClientSecret ||
		view.Issuer != env.Issuer || view.DisplayName != "Env" {
		t.Fatalf("env view: %+v", view)
	}
	eff, err := store.Effective(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if eff.Config.ClientSecret != "env-secret" || eff.Source != SourceEnv {
		t.Fatalf("env effective: %+v", eff)
	}
}

func boolPtr(v bool) *bool    { return &v }
func strPtr(v string) *string { return &v }
