package admin

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"

	"scenery/server/internal/api"
	"scenery/server/internal/audit"
	"scenery/server/internal/auth"
	"scenery/server/internal/ssoconfig"
)

func (h *Handlers) ssoStore() *ssoconfig.Store {
	if h.SSO != nil {
		return h.SSO
	}
	return ssoconfig.New(h.DB.Client, h.Cfg.SecretKey, h.Cfg.OIDC)
}

func (h *Handlers) ssoCallbackURL() string {
	return strings.TrimRight(h.Cfg.PublicURL, "/") + "/api/v1/auth/sso/callback"
}

func (h *Handlers) getSSOConfig(w http.ResponseWriter, r *http.Request) {
	view, err := h.ssoStore().View(r.Context())
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	view.CallbackURL = h.ssoCallbackURL()
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": view})
}

func (h *Handlers) updateSSOConfig(w http.ResponseWriter, r *http.Request) {
	actor := auth.FromContext(r.Context())
	var patch ssoconfig.Patch
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&patch); err != nil {
		api.WriteError(w, r, api.ErrInvalid("请求体不是合法 JSON。"))
		return
	}
	store := h.ssoStore()
	before, err := store.View(r.Context())
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	updated, err := store.Update(r.Context(), patch, actor.UserID)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	updated.CallbackURL = h.ssoCallbackURL()

	changed := make([]string, 0, 9)
	if before.Enabled != updated.Enabled {
		changed = append(changed, "enabled")
	}
	if before.Issuer != updated.Issuer {
		changed = append(changed, "issuer")
	}
	if before.ClientID != updated.ClientID {
		changed = append(changed, "client_id")
	}
	if before.Scopes != updated.Scopes {
		changed = append(changed, "scopes")
	}
	if before.DisplayName != updated.DisplayName {
		changed = append(changed, "display_name")
	}
	if !reflect.DeepEqual(before.AllowedDomains, updated.AllowedDomains) {
		changed = append(changed, "allowed_domains")
	}
	if before.AutoCreate != updated.AutoCreate {
		changed = append(changed, "auto_create")
	}
	if before.SyncGroups != updated.SyncGroups {
		changed = append(changed, "sync_groups")
	}
	secretUpdated := patch.ClientSecret != nil && strings.TrimSpace(*patch.ClientSecret) != ""
	secretCleared := patch.ClearClientSecret != nil && *patch.ClearClientSecret
	if secretUpdated {
		changed = append(changed, "client_secret")
	}
	if secretCleared {
		changed = append(changed, "client_secret_cleared")
	}
	authType := actor.AuthType
	if authType == "" {
		authType = audit.AuthSession
	}
	audit.Write(r.Context(), h.DB.Client, audit.Entry{
		ActorID: actor.UserID, ActorAuthType: authType,
		Action: audit.ActionSSOConfigUpdated, TargetType: "sso_config", TargetID: "sso",
		IP:        api.ClientIP(r, h.Cfg.TrustProxy, h.Cfg.TrustProxyHops),
		UserAgent: r.UserAgent(),
		Detail: map[string]any{
			"enabled":           updated.Enabled,
			"issuer":            updated.Issuer,
			"client_id":         updated.ClientID,
			"display_name":      updated.DisplayName,
			"has_client_secret": updated.HasClientSecret,
			"source":            updated.Source,
			"secret_updated":    secretUpdated,
			"secret_cleared":    secretCleared,
			"changed":           changed,
		},
	})
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": updated})
}
