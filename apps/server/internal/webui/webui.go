// Package webui serves the Vite single-page app (apps/web/dist, built by
// `pnpm --filter @scenery/web build`) from inside the Go binary.
//
// It is plain static hosting with SPA fallback — the equivalent of nginx
// `try_files $uri /index.html`. There is no server rendering, no API surface
// and no per-request logic beyond mapping a URL onto the build output:
// /api/v1 and /i are served by the regular chi routes, existing files under
// dist/ (hashed assets, demo photos, fonts) are served as-is, missing files
// with an extension stay 404, and extensionless navigation paths (/gallery,
// /image/:id, /s/:code, …) return index.html so React Router can resolve
// them client-side.
package webui

import (
	"embed"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"scenery/server/internal/api"
)

// static holds apps/web/dist, copied here right before `go build` in the
// Docker server stage. The committed .gitkeep keeps `go:embed` valid in
// checkouts that have not run a web build; those then serve 404 for "/".
//
//go:embed all:static
var static embed.FS

// htmlCSP is applied to the SPA document. Vite emits same-origin module
// scripts and the first-paint theme script is inline, hence
// 'unsafe-inline' for scripts; everything stays same-origin.
const htmlCSP = "default-src 'self'; script-src 'self' 'unsafe-inline'; " +
	"style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; " +
	"font-src 'self' data:; connect-src 'self'; object-src 'none'; " +
	"base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

// Handler serves one frontend root.
type Handler struct {
	fsys fs.FS
}

// New returns the static handler. webDir (SCENERY_WEB_DIR) overrides the
// embedded copy so a freshly built dist/ can be served without rebuilding
// the binary; empty means "serve the embedded frontend".
func New(webDir string) *Handler {
	h := &Handler{fsys: fs.FS(static)}
	if webDir != "" {
		h.fsys = os.DirFS(webDir)
	} else if sub, err := fs.Sub(static, "static"); err == nil {
		h.fsys = sub
	}
	if _, err := fs.Stat(h.fsys, "index.html"); err != nil {
		slog.Warn("webui: index.html not found — frontend not embedded; build apps/web before go build, or point SCENERY_WEB_DIR at apps/web/dist")
	}
	return h
}

// ServeHTTP maps the request onto the Vite build output with SPA fallback.
// Unmatched API and image delivery paths answer with the JSON error envelope
// so API clients never receive HTML.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "405 method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Reject explicit traversal attempts before cleaning collapses them.
	if hasTraversal(r.URL.Path) {
		writeNotFound(w)
		return
	}

	// path.Clean strips ".." segments before anything touches the filesystem.
	clean := path.Clean("/" + r.URL.Path)

	if clean == "/api" || strings.HasPrefix(clean, "/api/") ||
		clean == "/i" || strings.HasPrefix(clean, "/i/") {
		api.WriteJSON(w, http.StatusNotFound, map[string]any{
			"error": map[string]string{
				"code":    "NOT_FOUND",
				"message": "资源不存在。",
			},
		})
		return
	}

	rel := strings.TrimPrefix(clean, "/")
	if rel == "" {
		h.write(w, r, "index.html")
		return
	}

	// Existing build file: hashed assets under assets/, public demo photos,
	// index.html itself, fonts, etc.
	if h.isFile(rel) {
		h.write(w, r, rel)
		return
	}

	// Missing static resource: anything under the build asset directories or
	// with a file extension must stay 404 — never fall back to index.html.
	if rel == "assets" || strings.HasPrefix(rel, "assets/") ||
		rel == "demo" || strings.HasPrefix(rel, "demo/") ||
		strings.Contains(path.Base(rel), ".") {
		writeNotFound(w)
		return
	}

	// Extensionless navigation route: hand over to the SPA document.
	h.write(w, r, "index.html")
}

func hasTraversal(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == "." || seg == ".." || strings.Contains(seg, "\\") {
			return true
		}
	}
	return false
}

func (h *Handler) isFile(rel string) bool {
	st, err := fs.Stat(h.fsys, rel)
	return err == nil && !st.IsDir()
}

func writeNotFound(w http.ResponseWriter) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-cache")
	http.Error(w, "404 page not found", http.StatusNotFound)
}

// write streams one build file with the caching and security headers its
// kind expects: hashed assets are immutable, index.html revalidates, and
// public media gets a short public cache.
func (h *Handler) write(w http.ResponseWriter, r *http.Request, name string) {
	f, err := h.fsys.Open(name)
	if err != nil {
		writeNotFound(w)
		return
	}
	defer f.Close()

	rs, ok := f.(io.ReadSeeker)
	if !ok {
		http.Error(w, "500 internal error", http.StatusInternalServerError)
		return
	}
	var mod time.Time
	if st, err := f.Stat(); err == nil {
		mod = st.ModTime()
	}

	w.Header().Set("X-Content-Type-Options", "nosniff")
	switch {
	case strings.HasSuffix(name, ".html"):
		// Documents must revalidate so a new image roll-out is picked up.
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Security-Policy", htmlCSP)
	case strings.HasPrefix(name, "assets/"):
		// Vite content-hashed chunks, styles and fonts.
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	case strings.HasPrefix(name, "demo/"):
		w.Header().Set("Cache-Control", "public, max-age=86400")
	default:
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, name, mod, rs)
}
