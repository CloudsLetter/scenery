// Package api_test runs the HTTP integration suite against a real server
// (chi + ent + SQLite + Argon2id + libvips) on temp directories. No mocks.
package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"scenery/server/ent"
	"scenery/server/internal/config"
	"scenery/server/internal/db"
	"scenery/server/internal/server"
	"scenery/server/internal/settings"
	"scenery/server/internal/vipsengine"
)

var testEngine vipsengine.Engine

func TestMain(m *testing.M) {
	testEngine = vipsengine.New()
	if err := testEngine.Startup(); err != nil {
		fmt.Fprintln(os.Stderr, "vips startup:", err)
		os.Exit(1)
	}
	code := m.Run()
	testEngine.Shutdown()
	os.Exit(code)
}

type app struct {
	ts  *httptest.Server
	db  *db.DB
	dir string
}

func newApp(t *testing.T) *app {
	t.Helper()
	return newAppWithConfig(t, nil)
}

func newAppWithConfig(t *testing.T, configure func(*config.Config)) *app {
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
		Addr:      ":0",
		DataDir:   dir,
		Driver:    "sqlite3",
		DSN:       filepath.Join(dir, "test.db"),
		SecretKey: bytes.Repeat([]byte{0x42}, 32),
		PublicURL: "http://test.local",
	}
	if configure != nil {
		configure(cfg)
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

// upload performs a real multipart upload against the API. auth (when
// non-empty) is used as the Authorization header value (Bearer tokens skip
// CSRF by design).
func (a *app) upload(t *testing.T, client *http.Client, csrf string, filename string, data []byte, fields map[string]string) resp {
	return a.uploadAuth(t, client, csrf, filename, data, fields, "")
}

// uploadAuth is upload with an explicit Authorization header.
func (a *app) uploadAuth(t *testing.T, client *http.Client, csrf, filename string, data []byte, fields map[string]string, auth string) resp {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(data); err != nil {
		t.Fatal(err)
	}
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest("POST", a.ts.URL+"/api/v1/images", &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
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

// allBlobs lists physical blobs (assertions on dedup/refcount).
func allBlobs(a *app) []*ent.Blob {
	rows, err := a.db.Blob.Query().All(context.Background())
	if err != nil {
		return nil
	}
	return rows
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

func (r resp) dataList(t *testing.T) []any {
	t.Helper()
	m := r.json(t)
	d, _ := m["data"].([]any)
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

// setup performs the one-time wizard and returns a logged-in client + csrf.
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
	return a.login(t, username+"@example.com")
}

// login returns a session client + csrf token.
func (a *app) login(t *testing.T, identifier string) (*http.Client, string) {
	t.Helper()
	c := a.client(t)
	lr := a.do(t, "POST", "/api/v1/auth/login", map[string]any{
		"identifier": identifier,
		"password":   "password-12345",
	}, nil, c)
	if lr.status != 200 {
		t.Fatalf("login %s status %d: %s", identifier, lr.status, lr.body)
	}
	csrf := lr.data(t)["csrf_token"].(string)
	return c, csrf
}

// register creates a member account (registration must be open).
func (a *app) register(t *testing.T, username string) (*http.Client, string) {
	t.Helper()
	c := a.client(t)
	r := a.do(t, "POST", "/api/v1/auth/register", map[string]any{
		"username": username, "email": username + "@example.com", "password": "password-12345",
	}, nil, c)
	if r.status != 201 {
		t.Fatalf("register %s: %d %s", username, r.status, r.body)
	}
	csrf := r.data(t)["csrf_token"].(string)
	return c, csrf
}

func assertStatus(t *testing.T, what string, got, want int, body []byte) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: status %d, want %d (%s)", what, got, want, string(body))
	}
}

// fixture loads a test image fixture.
func fixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func settingsSet(t *testing.T, a *app, key string, value any) {
	t.Helper()
	store := settings.New(a.db.Client)
	if err := store.Set(context.Background(), key, value, "test"); err != nil {
		t.Fatalf("set %s: %v", key, err)
	}
}

// filepathWalk walks the app's data dir calling fn for each file path.
func filepathWalk(a *app, fn func(string) bool) error {
	return filepath.Walk(a.dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		if fn(path) {
			return filepath.SkipAll
		}
		return nil
	})
}

// csrfHeader builds the CSRF header for session-authenticated state changes.
func csrfHeader(token string) map[string]string {
	return map[string]string{"X-CSRF-Token": token}
}
