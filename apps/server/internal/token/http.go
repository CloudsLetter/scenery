// Package token implements the API token management endpoints.
package token

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"scenery/server/ent"
	"scenery/server/ent/apitoken"
	"scenery/server/internal/api"
	"scenery/server/internal/audit"
	"scenery/server/internal/auth"
	"scenery/server/internal/db"
)

// Handlers implements the token endpoints (session-only by design).
type Handlers struct {
	DB *db.DB
}

// Route mounts the endpoints.
func (h *Handlers) Route(r chi.Router) {
	r.Get("/tokens", h.list)
	r.Post("/tokens", h.create)
	r.Delete("/tokens/{id}", h.revoke)
}

func dto(t *ent.APIToken) map[string]any {
	return map[string]any{
		"id":           t.ID,
		"name":         t.Name,
		"token_prefix": t.TokenPrefix,
		"scopes":       t.Scopes,
		"created_at":   iso(t.CreatedAt),
		"last_used_at": isoPtr(t.LastUsedAt),
		"expires_at":   isoPtr(t.ExpiresAt),
		"revoked_at":   isoPtr(t.RevokedAt),
	}
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	rows, err := h.DB.APIToken.Query().
		Where(apitoken.UserID(id.UserID)).
		Order(ent.Desc(apitoken.FieldCreatedAt)).
		All(r.Context())
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, t := range rows {
		out = append(out, dto(t))
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": out})
}

type createRequest struct {
	Name      string   `json:"name"`
	Scopes    []string `json:"scopes"`
	ExpiresAt *string  `json:"expires_at"`
}

func (h *Handlers) create(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	var req createRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		api.WriteError(w, r, api.ErrInvalid("请求体不是合法 JSON。"))
		return
	}
	if len(req.Name) < 1 || len(req.Name) > 64 {
		api.WriteError(w, r, api.ErrInvalid("Token 名称长度须为 1–64 个字符。"))
		return
	}
	var expires *time.Time
	if req.ExpiresAt != nil && *req.ExpiresAt != "" {
		t, err := time.Parse(time.RFC3339, *req.ExpiresAt)
		if err != nil {
			api.WriteError(w, r, api.ErrInvalid("过期时间格式不正确。"))
			return
		}
		expires = &t
	}
	// The admin scope is reserved for admin accounts.
	for _, s := range req.Scopes {
		if s == auth.ScopeAdmin && !id.IsAdmin() {
			api.WriteError(w, r, api.ErrForbidden("仅管理员可创建 admin 作用域的 Token。"))
			return
		}
	}

	tokID, prefix, plain, err := auth.CreateToken(r.Context(), h.DB.Client, id.UserID, req.Name, req.Scopes, expires)
	if err != nil {
		api.WriteError(w, r, api.ErrInvalid(err.Error()))
		return
	}
	audit.Write(r.Context(), h.DB.Client, audit.Entry{
		ActorID: id.UserID, ActorAuthType: audit.AuthSession,
		Action: audit.ActionTokenCreated, TargetType: "token", TargetID: prefix,
	})
	row, err := h.DB.APIToken.Get(r.Context(), tokID)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusCreated, map[string]any{"data": map[string]any{
		"plain_token": plain,
		"token":       dto(row),
	}})
}

func (h *Handlers) revoke(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	if err := auth.RevokeToken(r.Context(), h.DB.Client, id.UserID, chi.URLParam(r, "id")); err != nil {
		if err == auth.ErrTokenNotFound {
			api.WriteError(w, r, api.ErrNotFound("Token 不存在或已吊销。"))
			return
		}
		api.WriteError(w, r, err)
		return
	}
	audit.Write(r.Context(), h.DB.Client, audit.Entry{
		ActorID: id.UserID, ActorAuthType: audit.AuthSession,
		Action: audit.ActionTokenRevoked, TargetType: "token", TargetID: chi.URLParam(r, "id"),
	})
	w.WriteHeader(http.StatusNoContent)
}

func iso(t time.Time) string { return t.UTC().Format(time.RFC3339) }
func isoPtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return iso(*t)
}
