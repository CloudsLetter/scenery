package auth

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"scenery/server/ent"
	"scenery/server/internal/api"
)

// Resolve attaches the request identity (session cookie or bearer token) to
// the context when credentials are present and valid. Public routes proceed
// anonymously.
func Resolve(mgr *Manager, client *ent.Client, trustProxy bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if c, err := r.Cookie(SessionCookieName); err == nil && c.Value != "" {
				s, err := mgr.Validate(r.Context(), c.Value)
				if err == nil {
					id, err := mgr.IdentityFromSession(r.Context(), s)
					if err == nil {
						next.ServeHTTP(w, r.WithContext(WithIdentity(r.Context(), id)))
						return
					}
				}
				// Invalid session cookie: clear it and continue anonymously.
				ClearCookie(w, r, trustProxy)
			}
			h := r.Header.Get("Authorization")
			if strings.HasPrefix(h, "Bearer ") {
				id, err := ValidateToken(r.Context(), client, strings.TrimSpace(strings.TrimPrefix(h, "Bearer ")))
				if err == nil {
					next.ServeHTTP(w, r.WithContext(WithIdentity(r.Context(), id)))
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireAuth rejects anonymous requests.
func RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id, ok := Require(r); ok {
			next.ServeHTTP(w, r.WithContext(WithIdentity(r.Context(), id)))
			return
		}
		api.WriteError(w, r, api.ErrUnauthorized(""))
	})
}

// RequireScope demands an authenticated identity holding the scope (sessions
// pass any scope; tokens need the explicit grant).
func RequireScope(scope string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := FromContext(r.Context())
			if id == nil {
				api.WriteError(w, r, api.ErrUnauthorized(""))
				return
			}
			if !id.HasScope(scope) {
				api.WriteError(w, r, api.NewError(http.StatusForbidden, "SCOPE_REQUIRED", "当前凭证不具备所需权限（"+scope+"）。"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireAdmin demands the admin role (via session or admin-scoped token).
func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := FromContext(r.Context())
		if id == nil {
			api.WriteError(w, r, api.ErrUnauthorized(""))
			return
		}
		if !id.IsAdmin() || (id.AuthType == AuthTypeToken && !id.HasScope(ScopeAdmin)) {
			api.WriteError(w, r, api.ErrForbidden("需要管理员权限。"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireSession rejects bearer-token requests (session-only endpoints such
// as token management itself).
func RequireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := FromContext(r.Context())
		if id == nil {
			api.WriteError(w, r, api.ErrUnauthorized(""))
			return
		}
		if id.AuthType != AuthTypeSession {
			api.WriteError(w, r, api.ErrForbidden("该接口仅支持浏览器会话访问。"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// CSRF guards state-changing session-authenticated requests: the client must
// echo the per-session X-CSRF-Token. Bearer-token requests are exempt (no
// ambient cookie authority to ride).
func CSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		id := FromContext(r.Context())
		if id == nil || id.AuthType != AuthTypeSession {
			next.ServeHTTP(w, r)
			return
		}
		got := r.Header.Get("X-CSRF-Token")
		if got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(id.CSRFSecret)) != 1 {
			api.WriteError(w, r, api.NewError(http.StatusForbidden, "CSRF_FAILED", "缺少或错误的 CSRF 令牌，请刷新页面重试。"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Route mounts the auth endpoints.
func (h *Handlers) Route(r chi.Router) {
	r.Post("/auth/login", h.login)
	r.Post("/auth/register", h.register)
	r.Post("/auth/logout", h.logout)
	r.Get("/auth/me", h.me)
}

// Login exposes the login handler for middleware-wrapped mounting.
func (h *Handlers) Login() http.HandlerFunc { return h.login }

// Register exposes the register handler.
func (h *Handlers) Register() http.HandlerFunc { return h.register }

// Logout exposes the logout handler.
func (h *Handlers) Logout() http.HandlerFunc { return h.logout }

// Me exposes the me handler.
func (h *Handlers) Me() http.HandlerFunc { return h.me }
