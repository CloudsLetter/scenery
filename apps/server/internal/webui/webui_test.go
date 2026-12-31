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

// export mimics the file layout `next build` writes to out/ for the routes
// this handler must map.
func export(t *testing.T) string {
	t.Helper()
	files := map[string]string{
		"index.html":            "<html>home</html>",
		"404.html":              "<html>gone</html>",
		"gallery.html":          "<html>gallery</html>",
		"gallery.txt":           "flight-payload",
		"image/_shell.html":     "<html>image shell</html>",
		"albums/_shell.html":    "<html>album shell</html>",
		"s/_shell.html":         "<html>share shell</html>",
		"_next/static/chunk.js": "console.log(1)",
		"_next/static/app.css":  "body{color:red}",
		"favicon.ico":           "icon",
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

func TestServesExportedDocuments(t *testing.T) {
	h := New(export(t))

	for _, tc := range []struct{ path, want string }{
		{"/", "<html>home</html>"},
		{"/index.html", "<html>home</html>"},
		{"/gallery", "<html>gallery</html>"},
		{"/gallery.html", "<html>gallery</html>"},
	} {
		rec := do(t, h, http.MethodGet, tc.path)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d, want 200", tc.path, rec.Code)
		}
		if got := rec.Body.String(); got != tc.want {
			t.Fatalf("%s: body %q, want %q", tc.path, got, tc.want)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Fatalf("%s: content-type %q, want text/html", tc.path, ct)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s: missing nosniff", tc.path)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Fatalf("%s: cache-control %q, want no-cache", tc.path, cc)
		}
		if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
			t.Fatalf("%s: missing CSP, got %q", tc.path, csp)
		}
	}
}

func TestDynamicRouteFallsBackToShell(t *testing.T) {
	h := New(export(t))

	for _, tc := range []struct{ path, want string }{
		{"/image/abc123", "<html>image shell</html>"},
		{"/image/abc123?size=1", "<html>image shell</html>"},
		{"/albums/xyz", "<html>album shell</html>"},
		{"/s/SHARE-CODE", "<html>share shell</html>"},
	} {
		rec := do(t, h, http.MethodGet, tc.path)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d, want 200", tc.path, rec.Code)
		}
		if got := rec.Body.String(); got != tc.want {
			t.Fatalf("%s: body %q, want %q", tc.path, got, tc.want)
		}
	}
}

func TestRSCPayloadRequestsAreExactMatch(t *testing.T) {
	h := New(export(t))

	rec := do(t, h, http.MethodGet, "/gallery.txt")
	if rec.Code != http.StatusOK || rec.Body.String() != "flight-payload" {
		t.Fatalf("/gallery.txt: %d %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("/gallery.txt content-type %q, want text/plain", ct)
	}

	// A .txt miss must answer 404 (never the shell document): the client
	// turns that into a full page load of the shell instead.
	rec = do(t, h, http.MethodGet, "/image/abc123.txt")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("/image/abc123.txt: status %d, want 404", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "image shell") {
		t.Fatalf("/image/abc123.txt served the shell document for a payload request")
	}
}

func TestUnknownPathServesExported404(t *testing.T) {
	h := New(export(t))

	rec := do(t, h, http.MethodGet, "/definitely/not/here")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d, want 404", rec.Code)
	}
	if got := rec.Body.String(); got != "<html>gone</html>" {
		t.Fatalf("body %q, want exported 404 document", got)
	}
}

func TestUnknownAPIAndDeliveryPathsStayJSON(t *testing.T) {
	h := New(export(t))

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

func TestCacheHeadersForHashedAssets(t *testing.T) {
	h := New(export(t))

	rec := do(t, h, http.MethodGet, "/_next/static/chunk.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Fatalf("cache-control %q, want immutable", cc)
	}
}

// X-Content-Type-Options: nosniff makes the browser refuse CSS/JS served with
// a sniffed text/plain type, so the real MIME must reach the wire.
func TestAssetContentTypesSurviveNosniff(t *testing.T) {
	h := New(export(t))

	for _, tc := range []struct{ path, want string }{
		{"/_next/static/app.css", "text/css"},
		{"/_next/static/chunk.js", "text/javascript"},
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
	h := New(export(t))

	for _, target := range []string{"/../../etc/passwd", "/..%2f..%2fetc/passwd", "/%2e%2e/%2e%2e/etc/passwd"} {
		rec := do(t, h, http.MethodGet, target)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s: status %d, want 404", target, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "root:") {
			t.Fatalf("%s: served a file outside the export root", target)
		}
	}
}

func TestMethodsOtherThanGetHeadAreRejected(t *testing.T) {
	h := New(export(t))

	rec := do(t, h, http.MethodPost, "/")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status %d, want 405", rec.Code)
	}
	if allow := rec.Header().Get("Allow"); allow != "GET, HEAD" {
		t.Fatalf("Allow %q, want GET, HEAD", allow)
	}
}

func TestHeadHasNoBody(t *testing.T) {
	h := New(export(t))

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
