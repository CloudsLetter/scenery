package auth

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"scenery/server/ent"
	"scenery/server/ent/user"
	"scenery/server/internal/api"
	"scenery/server/internal/audit"
	"scenery/server/internal/db"
	"scenery/server/internal/settings"
)

// Handlers implements the auth endpoints.
type Handlers struct {
	DB         *db.DB
	Sessions   *Manager
	Settings   *settings.Store
	Log        *slog.Logger
	TrustProxy bool
}

// UserDTO is the public user representation.
type UserDTO struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	Email      string `json:"email"`
	Role       string `json:"role"`
	Status     string `json:"status"`
	QuotaBytes int64  `json:"quota_bytes"`
	UsedBytes  int64  `json:"used_bytes"`
	CreatedAt  string `json:"created_at"`
}

// ToUserDTO converts an ent user.
func ToUserDTO(u *ent.User) UserDTO {
	return UserDTO{
		ID:         u.ID,
		Username:   u.Username,
		Email:      u.Email,
		Role:       string(u.Role),
		Status:     string(u.Status),
		QuotaBytes: u.QuotaBytes,
		UsedBytes:  u.UsedBytes,
		CreatedAt:  u.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
}

type loginRequest struct {
	Identifier string `json:"identifier"`
	Password   string `json:"password"`
}

type sessionDTO struct {
	CSRFToken string  `json:"csrf_token"`
	User      UserDTO `json:"user"`
}

func (h *Handlers) login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&req); err != nil {
		api.WriteError(w, r, api.ErrInvalid("请求体不是合法 JSON。"))
		return
	}
	ip := api.ClientIP(r, h.trustProxy())
	ua := r.UserAgent()

	identifier := strings.TrimSpace(req.Identifier)
	emailIdent := strings.ToLower(identifier)
	u, err := h.DB.User.Query().
		Where(user.Or(user.Email(emailIdent), user.Username(identifier))).
		Only(r.Context())
	if ent.IsNotFound(err) {
		audit.Write(r.Context(), h.DB.Client, audit.Entry{
			ActorAuthType: audit.AuthAnon, Action: audit.ActionLoginFailed,
			IP: ip, UserAgent: ua,
			Detail: map[string]any{"identifier": maskIdentifier(req.Identifier)},
		})
		api.WriteError(w, r, api.ErrUnauthorized("邮箱/用户名或密码不正确。"))
		return
	}
	if err != nil {
		api.WriteError(w, r, err)
		return
	}

	ok, err := VerifyPassword(req.Password, u.PasswordHash)
	if err != nil || !ok {
		audit.Write(r.Context(), h.DB.Client, audit.Entry{
			ActorID: u.ID, ActorAuthType: audit.AuthAnon, Action: audit.ActionLoginFailed,
			IP: ip, UserAgent: ua,
			Detail: map[string]any{"identifier": maskIdentifier(req.Identifier)},
		})
		api.WriteError(w, r, api.ErrUnauthorized("邮箱/用户名或密码不正确。"))
		return
	}
	if u.Status != "active" {
		audit.Write(r.Context(), h.DB.Client, audit.Entry{
			ActorID: u.ID, ActorAuthType: audit.AuthAnon, Action: audit.ActionLoginFailed,
			IP: ip, UserAgent: ua, Detail: map[string]any{"reason": "disabled"},
		})
		api.WriteError(w, r, api.ErrForbidden("该账号已被停用，请联系管理员。"))
		return
	}

	s, err := h.Sessions.Create(r.Context(), u.ID, ip, ua)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	if _, err := h.DB.User.UpdateOneID(u.ID).
		SetLastLoginAt(time.Now().UTC()).
		Save(r.Context()); err != nil {
		h.Log.Warn("update last_login_at failed", "err", err)
	}

	SetCookie(w, r, s.Token, s.ExpiresAt)
	audit.Write(r.Context(), h.DB.Client, audit.Entry{
		ActorID: u.ID, ActorAuthType: audit.AuthSession, Action: audit.ActionLogin,
		IP: ip, UserAgent: ua,
	})
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": sessionDTO{CSRFToken: s.CSRFToken, User: ToUserDTO(u)}})
}

type registerRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (h *Handlers) register(w http.ResponseWriter, r *http.Request) {
	if !h.Settings.RegistrationOpen(r.Context()) {
		api.WriteError(w, r, api.ErrForbidden("当前站点未开放注册。"))
		return
	}
	var req registerRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&req); err != nil {
		api.WriteError(w, r, api.ErrInvalid("请求体不是合法 JSON。"))
		return
	}
	u, err := CreateUser(r.Context(), h.DB.Client, req.Username, req.Email, req.Password, "member")
	if err != nil {
		api.WriteError(w, r, api.ErrInvalid(err.Error()))
		return
	}
	ip := api.ClientIP(r, h.trustProxy())
	audit.Write(r.Context(), h.DB.Client, audit.Entry{
		ActorID: u.ID, ActorAuthType: audit.AuthSession, Action: audit.ActionRegister,
		IP: ip, UserAgent: r.UserAgent(),
	})

	s, err := h.Sessions.Create(r.Context(), u.ID, ip, r.UserAgent())
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	SetCookie(w, r, s.Token, s.ExpiresAt)
	api.WriteJSON(w, http.StatusCreated, map[string]any{"data": sessionDTO{CSRFToken: s.CSRFToken, User: ToUserDTO(u)}})
}

func (h *Handlers) logout(w http.ResponseWriter, r *http.Request) {
	id := FromContext(r.Context())
	if id != nil && id.AuthType == AuthTypeSession {
		if c, err := r.Cookie(SessionCookieName); err == nil {
			if err := h.Sessions.Revoke(r.Context(), c.Value); err != nil {
				h.Log.Warn("revoke session failed", "err", err)
			}
		}
		audit.Write(r.Context(), h.DB.Client, audit.Entry{
			ActorID: id.UserID, ActorAuthType: audit.AuthSession, Action: audit.ActionLogout,
			IP: api.ClientIP(r, h.trustProxy()), UserAgent: r.UserAgent(),
		})
	}
	ClearCookie(w, r)
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": map[string]bool{"ok": true}})
}

func (h *Handlers) me(w http.ResponseWriter, r *http.Request) {
	id := FromContext(r.Context())
	if id == nil {
		api.WriteError(w, r, api.ErrUnauthorized(""))
		return
	}
	u, err := GetUser(r.Context(), h.DB.Client, id.UserID)
	if err != nil {
		api.WriteError(w, r, api.ErrUnauthorized(""))
		return
	}
	dto := ToUserDTO(u)
	if id.AuthType == AuthTypeSession {
		api.WriteJSON(w, http.StatusOK, map[string]any{"data": struct {
			UserDTO
			CSRFToken string `json:"csrf_token"`
		}{UserDTO: dto, CSRFToken: id.CSRFSecret}})
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": dto})
}

func (h *Handlers) trustProxy() bool { return h.TrustProxy }

func maskIdentifier(s string) string {
	if len(s) <= 2 {
		return "**"
	}
	return s[:1] + "***" + s[len(s)-1:]
}
