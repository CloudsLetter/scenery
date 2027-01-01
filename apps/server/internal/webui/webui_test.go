package webui

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// dist mimics the file layout `vite build` writes to apps/web/dist.
func dist(t *testing.T) string {
	t.Helper()
	files := map[string]string{
		"index.html":                    "<html><div id=\"root\"></div></html>",
		"assets/index-abc123.js":        "console.log(1)",
		"assets/index-abc123.css":       "body{color:red}",
		"assets/inter-latin-wght.woff2": "font-bytes",
		"demo/photo-1.jpg":              "jpeg-bytes",
		"favicon.ico":                   "icon",
	}
	dir := t.TempDir()
	for name, body := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func do(t *testing.T, h *Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestServesSPADocumentForNavigationRoutes(t *testing.T) {
	h := New(dist(t))
	const want = "<html><div id=\"root\"></div></html>"

	for _, target := range []string{
		"/",
		"/index.html",
		"/gallery",
		"/gallery?q=smoke",
		"/image/abc123",
		"/albums/xyz/images",
		"/s/SHARE-CODE",
		"/admin/users",
		"/definitely/not/here",
	} {
		rec := do(t, h, http.MethodGet, target)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d, want 200", target, rec.Code)
		}
		if got := rec.Body.String(); got != want {
			t.Fatalf("%s: body %q, want %q", target, got, want)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Fatalf("%s: content-type %q, want text/html", target, ct)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s: missing nosniff", target)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Fatalf("%s: cache-control %q, want no-cache", target, cc)
		}
		if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") ||
			!strings.Contains(csp, "script-src 'self' 'unsafe-inline'") {
			t.Fatalf("%s: missing CSP, got %q", target, csp)
		}
	}
}

func TestServesExistingStaticAssets(t *testing.T) {
	h := New(dist(t))

	for _, tc := range []struct {
		path, want, cache string
	}{
		{"/assets/index-abc123.js", "console.log(1)", "public, max-age=31536000, immutable"},
		{"/assets/index-abc123.css", "body{color:red}", "public, max-age=31536000, immutable"},
		{"/assets/inter-latin-wght.woff2", "font-bytes", "public, max-age=31536000, immutable"},
		{"/demo/photo-1.jpg", "jpeg-bytes", "public, max-age=86400"},
		{"/favicon.ico", "icon", "no-cache"},
	} {
		rec := do(t, h, http.MethodGet, tc.path)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d, want 200", tc.path, rec.Code)
		}
		if got := rec.Body.String(); got != tc.want {
			t.Fatalf("%s: body %q, want %q", tc.path, got, tc.want)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != tc.cache {
			t.Fatalf("%s: cache-control %q, want %q", tc.path, cc, tc.cache)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s: missing nosniff", tc.path)
		}
	}
}

func TestMissingStaticResourcesStay404(t *testing.T) {
	h := New(dist(t))

	for _, target := range []string{
		"/assets/missing.js",
		"/assets/",
		"/demo/missing.jpg",
		"/missing.png",
		"/gallery.txt",
		"/image/abc123.txt",
	} {
		rec := do(t, h, http.MethodGet, target)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s: status %d, want 404", target, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "<div id=\"root\">") {
			t.Fatalf("%s served index.html for a missing static resource", target)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s: missing nosniff", target)
		}
	}
}

func TestUnknownAPIAndDeliveryPathsStayJSON(t *testing.T) {
	h := New(dist(t))

	for _, target := range []string{"/api", "/api/v1/nope", "/i", "/i/abc/file.jpg"} {
		rec := do(t, h, http.MethodGet, target)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s: status %d, want 404", target, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Fatalf("%s: content-type %q, want JSON envelope", target, ct)
		}
		if body := rec.Body.String(); !strings.Contains(body, `"code":"NOT_FOUND"`) {
			t.Fatalf("%s: body %q missing NOT_FOUND envelope", target, body)
		}
	}
}

// X-Content-Type-Options: nosniff makes the browser refuse CSS/JS served with
// a sniffed text/plain type, so the real MIME must reach the wire.
func TestAssetContentTypesSurviveNosniff(t *testing.T) {
	h := New(dist(t))

	for _, tc := range []struct{ path, want string }{
		{"/assets/index-abc123.css", "text/css"},
		{"/assets/index-abc123.js", "text/javascript"},
	} {
		rec := do(t, h, http.MethodGet, tc.path)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d, want 200", tc.path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, tc.want) {
			t.Fatalf("%s: content-type %q, want %s", tc.path, ct, tc.want)
		}
	}
}

func TestPathTraversalNeverEscapesTheRoot(t *testing.T) {
	h := New(dist(t))

	for _, target := range []string{"/../../etc/passwd", "/..%2f..%2fetc/passwd", "/%2e%2e/%2e%2e/etc/passwd"} {
		rec := do(t, h, http.MethodGet, target)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s: status %d, want 404", target, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "<div id=\"root\">") {
			t.Fatalf("%s fell back to index.html", target)
		}
		if strings.Contains(rec.Body.String(), "root:") {
			t.Fatalf("%s: served a file outside the dist root", target)
		}
	}
}

func TestMethodsOtherThanGetHeadAreRejected(t *testing.T) {
	h := New(dist(t))

	rec := do(t, h, http.MethodPost, "/")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status %d, want 405", rec.Code)
	}
	if allow := rec.Header().Get("Allow"); allow != "GET, HEAD" {
		t.Fatalf("Allow %q, want GET, HEAD", allow)
	}
}

func TestHeadHasNoBody(t *testing.T) {
	h := New(dist(t))

	rec := do(t, h, http.MethodHead, "/gallery")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("HEAD wrote %d bytes", rec.Body.Len())
	}
}

// A checkout that never ran the web build embeds only the placeholder: the
// handler must answer 404 instead of panicking, and a real embedded build
// must be servable.
func TestEmbeddedFrontend(t *testing.T) {
	h := New("")
	if _, err := fs.Stat(h.fsys, "index.html"); err != nil {
		rec := do(t, h, http.MethodGet, "/")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("placeholder embed: status %d, want 404", rec.Code)
		}
		return
	}
	rec := do(t, h, http.MethodGet, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("embedded frontend: status %d, want 200 (run make verify)", rec.Code)
	}
}
