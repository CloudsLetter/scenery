// Package webui serves the statically exported frontend (Next.js
// `output: "export"`, built by `pnpm --filter @scenery/web build` → out/)
// from inside the Go binary.
//
// It is plain file hosting — the equivalent of nginx try_files. There is no
// server rendering, no API surface and no per-request logic beyond mapping a
// URL onto an exported file: /api/v1 and /i are served by the regular chi
// routes, and this package is the NotFound fallback for everything else.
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

// static holds apps/web/out, copied here right before `go build` in the
// Docker server stage. The committed .gitkeep keeps `go:embed` valid in
// checkouts that have not run a web build; those then serve 404 for "/".
//
//go:embed all:static
var static embed.FS

// shellRoutes maps a dynamic route prefix to the shell document Next exported
// for that route's placeholder param. It must stay in sync with
// generateStaticParams() in apps/web/src/app/**/[shortId|code]/page.tsx
// (placeholder "_shell"); apps/web/scripts/check-export.mjs fails the web
// build when one of these files is missing from out/.
var shellRoutes = map[string]string{
	"/image/":  "image/_shell.html",
	"/albums/": "albums/_shell.html",
	"/s/":      "s/_shell.html",
}

// htmlCSP is applied to served documents. Next emits inline bootstrap
// scripts, hence 'unsafe-inline' for scripts; everything stays same-origin.
const htmlCSP = "default-src 'self'; script-src 'self' 'unsafe-inline'; " +
	"style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; " +
	"font-src 'self' data:; connect-src 'self'; object-src 'none'; " +
	"base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

// Handler serves one frontend root.
type Handler struct {
	fsys fs.FS
}

// New returns the static handler. webDir (SCENERY_WEB_DIR) overrides the
// embedded copy so a freshly exported out/ can be served without rebuilding
// the binary; empty means "serve the embedded frontend".
func New(webDir string) *Handler {
	h := &Handler{fsys: fs.FS(static)}
	if webDir != "" {
		h.fsys = os.DirFS(webDir)
	} else if sub, err := fs.Sub(static, "static"); err == nil {
		h.fsys = sub
	}
	if _, err := fs.Stat(h.fsys, "index.html"); err != nil {
		slog.Warn("webui: index.html not found — frontend not embedded; build apps/web before go build, or point SCENERY_WEB_DIR at an export")
	}
	return h
}

// ServeHTTP maps the request onto an exported file. Unmatched API and image
// delivery paths answer with the JSON error envelope so API clients never
// receive HTML; every other miss falls back to the exported 404 document.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "405 method not allowed", http.StatusMethodNotAllowed)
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

	name, ok := h.resolve(clean)
	if !ok {
		h.write(w, r, "404.html", http.StatusNotFound)
		return
	}
	h.write(w, r, name, http.StatusOK)
}

// resolve maps a cleaned URL path onto an exported file name.
func (h *Handler) resolve(clean string) (string, bool) {
	rel := strings.TrimPrefix(clean, "/")
	if rel == "" {
		rel = "index.html"
	}
	// Exact file: public/ assets, _next/static chunks, *.html, *.txt.
	if h.isFile(rel) {
		return rel, true
	}
	// Extensionless route: /gallery → gallery.html (and /gallery/ → index).
	if !strings.HasSuffix(rel, ".html") && !strings.HasSuffix(rel, ".txt") {
		if h.isFile(rel + ".html") {
			return rel + ".html", true
		}
		if h.isFile(path.Join(rel, "index.html")) {
			return path.Join(rel, "index.html"), true
		}
		// Dynamic detail route: /image/<id> → the exported shell. RSC
		// payload requests (*.txt) deliberately stay exact-match only, so a
		// miss turns into a full page load of the shell instead.
		for prefix, shell := range shellRoutes {
			if strings.HasPrefix(clean, prefix) && h.isFile(shell) {
				return shell, true
			}
		}
	}
	return "", false
}

func (h *Handler) isFile(rel string) bool {
	st, err := fs.Stat(h.fsys, rel)
	return err == nil && !st.IsDir()
}

// statusWriter lets the handler force a status (the 404 fallback document)
// while still letting http.ServeContent run its own Content-Type detection
// and precondition handling: it must not be flushed before ServeContent has
// written its headers, otherwise every document falls back to sniffing and
// CSS/JS come out as text/plain (blocked by X-Content-Type-Options: nosniff).
type statusWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (w *statusWriter) WriteHeader(code int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	if code == http.StatusOK {
		code = w.status
	}
	w.ResponseWriter.WriteHeader(code)
}

// write streams one exported file with the caching and security headers its
// kind expects: hashed build assets are immutable, documents revalidate.
func (h *Handler) write(w http.ResponseWriter, r *http.Request, name string, status int) {
	f, err := h.fsys.Open(name)
	if err != nil {
		if status != http.StatusNotFound {
			h.write(w, r, "404.html", http.StatusNotFound)
			return
		}
		http.Error(w, "404 page not found", http.StatusNotFound)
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
	case strings.HasPrefix(name, "_next/static/"):
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	default:
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeContent(&statusWriter{ResponseWriter: w, status: status}, r, name, mod, rs)
}
