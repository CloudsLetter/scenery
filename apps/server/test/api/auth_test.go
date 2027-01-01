// Package api_test runs the HTTP integration suite against a real server
// (chi + ent + SQLite + Argon2id) on a temp directory. No mocks.
package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"scenery/server/ent"
	"scenery/server/internal/config"
	"scenery/server/internal/db"
	"scenery/server/internal/server"
	"scenery/server/internal/settings"
)

type app struct {
	ts  *httptest.Server
	db  *db.DB
	dir string
}

func newApp(t *testing.T) *app {
	t.Helper()
	return newAppWithConfig(t, nil)
}

func newAppWithConfig(t *testing.T, mutate func(*config.Config)) *app {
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
	cfg := &config.Config{
		Addr:           ":0",
		DataDir:        dir,
		Driver:         "sqlite3",
		DSN:            filepath.Join(dir, "test.db"),
		SecretKey:      bytes.Repeat([]byte{0x42}, 32),
		PublicURL:      "http://test.local",
		TrustProxyHops: 1,
		ShareLockout:   time.Minute,
	}
	if mutate != nil {
		mutate(cfg)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ts := httptest.NewServer(server.New(server.Deps{Cfg: cfg, DB: d, Log: log, Engine: testEngine}))
	t.Cleanup(func() {
		ts.Close()
		_ = d.Close()
	})
	return &app{ts: ts, db: d, dir: dir}
}

// client returns an HTTP client with a cookie jar (session cookie handling).
func (a *app) client(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}

type resp struct {
	status int
	body   []byte
	header http.Header
}

func (a *app) do(t *testing.T, method, path string, body any, headers map[string]string, client *http.Client) resp {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, a.ts.URL+path, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if client == nil {
		client = a.ts.Client()
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return resp{status: res.StatusCode, body: raw, header: res.Header}
}

func (r resp) json(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.body, &m); err != nil {
		t.Fatalf("invalid json %q: %v", string(r.body), err)
	}
	return m
}

func (r resp) data(t *testing.T) map[string]any {
	t.Helper()
	m := r.json(t)
	d, _ := m["data"].(map[string]any)
	if d == nil {
		t.Fatalf("no data envelope in %s", string(r.body))
	}
	return d
}

func (r resp) errCode(t *testing.T) string {
	t.Helper()
	m := r.json(t)
	e, _ := m["error"].(map[string]any)
	if e == nil {
		t.Fatalf("no error envelope in %s", string(r.body))
	}
	return e["code"].(string)
}

// setup performs the one-time wizard with the given admin credentials and
// returns a logged-in client + csrf token.
func (a *app) setup(t *testing.T, username string) (*http.Client, string) {
	t.Helper()
	r := a.do(t, "POST", "/api/v1/system/setup", map[string]any{
		"username":  username,
		"email":     username + "@example.com",
		"password":  "password-12345",
		"site_name": "Test Site",
	}, nil, nil)
	if r.status != 201 {
		t.Fatalf("setup status %d: %s", r.status, r.body)
	}

	c := a.client(t)
	lr := a.do(t, "POST", "/api/v1/auth/login", map[string]any{
		"identifier": username + "@example.com",
		"password":   "password-12345",
	}, nil, c)
	if lr.status != 200 {
		t.Fatalf("login status %d: %s", lr.status, lr.body)
	}
	csrf := lr.data(t)["csrf_token"].(string)
	return c, csrf
}

func assertStatus(t *testing.T, what string, got, want int, body []byte) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: status %d, want %d (%s)", what, got, want, string(body))
	}
}

func TestSetupAndBootstrapFlow(t *testing.T) {
	a := newApp(t)

	// Fresh instance: bootstrap reports setup pending.
	b := a.do(t, "GET", "/api/v1/system/bootstrap", nil, nil, nil)
	assertStatus(t, "bootstrap", b.status, 200, b.body)
	if b.data(t)["setup_completed"] != false {
		t.Fatal("fresh instance must not be set up")
	}

	// Business endpoints are gated with 503 SETUP_REQUIRED.
	g := a.do(t, "GET", "/api/v1/auth/me", nil, nil, nil)
	assertStatus(t, "me before setup", g.status, 503, g.body)
	if g.errCode(t) != "SETUP_REQUIRED" {
		t.Fatalf("code = %s", g.errCode(t))
	}

	// Setup works once.
	c, csrf := a.setup(t, "admin")
	_ = c
	_ = csrf

	// Second setup is permanently 409.
	again := a.do(t, "POST", "/api/v1/system/setup", map[string]any{
		"username": "admin2", "email": "a2@example.com", "password": "password-12345",
	}, nil, nil)
	assertStatus(t, "second setup", again.status, 409, again.body)
	if again.errCode(t) != "SETUP_COMPLETED" {
		t.Fatalf("code = %s", again.errCode(t))
	}

	// Bootstrap now reports completed with the default policy limits.
	b2 := a.do(t, "GET", "/api/v1/system/bootstrap", nil, nil, nil)
	d := b2.data(t)
	if d["setup_completed"] != true {
		t.Fatal("setup_completed should be true")
	}
	if d["site_name"] != "Test Site" {
		t.Fatalf("site_name = %v", d["site_name"])
	}
}

func TestLoginLogoutCSRF(t *testing.T) {
	a := newApp(t)
	c, csrf := a.setup(t, "admin")

	// me with session works.
	me := a.do(t, "GET", "/api/v1/auth/me", nil, nil, c)
	assertStatus(t, "me", me.status, 200, me.body)
	md := me.data(t)
	if md["username"] != "admin" || md["role"] != "admin" || md["quota_bytes"].(float64) <= 0 {
		t.Fatalf("me data: %v", md)
	}

	// Anonymous me → 401.
	an := a.do(t, "GET", "/api/v1/auth/me", nil, nil, nil)
	assertStatus(t, "anonymous me", an.status, 401, an.body)

	// State change without CSRF header → 403 CSRF_FAILED.
	out := a.do(t, "POST", "/api/v1/auth/logout", nil, nil, c)
	assertStatus(t, "logout without csrf", out.status, 403, out.body)
	if out.errCode(t) != "CSRF_FAILED" {
		t.Fatalf("code = %s", out.errCode(t))
	}

	// With CSRF header → logout ok, cookie cleared.
	out2 := a.do(t, "POST", "/api/v1/auth/logout", nil, map[string]string{"X-CSRF-Token": csrf}, c)
	assertStatus(t, "logout", out2.status, 200, out2.body)

	// Old session cookie is now invalid.
	stale := a.do(t, "GET", "/api/v1/auth/me", nil, nil, c)
	assertStatus(t, "me after logout", stale.status, 401, stale.body)
}

func TestLoginCookieAttributes(t *testing.T) {
	a := newApp(t)
	a.setup(t, "admin")
	res := a.do(t, "POST", "/api/v1/auth/login", map[string]any{
		"identifier": "admin@example.com", "password": "password-12345",
	}, nil, a.ts.Client())
	sc := res.header.Get("Set-Cookie")
	for _, want := range []string{"HttpOnly", "SameSite=Lax", "Path=/", "scenery_session="} {
		if !bytes.Contains([]byte(sc), []byte(want)) {
			t.Fatalf("Set-Cookie %q missing %q", sc, want)
		}
	}
}

func TestWrongPasswordAndAudit(t *testing.T) {
	a := newApp(t)
	a.setup(t, "admin")

	r := a.do(t, "POST", "/api/v1/auth/login", map[string]any{
		"identifier": "admin@example.com", "password": "totally-wrong",
	}, nil, nil)
	assertStatus(t, "bad login", r.status, 401, r.body)

	// Audit row recorded, and never contains the password.
	ctx := context.Background()
	logs, err := a.db.AuditLog.Query().All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, l := range logs {
		if l.Action == "auth.login_failed" {
			found = true
			if bytes.Contains(auditDetailJSON(t, l), []byte("totally-wrong")) {
				t.Fatal("audit row contains the attempted password")
			}
		}
	}
	if !found {
		t.Fatal("login_failed audit row missing")
	}
}

func TestLoginRateLimit(t *testing.T) {
	a := newApp(t)
	a.setup(t, "admin")

	// Budget is 10/min per IP (burst 10); the 11th attempt is 429.
	saw429 := false
	for i := 0; i < 11; i++ {
		r := a.do(t, "POST", "/api/v1/auth/login", map[string]any{
			"identifier": "admin@example.com", "password": "wrong-password-x",
		}, nil, nil)
		if r.status == 429 {
			saw429 = true
			if r.errCode(t) != "RATE_LIMITED" {
				t.Fatalf("code = %s", r.errCode(t))
			}
			if r.header.Get("Retry-After") == "" {
				t.Fatal("missing Retry-After")
			}
			break
		}
	}
	if !saw429 {
		t.Fatal("never hit the login rate limit")
	}
}

func TestRegisterToggle(t *testing.T) {
	a := newApp(t)
	a.setup(t, "admin")

	// Registration closed by default.
	r := a.do(t, "POST", "/api/v1/auth/register", map[string]any{
		"username": "newbie", "email": "new@example.com", "password": "password-12345",
	}, nil, nil)
	assertStatus(t, "register closed", r.status, 403, r.body)

	// Open the switch directly through the settings store.
	settingsSet(t, a, "registration_enabled", true)
	r2 := a.do(t, "POST", "/api/v1/auth/register", map[string]any{
		"username": "newbie", "email": "new@example.com", "password": "password-12345",
	}, nil, a.client(t))
	assertStatus(t, "register open", r2.status, 201, r2.body)
	if r2.data(t)["user"].(map[string]any)["role"] != "member" {
		t.Fatalf("registered role: %s", r2.body)
	}

	// Duplicate registration is rejected.
	r3 := a.do(t, "POST", "/api/v1/auth/register", map[string]any{
		"username": "newbie", "email": "new2@example.com", "password": "password-12345",
	}, nil, a.client(t))
	assertStatus(t, "duplicate username", r3.status, 400, r3.body)
}

func settingsSet(t *testing.T, a *app, key string, value any) {
	t.Helper()
	store := settings.New(a.db.Client)
	if err := store.Set(context.Background(), key, value, "test"); err != nil {
		t.Fatalf("set %s: %v", key, err)
	}
}

// auditDetailJSON re-marshals an audit row's detail map for assertion.
func auditDetailJSON(t *testing.T, l *ent.AuditLog) []byte {
	t.Helper()
	if l.DetailJSON == nil {
		return nil
	}
	raw, err := json.Marshal(l.DetailJSON)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
