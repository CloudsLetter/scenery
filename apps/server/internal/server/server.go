// Package server assembles the chi router: global middleware, the setup
// gate, and every feature module's routes.
package server

import (
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"scenery/server/internal/admin"
	"scenery/server/internal/album"
	"scenery/server/internal/api"
	"scenery/server/internal/auth"
	"scenery/server/internal/config"
	"scenery/server/internal/db"
	"scenery/server/internal/delivery"
	"scenery/server/internal/image"
	"scenery/server/internal/policy"
	"scenery/server/internal/settings"
	"scenery/server/internal/share"
	"scenery/server/internal/ssoconfig"
	"scenery/server/internal/system"
	"scenery/server/internal/token"
	"scenery/server/internal/vipsengine"
	"scenery/server/internal/webui"
)

// Deps wires the server.
type Deps struct {
	Cfg    *config.Config
	DB     *db.DB
	Log    *slog.Logger
	Engine vipsengine.Engine
}

// New builds the full HTTP handler.
func New(d Deps) http.Handler {
	guard := auth.NewSetupGuard(d.DB.Client)
	sessions := auth.NewManager(d.DB.Client)
	store := settings.New(d.DB.Client)
	registry := policy.NewRegistry(d.Cfg.DataDir, d.Cfg.SecretKey)
	admin.SetSecretKey(d.Cfg.SecretKey)
	ssoStore := ssoconfig.New(d.DB.Client, d.Cfg.SecretKey, d.Cfg.OIDC)

	authHandlers := &auth.Handlers{
		DB:             d.DB,
		Sessions:       sessions,
		Settings:       store,
		Log:            d.Log,
		TrustProxy:     d.Cfg.TrustProxy,
		TrustProxyHops: d.Cfg.TrustProxyHops,
		PublicURL:      d.Cfg.PublicURL,
		SSO:            ssoStore,
	}
	systemHandlers := &system.Handlers{
		DB:             d.DB,
		Settings:       store,
		Guard:          guard,
		Engine:         d.Engine,
		TrustProxy:     d.Cfg.TrustProxy,
		TrustProxyHops: d.Cfg.TrustProxyHops,
		SSOEnabled:     d.Cfg.OIDC.Enabled,
		SSODisplayName: d.Cfg.OIDC.DisplayName,
		SSO:            ssoStore,
	}

	imageService := &image.Service{
		DB:       d.DB,
		Engine:   d.Engine,
		Settings: store,
		Registry: registry,
		TempDir:  d.Cfg.DataDir,
	}
	imageHandlers := &image.Handlers{
		Service:  imageService,
		Cfg:      d.Cfg,
		Registry: registry,
	}
	albumHandlers := &album.Handlers{
		DB:     d.DB,
		Images: imageService,
		Base:   d.Cfg.PublicURL,
	}
	tokenHandlers := &token.Handlers{DB: d.DB}
	shareHandlers := share.NewHandlers(d.DB, d.Cfg, d.Cfg.TrustProxy)
	adminHandlers := &admin.Handlers{
		DB:       d.DB,
		Cfg:      d.Cfg,
		Settings: store,
		Registry: registry,
		Engine:   d.Engine,
		SSO:      ssoStore,
	}
	deliveryHandlers := &delivery.Handler{
		DB:       d.DB,
		Cfg:      d.Cfg,
		Registry: registry,
	}

	// Sensitive endpoint budgets (per minute == burst).
	loginLimiter := api.NewRateLimiter(10)
	unlockLimiter := api.NewRateLimiter(10)
	uploadLimiter := api.NewRateLimiter(60)
	registerLimiter := api.NewRateLimiter(5)
	setupLimiter := api.NewRateLimiter(5)
	ip := func(r *http.Request) string {
		return api.ClientIP(r, d.Cfg.TrustProxy, d.Cfg.TrustProxyHops)
	}
	user := func(r *http.Request) string {
		if id := auth.FromContext(r.Context()); id != nil {
			return id.UserID
		}
		return api.ClientIP(r, d.Cfg.TrustProxy, d.Cfg.TrustProxyHops)
	}

	allowedOrigins := strings.Split(os.Getenv("SCENERY_ALLOWED_ORIGINS"), ",")

	r := chi.NewRouter()
	r.Use(api.AssignRequestID)
	r.Use(api.Logger(d.Log))
	r.Use(api.Recover(d.Log))
	r.Use(api.Timeouts(d.Cfg.ReadTimeout, d.Cfg.WriteTimeout, 10*time.Minute))
	r.Use(api.CORS(allowedOrigins))

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		api.WriteJSON(w, http.StatusOK, map[string]any{"data": map[string]string{"status": "ok"}})
	})

	// Delivery route (outside /api/v1; visibility-aware auth inside). It
	// needs identity resolution so private images remain visible to their
	// owner/admin session or bearer token.
	r.Group(func(r chi.Router) {
		r.Use(auth.Resolve(sessions, d.DB.Client, d.Cfg.TrustProxy))
		deliveryHandlers.Route(r)
	})

	r.Route("/api/v1", func(r chi.Router) {
		// Attach identity (session or bearer) and CSRF guard for the whole
		// API surface; both no-op on anonymous requests.
		r.Use(auth.Resolve(sessions, d.DB.Client, d.Cfg.TrustProxy))
		// CSRF applies to every state-changing request except the endpoints
		// that establish a new session (login/register/setup): a browser that
		// still carries an old session cookie must be able to sign in again.
		csrf := auth.CSRF
		r.Use(func(next http.Handler) http.Handler {
			guarded := csrf(next)
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Method == http.MethodPost {
					switch req.URL.Path {
					case "/api/v1/auth/login", "/api/v1/auth/register", "/api/v1/system/setup":
						next.ServeHTTP(w, req)
						return
					}
				}
				guarded.ServeHTTP(w, req)
			})
		})
		r.Use(setupGate(guard, d.Cfg.TrustProxy))

		systemHandlers.SetupLimiter = setupLimiter
		systemHandlers.Route(r)
		r.With(loginLimiter.Middleware(ip)).Post("/auth/login", authHandlers.Login())
		r.With(loginLimiter.Middleware(ip)).Get("/auth/sso/start", authHandlers.SSOStart())
		r.Get("/auth/sso/callback", authHandlers.SSOCallback())
		r.With(registerLimiter.Middleware(ip)).Post("/auth/register", authHandlers.Register())
		r.Post("/auth/logout", authHandlers.Logout())
		r.Get("/auth/me", authHandlers.Me())

		// Public share endpoints (anonymous-friendly, strictly limited).
		r.Group(func(r chi.Router) {
			r.Get("/shares/{code}", shareHandlers.Info())
			r.With(unlockLimiter.Middleware(ip)).Post("/shares/{code}/unlock", shareHandlers.Unlock())
			r.Get("/shares/{code}/images", shareHandlers.Images())
		})

		// Authenticated workspace.
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireAuth)

			// Images: reads need images:read, writes need images:write.
			r.Group(func(r chi.Router) {
				r.Use(auth.RequireScope(auth.ScopeImagesRead))
				r.Get("/images", imageHandlers.ListImages())
				r.Get("/images/{shortId}", imageHandlers.Get())
				r.Get("/trash/images", imageHandlers.TrashList())
				r.Post("/images/{shortId}/sign", imageHandlers.Sign())
			})
			r.Group(func(r chi.Router) {
				r.Use(auth.RequireScope(auth.ScopeImagesWrite))
				r.With(uploadLimiter.Middleware(user)).Post("/images", imageHandlers.Upload())
				r.Post("/images/batch", imageHandlers.Batch())
				r.Patch("/images/{shortId}", imageHandlers.Update())
				r.Delete("/images/{shortId}", imageHandlers.Delete())
				r.Post("/trash/images/{shortId}/restore", imageHandlers.Restore())
			})

			// Albums.
			r.Group(func(r chi.Router) {
				r.Use(auth.RequireScope(auth.ScopeAlbumsRead))
				r.Get("/albums", albumHandlers.ListAlbums())
				r.Get("/albums/{shortId}", albumHandlers.GetAlbum())
				r.Get("/albums/{shortId}/images", albumHandlers.ListAlbumImages())
			})
			r.Group(func(r chi.Router) {
				r.Use(auth.RequireScope(auth.ScopeAlbumsWrite))
				r.Post("/albums", albumHandlers.CreateAlbum())
				r.Patch("/albums/{shortId}", albumHandlers.UpdateAlbum())
				r.Delete("/albums/{shortId}", albumHandlers.DeleteAlbum())
			})

			// API tokens are session-only (never manageable via tokens).
			r.Group(func(r chi.Router) {
				r.Use(auth.RequireSession)
				tokenHandlers.Route(r)
			})

			// Admin surface.
			r.Group(func(r chi.Router) {
				r.Use(auth.RequireAdmin)
				adminHandlers.Route(r)
			})
		})
	})

	// Everything that is not an API, delivery or health route is a static
	// frontend document: exported HTML, hashed build assets, or the exported
	// 404 page. Unknown /api and /i paths keep the JSON envelope.
	r.NotFound(webui.New(d.Cfg.WebDir).ServeHTTP)

	return r
}

// setupGate blocks everything except bootstrap/setup until initialization
// completed. The setup wizard is reachable exactly once by design.
func setupGate(guard *auth.SetupGuard, trustProxy bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			required, err := guard.Required(r.Context())
			if err != nil {
				api.WriteError(w, r, err)
				return
			}
			if !required ||
				r.URL.Path == "/api/v1/system/bootstrap" ||
				r.URL.Path == "/api/v1/system/setup" {
				next.ServeHTTP(w, r)
				return
			}
			api.WriteError(w, r, api.NewError(http.StatusServiceUnavailable, "SETUP_REQUIRED", "站点尚未完成初始化，请先访问 /setup 创建管理员账号。"))
		})
	}
}
