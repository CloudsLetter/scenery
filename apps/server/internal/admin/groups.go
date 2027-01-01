package admin

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"scenery/server/ent"
	entgroup "scenery/server/ent/group"
	"scenery/server/internal/api"
	"scenery/server/internal/audit"
	"scenery/server/internal/auth"
)

func groupDTO(r *http.Request, g *ent.Group) map[string]any {
	members, _ := g.QueryUsers().Count(r.Context())
	return map[string]any{
		"id":           g.ID,
		"name":         g.Name,
		"description":  g.Description,
		"permissions":  g.Permissions,
		"member_count": members,
		"created_at":   g.CreatedAt.UTC().Format(time.RFC3339),
		"updated_at":   g.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

type groupRequest struct {
	Name        *string   `json:"name"`
	Description *string   `json:"description"`
	Permissions *[]string `json:"permissions"`
}

func validateGroupName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", api.ErrInvalid("分组名称不能为空。")
	}
	if len(name) > 64 {
		return "", api.ErrInvalid("分组名称最多 64 个字符。")
	}
	return name, nil
}

func (h *Handlers) listGroups(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.Group.Query().
		Order(ent.Asc(entgroup.FieldCreatedAt), ent.Asc(entgroup.FieldID)).
		All(r.Context())
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, g := range rows {
		out = append(out, groupDTO(r, g))
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": out})
}

func (h *Handlers) createGroup(w http.ResponseWriter, r *http.Request) {
	actor := auth.FromContext(r.Context())
	var req groupRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		api.WriteError(w, r, api.ErrInvalid("请求体不是合法 JSON。"))
		return
	}
	if req.Name == nil {
		api.WriteError(w, r, api.ErrInvalid("分组名称不能为空。"))
		return
	}
	name, err := validateGroupName(*req.Name)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	description := ""
	if req.Description != nil {
		description = strings.TrimSpace(*req.Description)
		if len(description) > 255 {
			api.WriteError(w, r, api.ErrInvalid("分组描述最多 255 个字符。"))
			return
		}
	}
	permissions := []string{}
	if req.Permissions != nil {
		normalized, err := auth.NormalizeGroupPermissions(*req.Permissions)
		if err != nil {
			api.WriteError(w, r, api.ErrInvalid(err.Error()))
			return
		}
		permissions = normalized
	}
	created, err := h.DB.Group.Create().
		SetName(name).
		SetDescription(description).
		SetPermissions(permissions).
		Save(r.Context())
	if ent.IsConstraintError(err) {
		api.WriteError(w, r, api.ErrConflict("GROUP_NAME_TAKEN", "分组名称已存在。"))
		return
	}
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	audit.Write(r.Context(), h.DB.Client, audit.Entry{
		ActorID: actor.UserID, ActorAuthType: audit.AuthSession,
		Action: audit.ActionGroupCreated, TargetType: "group", TargetID: created.ID,
	})
	api.WriteJSON(w, http.StatusCreated, map[string]any{"data": groupDTO(r, created)})
}

func (h *Handlers) updateGroup(w http.ResponseWriter, r *http.Request) {
	actor := auth.FromContext(r.Context())
	target, err := h.DB.Group.Get(r.Context(), chi.URLParam(r, "id"))
	if ent.IsNotFound(err) {
		api.WriteError(w, r, api.ErrNotFound("分组不存在。"))
		return
	}
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	var req groupRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		api.WriteError(w, r, api.ErrInvalid("请求体不是合法 JSON。"))
		return
	}
	upd := h.DB.Group.UpdateOneID(target.ID)
	if req.Name != nil {
		name, err := validateGroupName(*req.Name)
		if err != nil {
			api.WriteError(w, r, err)
			return
		}
		upd = upd.SetName(name)
	}
	if req.Description != nil {
		description := strings.TrimSpace(*req.Description)
		if len(description) > 255 {
			api.WriteError(w, r, api.ErrInvalid("分组描述最多 255 个字符。"))
			return
		}
		upd = upd.SetDescription(description)
	}
	if req.Permissions != nil {
		normalized, err := auth.NormalizeGroupPermissions(*req.Permissions)
		if err != nil {
			api.WriteError(w, r, api.ErrInvalid(err.Error()))
			return
		}
		upd = upd.SetPermissions(normalized)
	}
	updated, err := upd.Save(r.Context())
	if ent.IsConstraintError(err) {
		api.WriteError(w, r, api.ErrConflict("GROUP_NAME_TAKEN", "分组名称已存在。"))
		return
	}
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	audit.Write(r.Context(), h.DB.Client, audit.Entry{
		ActorID: actor.UserID, ActorAuthType: audit.AuthSession,
		Action: audit.ActionGroupUpdated, TargetType: "group", TargetID: target.ID,
	})
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": groupDTO(r, updated)})
}

func (h *Handlers) deleteGroup(w http.ResponseWriter, r *http.Request) {
	actor := auth.FromContext(r.Context())
	id := chi.URLParam(r, "id")
	target, err := h.DB.Group.Get(r.Context(), id)
	if ent.IsNotFound(err) {
		api.WriteError(w, r, api.ErrNotFound("分组不存在。"))
		return
	}
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	if _, err := h.DB.Group.UpdateOneID(id).ClearUsers().Save(r.Context()); err != nil {
		api.WriteError(w, r, err)
		return
	}
	if err := h.DB.Group.DeleteOneID(id).Exec(r.Context()); err != nil {
		api.WriteError(w, r, err)
		return
	}
	audit.Write(r.Context(), h.DB.Client, audit.Entry{
		ActorID: actor.UserID, ActorAuthType: audit.AuthSession,
		Action: audit.ActionGroupDeleted, TargetType: "group", TargetID: target.ID,
	})
	w.WriteHeader(http.StatusNoContent)
}
