package api_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"scenery/server/ent/auditlog"
	"scenery/server/ent/systemsetting"
	"scenery/server/internal/auth"
	"scenery/server/internal/config"
	"scenery/server/internal/ssoconfig"
)

func ssoConfigData(t *testing.T, r resp) map[string]any {
	t.Helper()
	if r.status != 200 {
		t.Fatalf("sso config status %d: %s", r.status, r.body)
	}
	return r.data(t)
}

func TestSSOConfigAuthzAndEnvFallback(t *testing.T) {
	const envSecret = "env-secret-should-not-leak"
	a := newAppWithConfig(t, func(cfg *config.Config) {
		cfg.OIDC = config.OIDCConfig{
			Enabled: true, Issuer: "https://env-idp.example.com", ClientID: "env-client",
			ClientSecret: envSecret, Scopes: "openid email profile", DisplayName: "Env SSO",
			AllowedDomains: []string{"env.example.com"}, AutoCreate: true,
		}
	})
	ctx := context.Background()

	adminClient, adminCSRF := a.setup(t, "admin")

	// Anonymous is rejected with 401 once setup is complete.
	anon := a.do(t, "GET", "/api/v1/admin/sso-config", nil, nil, nil)
	assertStatus(t, "anonymous get sso config", anon.status, 401, anon.body)

	// Non-admin member is rejected with 403.
	if _, err := auth.CreateUser(ctx, a.db.Client, "member", "member@example.com", "password-12345", "member"); err != nil {
		t.Fatal(err)
	}
	memberClient, memberCSRF := a.login(t, "member@example.com")
	memberGet := a.do(t, "GET", "/api/v1/admin/sso-config", nil, nil, memberClient)
	assertStatus(t, "member get sso config", memberGet.status, 403, memberGet.body)
	memberPatch := a.do(t, "PATCH", "/api/v1/admin/sso-config", map[string]any{"enabled": false}, csrfHeader(memberCSRF), memberClient)
	assertStatus(t, "member patch sso config", memberPatch.status, 403, memberPatch.body)

	// Missing CSRF is rejected for admin sessions.
	noCSRF := a.do(t, "PATCH", "/api/v1/admin/sso-config", map[string]any{"enabled": false}, nil, adminClient)
	assertStatus(t, "patch without csrf", noCSRF.status, 403, noCSRF.body)
	if noCSRF.errCode(t) != "CSRF_FAILED" {
		t.Fatalf("expected CSRF_FAILED, got %s", noCSRF.body)
	}

	// No DB record: env fallback is visible and secret stays masked.
	got := a.do(t, "GET", "/api/v1/admin/sso-config", nil, nil, adminClient)
	data := ssoConfigData(t, got)
	if strings.Contains(string(got.body), envSecret) || data["client_secret"] != nil {
		t.Fatalf("GET leaked client secret: %s", got.body)
	}
	if data["source"] != "env" || data["enabled"] != true || data["issuer"] != "https://env-idp.example.com" ||
		data["client_id"] != "env-client" || data["display_name"] != "Env SSO" ||
		data["has_client_secret"] != true {
		t.Fatalf("env fallback view: %v", data)
	}
	if data["callback_url"] != "http://test.local/api/v1/auth/sso/callback" {
		t.Fatalf("callback_url: %v", data["callback_url"])
	}

	boot := a.do(t, "GET", "/api/v1/system/bootstrap", nil, nil, nil).data(t)
	if boot["sso_enabled"] != true || boot["sso_display_name"] != "Env SSO" {
		t.Fatalf("bootstrap before save: %v", boot)
	}

	// Saving a DB record (even just disabling) overrides env. The env secret
	// migrates into encrypted storage, never plaintext.
	patched := a.do(t, "PATCH", "/api/v1/admin/sso-config", map[string]any{"enabled": false}, csrfHeader(adminCSRF), adminClient)
	pdata := ssoConfigData(t, patched)
	if pdata["source"] != "db" || pdata["enabled"] != false || pdata["has_client_secret"] != true {
		t.Fatalf("db override view: %v", pdata)
	}
	if strings.Contains(string(patched.body), envSecret) {
		t.Fatalf("PATCH leaked client secret: %s", patched.body)
	}
	row, err := a.db.SystemSetting.Query().Where(systemsetting.ID(ssoconfig.Key)).Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(row.ValueJSON, envSecret) || !strings.Contains(row.ValueJSON, "client_secret_encrypted") {
		t.Fatalf("secret not encrypted at rest: %s", row.ValueJSON)
	}

	boot = a.do(t, "GET", "/api/v1/system/bootstrap", nil, nil, nil).data(t)
	if boot["sso_enabled"] != false {
		t.Fatalf("disabled DB config must override env: %v", boot)
	}
	start := a.do(t, "GET", "/api/v1/auth/sso/start", nil, nil, a.client(t))
	if start.status != 302 || !strings.HasPrefix(start.header.Get("Location"), "/login?sso_error=") {
		t.Fatalf("disabled SSO start: %d %q", start.status, start.header.Get("Location"))
	}

	// Re-enable via partial update: saved secret is preserved, new display name applies.
	reenabled := a.do(t, "PATCH", "/api/v1/admin/sso-config", map[string]any{
		"enabled": true, "display_name": "Corp SSO",
	}, csrfHeader(adminCSRF), adminClient)
	rdata := ssoConfigData(t, reenabled)
	if rdata["enabled"] != true || rdata["has_client_secret"] != true || rdata["display_name"] != "Corp SSO" {
		t.Fatalf("re-enabled view: %v", rdata)
	}
	boot = a.do(t, "GET", "/api/v1/system/bootstrap", nil, nil, nil).data(t)
	if boot["sso_enabled"] != true || boot["sso_display_name"] != "Corp SSO" {
		t.Fatalf("bootstrap after re-enable: %v", boot)
	}
	view, _ := a.do(t, "GET", "/api/v1/admin/sso-config", nil, nil, adminClient).data(t)["allowed_domains"].([]any)
	if len(view) != 1 || view[0] != "env.example.com" {
		t.Fatalf("env domains not migrated: %v", view)
	}
}

func TestSSOConfigSecretMaskingAndPersistence(t *testing.T) {
	const secretValue = "super-secret-client-value-123"
	a := newAppWithConfig(t, nil)
	ctx := context.Background()
	adminClient, adminCSRF := a.setup(t, "admin")

	// Defaults when neither DB nor env is configured.
	initial := ssoConfigData(t, a.do(t, "GET", "/api/v1/admin/sso-config", nil, nil, adminClient))
	if initial["source"] != "env" || initial["enabled"] != false || initial["has_client_secret"] != false ||
		initial["scopes"] != "openid email profile" || initial["display_name"] != "SSO" ||
		initial["auto_create"] != true || initial["sync_groups"] != false {
		t.Fatalf("initial defaults: %v", initial)
	}

	patch := map[string]any{
		"enabled":         true,
		"issuer":          "https://idp.example.com/",
		"client_id":       "scenery-client",
		"client_secret":   secretValue,
		"scopes":          "openid email profile",
		"display_name":    "Corp SSO",
		"allowed_domains": []string{"Example.com", "@Corp.Example.com", "example.com"},
		"auto_create":     false,
		"sync_groups":     true,
	}
	saved := a.do(t, "PATCH", "/api/v1/admin/sso-config", patch, csrfHeader(adminCSRF), adminClient)
	data := ssoConfigData(t, saved)
	if strings.Contains(string(saved.body), secretValue) || data["client_secret"] != nil {
		t.Fatalf("PATCH leaked client secret: %s", saved.body)
	}
	if data["enabled"] != true || data["issuer"] != "https://idp.example.com" ||
		data["client_id"] != "scenery-client" || data["has_client_secret"] != true ||
		data["display_name"] != "Corp SSO" || data["source"] != "db" ||
		data["auto_create"] != false || data["sync_groups"] != true {
		t.Fatalf("saved view: %v", data)
	}
	domains, _ := data["allowed_domains"].([]any)
	if len(domains) != 2 || domains[0] != "example.com" || domains[1] != "corp.example.com" {
		t.Fatalf("normalized domains: %v", domains)
	}

	row, err := a.db.SystemSetting.Query().Where(systemsetting.ID(ssoconfig.Key)).Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(row.ValueJSON, secretValue) {
		t.Fatalf("plaintext secret stored in DB: %s", row.ValueJSON)
	}
	if !strings.Contains(row.ValueJSON, "client_secret_encrypted") {
		t.Fatalf("ciphertext field missing: %s", row.ValueJSON)
	}

	eff, err := ssoconfig.New(a.db.Client, bytes32(0x42), config.OIDCConfig{}).Effective(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if eff.Source != "db" || eff.Config.ClientSecret != secretValue || eff.Config.ClientID != "scenery-client" {
		t.Fatalf("effective config decrypt: %+v", eff)
	}

	// GET masks secret and stays stable.
	got := a.do(t, "GET", "/api/v1/admin/sso-config", nil, nil, adminClient)
	gdata := ssoConfigData(t, got)
	if strings.Contains(string(got.body), secretValue) || gdata["has_client_secret"] != true {
		t.Fatalf("GET mask failed: %s", got.body)
	}

	// Blank/omitted secret preserves the saved value.
	preserved := a.do(t, "PATCH", "/api/v1/admin/sso-config", map[string]any{
		"display_name": "Renamed SSO", "client_secret": "   ",
	}, csrfHeader(adminCSRF), adminClient)
	if ssoConfigData(t, preserved)["has_client_secret"] != true {
		t.Fatalf("blank secret did not preserve: %s", preserved.body)
	}
	eff, err = ssoconfig.New(a.db.Client, bytes32(0x42), config.OIDCConfig{}).Effective(ctx)
	if err != nil || eff.Config.ClientSecret != secretValue {
		t.Fatalf("preserved secret mismatch: %+v err=%v", eff.Config, err)
	}

	// Scopes normalize (openid is ensured) and string allowed_domains are accepted.
	normalized := a.do(t, "PATCH", "/api/v1/admin/sso-config", map[string]any{
		"scopes": "email", "allowed_domains": "@A.example.com, b.example.com, a.example.com",
	}, csrfHeader(adminCSRF), adminClient)
	ndata := ssoConfigData(t, normalized)
	if ndata["scopes"] != "openid email" {
		t.Fatalf("scopes normalization: %v", ndata["scopes"])
	}
	ndomains, _ := ndata["allowed_domains"].([]any)
	if len(ndomains) != 2 || ndomains[0] != "a.example.com" || ndomains[1] != "b.example.com" {
		t.Fatalf("string domains normalization: %v", ndomains)
	}

	// Validation failures return 400 and do not leak the submitted secret.
	invalidCases := []struct {
		name string
		body map[string]any
	}{
		{"issuer malformed", map[string]any{"issuer": "not-a-url"}},
		{"issuer scheme", map[string]any{"issuer": "ftp://idp.example.com"}},
		{"issuer http remote", map[string]any{"issuer": "http://idp.example.com"}},
		{"empty scopes", map[string]any{"scopes": "   "}},
		{"invalid scope chars", map[string]any{"scopes": "openid bad;scope"}},
		{"display name too long", map[string]any{"display_name": strings.Repeat("x", 65)}},
		{"invalid domain", map[string]any{"allowed_domains": []string{"bad domain"}}},
		{"clear and set secret", map[string]any{"client_secret": "another-secret", "clear_client_secret": true}},
		{"clear while enabled", map[string]any{"clear_client_secret": true}},
		{"client id spaces", map[string]any{"client_id": "bad id"}},
	}
	for _, tc := range invalidCases {
		r := a.do(t, "PATCH", "/api/v1/admin/sso-config", tc.body, csrfHeader(adminCSRF), adminClient)
		if r.status != 400 {
			t.Fatalf("%s: status %d, want 400 (%s)", tc.name, r.status, r.body)
		}
		if strings.Contains(string(r.body), "another-secret") {
			t.Fatalf("%s leaked secret: %s", tc.name, r.body)
		}
	}
	// Failed updates must not have changed the saved state.
	eff, err = ssoconfig.New(a.db.Client, bytes32(0x42), config.OIDCConfig{}).Effective(ctx)
	if err != nil || !eff.Config.Enabled || eff.Config.ClientSecret != secretValue {
		t.Fatalf("state mutated by invalid updates: %+v err=%v", eff.Config, err)
	}

	// Explicit clear requires disabling SSO first, then clears the secret.
	cleared := a.do(t, "PATCH", "/api/v1/admin/sso-config", map[string]any{
		"enabled": false, "clear_client_secret": true,
	}, csrfHeader(adminCSRF), adminClient)
	cdata := ssoConfigData(t, cleared)
	if cdata["enabled"] != false || cdata["has_client_secret"] != false {
		t.Fatalf("clear secret view: %v", cdata)
	}
	if _, leaked := cdata["client_secret"]; leaked {
		t.Fatalf("clear response exposed client_secret: %v", cdata)
	}
	row, err = a.db.SystemSetting.Query().Where(systemsetting.ID(ssoconfig.Key)).Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(row.ValueJSON, "client_secret_encrypted") {
		t.Fatalf("encrypted secret not removed: %s", row.ValueJSON)
	}
	eff, err = ssoconfig.New(a.db.Client, bytes32(0x42), config.OIDCConfig{}).Effective(ctx)
	if err != nil || eff.Config.ClientSecret != "" || eff.HasClientSecret {
		t.Fatalf("effective secret after clear: %+v err=%v", eff, err)
	}

	// Enabling again without a secret fails validation.
	noSecret := a.do(t, "PATCH", "/api/v1/admin/sso-config", map[string]any{"enabled": true}, csrfHeader(adminCSRF), adminClient)
	assertStatus(t, "enable without secret", noSecret.status, 400, noSecret.body)

	// Providing a new secret re-enables.
	newSecret := "rotated-secret-456"
	rotated := a.do(t, "PATCH", "/api/v1/admin/sso-config", map[string]any{
		"enabled": true, "client_secret": newSecret,
	}, csrfHeader(adminCSRF), adminClient)
	if ssoConfigData(t, rotated)["has_client_secret"] != true {
		t.Fatalf("rotate secret failed: %s", rotated.body)
	}
	row, err = a.db.SystemSetting.Query().Where(systemsetting.ID(ssoconfig.Key)).Only(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(row.ValueJSON, newSecret) {
		t.Fatalf("rotated secret stored in plaintext: %s", row.ValueJSON)
	}

	// Localhost HTTP issuer is allowed for local testing.
	local := a.do(t, "PATCH", "/api/v1/admin/sso-config", map[string]any{
		"issuer": "http://localhost:9090",
	}, csrfHeader(adminCSRF), adminClient)
	if ssoConfigData(t, local)["issuer"] != "http://localhost:9090" {
		t.Fatalf("localhost issuer rejected: %s", local.body)
	}

	// Audit detail and API output must never contain any secret value.
	rows, err := a.db.AuditLog.Query().Where(auditlog.ActionEQ("sso.config_updated")).All(ctx)
	if err != nil || len(rows) == 0 {
		t.Fatalf("missing sso config audit logs: %v", err)
	}
	for _, entry := range rows {
		raw, _ := json.Marshal(entry.DetailJSON)
		for _, secret := range []string{secretValue, newSecret, "another-secret"} {
			if strings.Contains(string(raw), secret) {
				t.Fatalf("audit detail leaked secret: %s", raw)
			}
		}
	}
	auditResp := a.do(t, "GET", "/api/v1/admin/audit-logs?action=sso.config_updated", nil, nil, adminClient)
	assertStatus(t, "list sso audit logs", auditResp.status, 200, auditResp.body)
	for _, secret := range []string{secretValue, newSecret, "another-secret"} {
		if strings.Contains(string(auditResp.body), secret) {
			t.Fatalf("audit API leaked secret: %s", auditResp.body)
		}
	}
}

func bytes32(b byte) []byte {
	out := make([]byte, 32)
	for i := range out {
		out[i] = b
	}
	return out
}
