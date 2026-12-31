package api_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"scenery/server/ent"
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

func (r resp) dataList(t *testing.T) []any {
	t.Helper()
	m := r.json(t)
	d, _ := m["data"].([]any)
	return d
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

// fixture loads a test image fixture.
func fixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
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
