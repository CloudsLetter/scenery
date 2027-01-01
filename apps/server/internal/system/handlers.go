// Package system exposes the site bootstrap state and the one-time setup
// wizard endpoint.
package system

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"scenery/server/ent"
	"scenery/server/ent/storagepolicy"
	"scenery/server/ent/user"
	"scenery/server/internal/api"
	"scenery/server/internal/audit"
	"scenery/server/internal/auth"
	"scenery/server/internal/db"
	"scenery/server/internal/settings"
	"scenery/server/internal/ssoconfig"
	"scenery/server/internal/vipsengine"
)

// DefaultAllowedMimes is the first-run upload whitelist without optional
// AVIF (magic-number based; SVG and other active content are rejected).
var DefaultAllowedMimes = []string{
	"image/jpeg", "image/png", "image/webp", "image/gif",
}

func allowedMimesFor(avif bool) []string {
	if !avif {
		return DefaultAllowedMimes
	}
	out := append([]string{}, DefaultAllowedMimes...)
	return append(out, "image/avif")
}

// DefaultMaxFileBytes is the first-run single-file limit.
const DefaultMaxFileBytes = 25 * 1024 * 1024

// Handlers implements system endpoints.
type Handlers struct {
	DB             *db.DB
	Settings       *settings.Store
	Guard          *auth.SetupGuard
	Engine         vipsengine.Engine
	SetupLimiter   *api.RateLimiter
	TrustProxy     bool
	TrustProxyHops int
	SSOEnabled     bool
	SSODisplayName string
	SSO            *ssoconfig.Store
}

// Route mounts the system endpoints.
func (h *Handlers) Route(r chi.Router) {
	r.Get("/system/bootstrap", h.bootstrap)
	if h.SetupLimiter != nil {
		ip := func(req *http.Request) string {
			return api.ClientIP(req, h.TrustProxy, h.TrustProxyHops)
		}
		r.With(h.SetupLimiter.Middleware(ip)).Post("/system/setup", h.setup)
		return
	}
	r.Post("/system/setup", h.setup)
}

type bootstrapDTO struct {
	SetupCompleted   bool     `json:"setup_completed"`
	RegistrationOpen bool     `json:"registration_enabled"`
	SiteName         string   `json:"site_name"`
	AllowedMimes     []string `json:"allowed_mimes"`
	MaxFileBytes     int64    `json:"max_file_bytes"`
	AvifAvailable    bool     `json:"avif_available"`
	SSOEnabled       bool     `json:"sso_enabled"`
	SSODisplayName   string   `json:"sso_display_name"`
}

func (h *Handlers) avifAvailable() bool {
	return h.Engine != nil && h.Engine.Capabilities().AVIFAvailable()
}

func (h *Handlers) bootstrap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	required, err := h.Guard.Required(ctx)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	ssoEnabled := h.SSOEnabled
	ssoDisplayName := h.SSODisplayName
	if h.SSO != nil {
		if eff, err := h.SSO.Effective(ctx); err == nil {
			ssoEnabled = eff.Config.Enabled
			ssoDisplayName = eff.Config.DisplayName
		} else {
			ssoEnabled = false
			ssoDisplayName = ssoconfig.DefaultDisplayName
			slog.WarnContext(ctx, "resolve sso config failed", "err", err)
		}
	}
	if ssoDisplayName == "" {
		ssoDisplayName = ssoconfig.DefaultDisplayName
	}
	dto := bootstrapDTO{
		SetupCompleted:   !required,
		RegistrationOpen: h.Settings.RegistrationOpen(ctx),
		SiteName:         h.Settings.SiteName(ctx),
		AllowedMimes:     allowedMimesFor(h.avifAvailable()),
		MaxFileBytes:     DefaultMaxFileBytes,
		AvifAvailable:    h.avifAvailable(),
		SSOEnabled:       !required && ssoEnabled,
		SSODisplayName:   ssoDisplayName,
	}
	if !required {
		// Surface the default policy's limits once the site is initialized.
		p, err := h.DB.StoragePolicy.Query().
			Where(storagepolicy.IsDefault(true)).
			Only(ctx)
		if err == nil {
			dto.AllowedMimes = p.AllowedMimes
			dto.MaxFileBytes = p.MaxFileBytes
		}
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": dto})
}

type setupRequest struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
	SiteName string `json:"site_name"`
}

func (h *Handlers) setup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	required, err := h.Guard.Required(ctx)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	if !required {
		audit.Write(ctx, h.DB.Client, audit.Entry{
			ActorAuthType: audit.AuthAnon, Action: audit.ActionSetupBlocked,
			IP: api.ClientIP(r, h.TrustProxy, h.TrustProxyHops), UserAgent: r.UserAgent(),
		})
		api.WriteError(w, r, api.ErrConflict("SETUP_COMPLETED", "站点已完成初始化，不可重复执行。"))
		return
	}

	var req setupRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024)).Decode(&req); err != nil {
		api.WriteError(w, r, api.ErrInvalid("请求体不是合法 JSON。"))
		return
	}

	var admin *ent.User
	err = db.RunTx(ctx, h.DB.Client, func(tx *ent.Tx) error {
		// Re-check inside the transaction and claim a singleton marker row so
		// concurrent setup requests (SQLite and PostgreSQL) can create at most
		// one admin + one default policy.
		admins, err := tx.User.Query().Where(user.RoleEQ("admin")).Count(ctx)
		if err != nil {
			return err
		}
		defaults, err := tx.StoragePolicy.Query().Where(storagepolicy.IsDefault(true)).Count(ctx)
		if err != nil {
			return err
		}
		if admins > 0 || defaults > 0 {
			return api.ErrConflict("SETUP_COMPLETED", "站点已完成初始化，不可重复执行。")
		}
		if _, err := tx.SystemSetting.Create().
			SetID("system.setup.lock").
			SetValueJSON("true").
			Save(ctx); err != nil {
			if ent.IsConstraintError(err) {
				return api.ErrConflict("SETUP_COMPLETED", "站点已完成初始化，不可重复执行。")
			}
			return err
		}
		admin, err = auth.CreateUser(ctx, tx.Client(), req.Username, req.Email, req.Password, "admin")
		if err != nil {
			return api.ErrInvalid(err.Error())
		}
		if _, err := tx.StoragePolicy.Create().
			SetName("local-default").
			SetDriverType(storagepolicy.DriverTypeLocal).
			SetIsDefault(true).
			SetMaxFileBytes(DefaultMaxFileBytes).
			SetAllowedMimes(allowedMimesFor(h.avifAvailable())).
			Save(ctx); err != nil {
			return err
		}
		siteName := req.SiteName
		if siteName == "" {
			siteName = settings.DefaultSiteName
		}
		if err := settings.New(tx.Client()).Set(ctx, settings.KeySiteName, siteName, admin.ID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		api.WriteError(w, r, err)
		return
	}

	h.Guard.MarkCompleted()
	audit.Write(ctx, h.DB.Client, audit.Entry{
		ActorID: admin.ID, ActorAuthType: audit.AuthAnon, Action: audit.ActionSetup,
		IP: api.ClientIP(r, h.TrustProxy, h.TrustProxyHops), UserAgent: r.UserAgent(),
		TargetType: "user", TargetID: admin.ID,
	})
	api.WriteJSON(w, http.StatusCreated, map[string]any{"data": auth.ToUserDTO(admin)})
}
