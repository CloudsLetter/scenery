// Package admin implements the system management endpoints: storage
// policies (secrets encrypted at rest, never echoed back), users, settings
// and audit log search.
package admin

import (
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"scenery/server/ent"
	"scenery/server/ent/auditlog"
	"scenery/server/ent/blob"
	entgroup "scenery/server/ent/group"
	"scenery/server/ent/predicate"
	"scenery/server/ent/storagepolicy"
	"scenery/server/ent/user"
	"scenery/server/internal/api"
	"scenery/server/internal/audit"
	"scenery/server/internal/auth"
	"scenery/server/internal/config"
	"scenery/server/internal/db"
	"scenery/server/internal/policy"
	"scenery/server/internal/settings"
	"scenery/server/internal/ssoconfig"
	"scenery/server/internal/storage"
	s3drv "scenery/server/internal/storage/s3"
	"scenery/server/internal/vipsengine"
)

// Handlers implements the admin endpoints.
type Handlers struct {
	DB       *db.DB
	Cfg      *config.Config
	Settings *settings.Store
	Registry *policy.Registry
	Engine   vipsengine.Engine
	SSO      *ssoconfig.Store
}

// Route mounts the endpoints under an admin-guarded group.
func (h *Handlers) Route(r chi.Router) {
	r.Get("/admin/storage-policies", h.listPolicies)
	r.Post("/admin/storage-policies", h.createPolicy)
	r.Patch("/admin/storage-policies/{id}", h.updatePolicy)
	r.Delete("/admin/storage-policies/{id}", h.deletePolicy)
	r.Post("/admin/storage-policies/{id}/test", h.testPolicy)
	r.Get("/admin/users", h.listUsers)
	r.Patch("/admin/users/{id}", h.updateUser)
	r.Get("/admin/groups", h.listGroups)
	r.Post("/admin/groups", h.createGroup)
	r.Patch("/admin/groups/{id}", h.updateGroup)
	r.Delete("/admin/groups/{id}", h.deleteGroup)
	r.Get("/admin/settings", h.getSettings)
	r.Patch("/admin/settings", h.updateSettings)
	r.Get("/admin/sso-config", h.getSSOConfig)
	r.Patch("/admin/sso-config", h.updateSSOConfig)
	r.Get("/admin/audit-logs", h.listAuditLogs)
}

const maxPolicyFileBytes = 100 * 1024 * 1024

func (h *Handlers) avifAvailable() bool {
	return h.Engine != nil && h.Engine.Capabilities().AVIFAvailable()
}

// ---- storage policies -------------------------------------------------------

type policyUpsert struct {
	Name         string   `json:"name"`
	DriverType   string   `json:"driver_type"`
	IsDefault    bool     `json:"is_default"`
	CustomDomain *string  `json:"custom_domain"`
	MaxFileBytes *int64   `json:"max_file_bytes"`
	AllowedMimes []string `json:"allowed_mimes"`
	Local        *struct {
		Root string `json:"root"`
	} `json:"local"`
	S3 *struct {
		Endpoint     string `json:"endpoint"`
		Region       string `json:"region"`
		Bucket       string `json:"bucket"`
		BasePath     string `json:"base_path"`
		UsePathStyle bool   `json:"use_path_style"`
		AccessKeyID  string `json:"access_key_id"`
		SecretKey    string `json:"secret_access_key"`
	} `json:"s3"`
}

func policyDTO(p *ent.StoragePolicy) map[string]any {
	dto := map[string]any{
		"id":             p.ID,
		"name":           p.Name,
		"driver_type":    string(p.DriverType),
		"is_default":     p.IsDefault,
		"max_file_bytes": p.MaxFileBytes,
		"allowed_mimes":  p.AllowedMimes,
		"custom_domain":  strPtr(p.CustomDomain),
	}
	if p.DriverType == "local" {
		root := ""
		if p.ConfigEncrypted != nil {
			if raw, err := storage.DecryptSecret(hCfgSecret(), *p.ConfigEncrypted); err == nil {
				var cfg struct {
					Root string `json:"root"`
				}
				if json.Unmarshal(raw, &cfg) == nil {
					root = cfg.Root
				}
			}
		}
		dto["local"] = map[string]any{"root": root}
	}
	if p.DriverType == "s3" && p.ConfigEncrypted != nil {
		if raw, err := storage.DecryptSecret(hCfgSecret(), *p.ConfigEncrypted); err == nil {
			var cfg s3drv.Config
			if json.Unmarshal(raw, &cfg) == nil {
				dto["s3"] = map[string]any{
					"endpoint":       cfg.Endpoint,
					"region":         cfg.Region,
					"bucket":         cfg.Bucket,
					"base_path":      cfg.BasePath,
					"use_path_style": cfg.UsePathStyle,
					"access_key_id":  cfg.AccessKeyID,
					"has_secret":     cfg.SecretKey != "",
				}
			}
		}
	}
	return dto
}

// secretFor is set at wiring time to avoid threading the key through every
// handler signature.
var secretFor func() []byte

// SetSecretKey wires the instance key for policy DTO masking.
func SetSecretKey(key []byte) { secretFor = func() []byte { return key } }

func hCfgSecret() []byte { return secretFor() }

func (h *Handlers) listPolicies(w http.ResponseWriter, r *http.Request) {
	rows, err := h.DB.StoragePolicy.Query().Order(ent.Asc(storagepolicy.FieldCreatedAt)).All(r.Context())
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, p := range rows {
		out = append(out, policyDTO(p))
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": out})
}

func (h *Handlers) buildPolicyRow(r *http.Request, req policyUpsert, existing *ent.StoragePolicy) error {
	if req.Name == "" || len(req.Name) > 64 {
		return api.ErrInvalid("策略名称长度须为 1–64 个字符。")
	}
	if req.DriverType != "local" && req.DriverType != "s3" {
		return api.ErrInvalid("驱动类型必须是 local 或 s3。")
	}
	if req.CustomDomain != nil && *req.CustomDomain != "" && len(*req.CustomDomain) > 255 {
		return api.ErrInvalid("自定义域名过长。")
	}
	if req.MaxFileBytes != nil && (*req.MaxFileBytes <= 0 || *req.MaxFileBytes > maxPolicyFileBytes) {
		return api.ErrInvalid("单文件大小上限须为 1 字节至 100 MiB。")
	}
	return nil
}

func validateLocalRoot(req policyUpsert) (string, error) {
	if req.DriverType != "local" || req.Local == nil || req.Local.Root == "" {
		return "", nil
	}
	root := strings.TrimSpace(req.Local.Root)
	if strings.HasPrefix(root, "/") || root == "." || root == ".." || strings.HasPrefix(root, "../") {
		return "", api.ErrInvalid("本地存储根目录必须是数据目录下的相对子目录。")
	}
	clean := path.Clean(root)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", api.ErrInvalid("本地存储根目录不合法。")
	}
	return clean, nil
}

func (h *Handlers) createPolicy(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	var req policyUpsert
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		api.WriteError(w, r, api.ErrInvalid("请求体不是合法 JSON。"))
		return
	}
	if err := h.buildPolicyRow(r, req, nil); err != nil {
		api.WriteError(w, r, err)
		return
	}
	localRoot, err := validateLocalRoot(req)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}

	allowed := req.AllowedMimes
	if len(allowed) == 0 {
		allowed = []string{"image/jpeg", "image/png", "image/webp", "image/gif"}
	}
	var sealed []byte
	switch req.DriverType {
	case "local":
		var err error
		sealed, err = storage.EncryptSecret(h.Cfg.SecretKey, mustJSON(map[string]string{"root": localRoot}))
		if err != nil {
			api.WriteError(w, r, err)
			return
		}
	case "s3":
		if req.S3 == nil || req.S3.Bucket == "" || req.S3.AccessKeyID == "" || req.S3.SecretKey == "" {
			api.WriteError(w, r, api.ErrInvalid("S3 策略需要 bucket、Access Key ID 与 Secret Access Key。"))
			return
		}
		cfg := s3drv.Config{
			Endpoint: req.S3.Endpoint, Region: req.S3.Region, Bucket: req.S3.Bucket,
			BasePath: req.S3.BasePath, UsePathStyle: req.S3.UsePathStyle,
			AccessKeyID: req.S3.AccessKeyID, SecretKey: req.S3.SecretKey,
		}
		if err := cfg.Validate(); err != nil {
			api.WriteError(w, r, api.ErrInvalid(err.Error()))
			return
		}
		var err error
		sealed, err = storage.EncryptSecret(h.Cfg.SecretKey, mustJSON(cfg))
		if err != nil {
			api.WriteError(w, r, err)
			return
		}
	}
	domain := ""
	if req.CustomDomain != nil {
		domain = strings.TrimRight(strings.TrimSpace(*req.CustomDomain), "/")
	}

	var created *ent.StoragePolicy
	err = db.RunTx(r.Context(), h.DB.Client, func(tx *ent.Tx) error {
		if req.IsDefault {
			if _, err := tx.StoragePolicy.Update().
				Where(storagepolicy.IsDefault(true)).
				SetIsDefault(false).
				Save(r.Context()); err != nil {
				return err
			}
		}
		maxBytes := int64(25 * 1024 * 1024)
		if req.MaxFileBytes != nil && *req.MaxFileBytes > 0 {
			maxBytes = *req.MaxFileBytes
		}
		c := tx.StoragePolicy.Create().
			SetName(req.Name).
			SetDriverType(storagepolicy.DriverType(req.DriverType)).
			SetIsDefault(req.IsDefault).
			SetMaxFileBytes(maxBytes).
			SetAllowedMimes(allowed).
			SetConfigEncrypted(sealed)
		if domain != "" {
			c = c.SetCustomDomain(domain)
		}
		var err error
		created, err = c.Save(r.Context())
		return err
	})
	if err != nil {
		if ent.IsConstraintError(err) {
			err = api.ErrConflict("ALREADY_EXISTS", "策略名称已存在或默认策略冲突。")
		}
		api.WriteError(w, r, err)
		return
	}
	h.Registry.Invalidate()
	audit.Write(r.Context(), h.DB.Client, audit.Entry{
		ActorID: id.UserID, ActorAuthType: audit.AuthSession,
		Action: audit.ActionPolicyCreated, TargetType: "policy", TargetID: created.ID,
	})
	api.WriteJSON(w, http.StatusCreated, map[string]any{"data": policyDTO(created)})
}

func mustJSON(v any) []byte {
	raw, _ := json.Marshal(v)
	return raw
}

func (h *Handlers) updatePolicy(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	p, err := h.DB.StoragePolicy.Get(r.Context(), chi.URLParam(r, "id"))
	if ent.IsNotFound(err) {
		api.WriteError(w, r, api.ErrNotFound("策略不存在。"))
		return
	}
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	var req policyUpsert
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		api.WriteError(w, r, api.ErrInvalid("请求体不是合法 JSON。"))
		return
	}
	if err := h.buildPolicyRow(r, req, p); err != nil {
		api.WriteError(w, r, err)
		return
	}
	if p.IsDefault && !req.IsDefault {
		api.WriteError(w, r, api.ErrConflict("DEFAULT_REQUIRED", "必须至少保留一个默认存储策略，请先将其他策略设为默认。"))
		return
	}
	localRoot, err := validateLocalRoot(req)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	if refs, _ := h.DB.Blob.Query().Where(blob.StoragePolicyID(p.ID)).Count(r.Context()); refs > 0 {
		if req.DriverType != string(p.DriverType) {
			api.WriteError(w, r, api.ErrConflict("STILL_REFERENCED", "仍有图片对象使用该策略，无法修改驱动类型。"))
			return
		}
		if req.DriverType == "local" {
			existingRoot := ""
			if p.ConfigEncrypted != nil {
				if raw, derr := storage.DecryptSecret(h.Cfg.SecretKey, *p.ConfigEncrypted); derr == nil {
					var cfg struct {
						Root string `json:"root"`
					}
					if json.Unmarshal(raw, &cfg) == nil {
						existingRoot = cfg.Root
					}
				}
			}
			if existingRoot != localRoot {
				api.WriteError(w, r, api.ErrConflict("STILL_REFERENCED", "仍有图片对象使用该策略，无法修改本地存储根目录。"))
				return
			}
		}
		if req.DriverType == "s3" && req.S3 != nil {
			existing := s3drv.Config{}
			if p.ConfigEncrypted != nil {
				if raw, derr := storage.DecryptSecret(h.Cfg.SecretKey, *p.ConfigEncrypted); derr == nil {
					_ = json.Unmarshal(raw, &existing)
				}
			}
			changed := existing.Endpoint != req.S3.Endpoint ||
				existing.Bucket != req.S3.Bucket ||
				strings.Trim(existing.BasePath, "/") != strings.Trim(req.S3.BasePath, "/") ||
				existing.UsePathStyle != req.S3.UsePathStyle ||
				existing.Region != req.S3.Region
			if changed {
				api.WriteError(w, r, api.ErrConflict("STILL_REFERENCED", "仍有图片对象使用该策略，无法修改 S3 寻址参数（endpoint/bucket/base_path/use_path_style/region）。"))
				return
			}
		}
	}
	if req.Name != p.Name {
		if exists, _ := h.DB.StoragePolicy.Query().Where(storagepolicy.NameEQ(req.Name), storagepolicy.IDNEQ(p.ID)).Exist(r.Context()); exists {
			api.WriteError(w, r, api.ErrConflict("", "策略名称已存在。"))
			return
		}
	}

	var sealed []byte
	switch req.DriverType {
	case "local":
		sealed, err = storage.EncryptSecret(h.Cfg.SecretKey, mustJSON(map[string]string{"root": localRoot}))
		if err != nil {
			api.WriteError(w, r, err)
			return
		}
	case "s3":
		var cfg s3drv.Config
		if p.ConfigEncrypted != nil {
			if raw, derr := storage.DecryptSecret(h.Cfg.SecretKey, *p.ConfigEncrypted); derr == nil {
				_ = json.Unmarshal(raw, &cfg)
			}
		}
		if req.S3 != nil {
			cfg.Endpoint = req.S3.Endpoint
			cfg.Region = req.S3.Region
			cfg.Bucket = req.S3.Bucket
			cfg.BasePath = req.S3.BasePath
			cfg.UsePathStyle = req.S3.UsePathStyle
			cfg.AccessKeyID = req.S3.AccessKeyID
			if req.S3.SecretKey != "" {
				cfg.SecretKey = req.S3.SecretKey
			}
		}
		if err := cfg.Validate(); err != nil {
			api.WriteError(w, r, api.ErrInvalid(err.Error()))
			return
		}
		sealed, err = storage.EncryptSecret(h.Cfg.SecretKey, mustJSON(cfg))
		if err != nil {
			api.WriteError(w, r, err)
			return
		}
	}

	err = db.RunTx(r.Context(), h.DB.Client, func(tx *ent.Tx) error {
		if req.IsDefault {
			if _, err := tx.StoragePolicy.Update().
				Where(storagepolicy.IDNEQ(p.ID)).
				SetIsDefault(false).
				Save(r.Context()); err != nil {
				return err
			}
		}
		u := tx.StoragePolicy.UpdateOneID(p.ID).
			SetName(req.Name).
			SetDriverType(storagepolicy.DriverType(req.DriverType)).
			SetIsDefault(req.IsDefault).
			SetConfigEncrypted(sealed)
		if req.CustomDomain != nil && strings.TrimSpace(*req.CustomDomain) != "" {
			u = u.SetCustomDomain(strings.TrimRight(strings.TrimSpace(*req.CustomDomain), "/"))
		} else {
			u = u.ClearCustomDomain()
		}
		if req.MaxFileBytes != nil && *req.MaxFileBytes > 0 {
			u = u.SetMaxFileBytes(*req.MaxFileBytes)
		}
		if len(req.AllowedMimes) > 0 {
			u = u.SetAllowedMimes(req.AllowedMimes)
		}
		_, err := u.Save(r.Context())
		return err
	})
	if err != nil {
		if ent.IsConstraintError(err) {
			err = api.ErrConflict("ALREADY_EXISTS", "策略名称已存在或默认策略冲突。")
		}
		api.WriteError(w, r, err)
		return
	}
	h.Registry.Invalidate()
	audit.Write(r.Context(), h.DB.Client, audit.Entry{
		ActorID: id.UserID, ActorAuthType: audit.AuthSession,
		Action: audit.ActionPolicyUpdated, TargetType: "policy", TargetID: p.ID,
	})
	after, err := h.DB.StoragePolicy.Get(r.Context(), p.ID)
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": policyDTO(after)})
}

func (h *Handlers) deletePolicy(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	p, err := h.DB.StoragePolicy.Get(r.Context(), chi.URLParam(r, "id"))
	if ent.IsNotFound(err) {
		api.WriteError(w, r, api.ErrNotFound("策略不存在。"))
		return
	}
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	total, err := h.DB.StoragePolicy.Query().Count(r.Context())
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	if total <= 1 {
		api.WriteError(w, r, api.ErrConflict("LAST_POLICY", "系统至少需要保留一个存储策略，不能删除最后一个策略。"))
		return
	}
	if refs, _ := h.DB.Blob.Query().Where(blob.StoragePolicyID(p.ID)).Count(r.Context()); refs > 0 {
		api.WriteError(w, r, api.ErrConflict("STILL_REFERENCED", "仍有图片对象使用该策略，无法删除。"))
		return
	}
	if users, _ := h.DB.User.Query().Where(user.DefaultPolicyID(p.ID)).Count(r.Context()); users > 0 {
		api.WriteError(w, r, api.ErrConflict("STILL_REFERENCED", "仍有用户将该策略设为默认，无法删除。"))
		return
	}
	if p.IsDefault {
		api.WriteError(w, r, api.ErrConflict("DEFAULT_REQUIRED", "不能删除当前默认策略，请先切换默认策略。"))
		return
	}
	if _, err := h.DB.StoragePolicy.Delete().Where(storagepolicy.ID(p.ID)).Exec(r.Context()); err != nil {
		api.WriteError(w, r, err)
		return
	}
	h.Registry.Invalidate()
	audit.Write(r.Context(), h.DB.Client, audit.Entry{
		ActorID: id.UserID, ActorAuthType: audit.AuthSession,
		Action: audit.ActionPolicyDeleted, TargetType: "policy", TargetID: p.ID,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) testPolicy(w http.ResponseWriter, r *http.Request) {
	p, err := h.DB.StoragePolicy.Get(r.Context(), chi.URLParam(r, "id"))
	if ent.IsNotFound(err) {
		api.WriteError(w, r, api.ErrNotFound("策略不存在。"))
		return
	}
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	start := time.Now()
	drv, err := h.Registry.DriverFor(r.Context(), p)
	var ok bool
	var errMsg *string
	if err == nil {
		tctx, cancel := contextWithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if err := drv.HealthCheck(tctx); err == nil {
			ok = true
		} else {
			e := err.Error()
			errMsg = &e
		}
	} else {
		e := err.Error()
		errMsg = &e
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
		"ok": ok, "latency_ms": time.Since(start).Milliseconds(), "error": errMsg,
	}})
}

// ---- users ---------------------------------------------------------------

func userDTO(u *ent.User) map[string]any {
	groupIDs := make([]string, 0, len(u.Edges.Groups))
	for _, g := range u.Edges.Groups {
		groupIDs = append(groupIDs, g.ID)
	}
	return map[string]any{
		"id":            u.ID,
		"username":      u.Username,
		"email":         u.Email,
		"role":          string(u.Role),
		"status":        string(u.Status),
		"quota_bytes":   u.QuotaBytes,
		"used_bytes":    u.UsedBytes,
		"group_ids":     groupIDs,
		"created_at":    u.CreatedAt.UTC().Format(time.RFC3339),
		"last_login_at": isoPtr(u.LastLoginAt),
	}
}

func encodeAdminCursor(t time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(t.UTC().Format(time.RFC3339Nano) + "|" + id))
}

func decodeAdminCursor(raw string) (time.Time, string, bool) {
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return time.Time{}, "", false
	}
	parts := strings.SplitN(string(b), "|", 2)
	if len(parts) != 2 {
		return time.Time{}, "", false
	}
	t, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return time.Time{}, "", false
	}
	return t, parts[1], true
}

func (h *Handlers) listUsers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := h.DB.User.Query()
	if term := strings.TrimSpace(q.Get("q")); term != "" {
		query = query.Where(user.Or(user.UsernameContainsFold(term), user.EmailContainsFold(term)))
	}
	const pageSize = 50
	if cur := q.Get("cursor"); cur != "" {
		if t, id, ok := decodeAdminCursor(cur); ok {
			query = query.Where(user.Or(
				user.CreatedAtGT(t),
				user.And(user.CreatedAtEQ(t), user.IDGT(id)),
			))
		}
	}
	rows, err := query.
		WithGroups().
		Order(ent.Asc(user.FieldCreatedAt), ent.Asc(user.FieldID)).
		Limit(pageSize + 1).
		All(r.Context())
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	hasMore := len(rows) > pageSize
	if hasMore {
		rows = rows[:pageSize]
	}
	out := make([]map[string]any, 0, len(rows))
	for _, u := range rows {
		out = append(out, userDTO(u))
	}
	var next any
	if hasMore {
		last := rows[len(rows)-1]
		next = encodeAdminCursor(last.CreatedAt, last.ID)
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{
		"data": out,
		"meta": map[string]any{"next_cursor": next, "has_more": hasMore},
	})
}

type userUpdate struct {
	Role       *string   `json:"role"`
	Status     *string   `json:"status"`
	QuotaBytes *int64    `json:"quota_bytes"`
	GroupIDs   *[]string `json:"group_ids"`
}

func (h *Handlers) updateUser(w http.ResponseWriter, r *http.Request) {
	actor := auth.FromContext(r.Context())
	target, err := h.DB.User.Get(r.Context(), chi.URLParam(r, "id"))
	if ent.IsNotFound(err) {
		api.WriteError(w, r, api.ErrNotFound("用户不存在。"))
		return
	}
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	var req userUpdate
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
		api.WriteError(w, r, api.ErrInvalid("请求体不是合法 JSON。"))
		return
	}

	upd := h.DB.User.UpdateOneID(target.ID)
	if req.Role != nil {
		if *req.Role != "admin" && *req.Role != "member" {
			api.WriteError(w, r, api.ErrInvalid("角色参数不正确。"))
			return
		}
		if target.Role == "admin" && *req.Role == "member" {
			// Guard: never demote the last admin.
			admins, _ := h.DB.User.Query().Where(user.RoleEQ("admin")).Count(r.Context())
			if admins <= 1 {
				api.WriteError(w, r, api.ErrConflict("", "不能移除最后一位管理员。"))
				return
			}
		}
		upd = upd.SetRole(user.Role(*req.Role))
	}
	if req.Status != nil {
		if *req.Status != "active" && *req.Status != "disabled" {
			api.WriteError(w, r, api.ErrInvalid("状态参数不正确。"))
			return
		}
		if target.ID == actor.UserID && *req.Status == "disabled" {
			api.WriteError(w, r, api.ErrConflict("", "不能停用自己的账号。"))
			return
		}
		upd = upd.SetStatus(user.Status(*req.Status))
	}
	if req.QuotaBytes != nil {
		if *req.QuotaBytes < -1 {
			api.WriteError(w, r, api.ErrInvalid("配额参数不正确。"))
			return
		}
		if *req.QuotaBytes != -1 && target.UsedBytes > *req.QuotaBytes {
			api.WriteError(w, r, api.ErrConflict("", "新配额低于该用户已用空间，无法应用。"))
			return
		}
		upd = upd.SetQuotaBytes(*req.QuotaBytes)
	}
	if req.GroupIDs != nil {
		seen := map[string]bool{}
		ids := make([]string, 0, len(*req.GroupIDs))
		for _, raw := range *req.GroupIDs {
			id := strings.TrimSpace(raw)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			ids = append(ids, id)
		}
		if len(ids) > 0 {
			count, err := h.DB.Group.Query().Where(entgroup.IDIn(ids...)).Count(r.Context())
			if err != nil {
				api.WriteError(w, r, err)
				return
			}
			if count != len(ids) {
				api.WriteError(w, r, api.ErrInvalid("包含不存在的分组。"))
				return
			}
		}
		upd = upd.ClearGroups()
		if len(ids) > 0 {
			upd = upd.AddGroupIDs(ids...)
		}
	}
	if _, err := upd.Save(r.Context()); err != nil {
		api.WriteError(w, r, err)
		return
	}
	audit.Write(r.Context(), h.DB.Client, audit.Entry{
		ActorID: actor.UserID, ActorAuthType: audit.AuthSession,
		Action: audit.ActionUserUpdated, TargetType: "user", TargetID: target.ID,
	})
	after, err := h.DB.User.Query().Where(user.ID(target.ID)).WithGroups().Only(r.Context())
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": userDTO(after)})
}

// ---- settings ---------------------------------------------------------------

func (h *Handlers) getSettings(w http.ResponseWriter, r *http.Request) {
	all, err := h.Settings.All(r.Context())
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	all["avif_available"] = h.avifAvailable()
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": all})
}

type settingsUpdate struct {
	SiteName           *string `json:"site_name"`
	RegistrationOpen   *bool   `json:"registration_enabled"`
	TrashRetentionDays *int    `json:"trash_retention_days"`
	WebPQuality        *int    `json:"webp_quality"`
	AVIFEnabled        *bool   `json:"avif_enabled"`
	KeepOriginal       *bool   `json:"keep_original"`
}

func (h *Handlers) updateSettings(w http.ResponseWriter, r *http.Request) {
	id := auth.FromContext(r.Context())
	var req settingsUpdate
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&req); err != nil {
		api.WriteError(w, r, api.ErrInvalid("请求体不是合法 JSON。"))
		return
	}
	apply := func(key string, value any) error {
		return h.Settings.Set(r.Context(), key, value, id.UserID)
	}
	if req.SiteName != nil {
		if *req.SiteName == "" || len(*req.SiteName) > 64 {
			api.WriteError(w, r, api.ErrInvalid("站点名称长度须为 1–64 个字符。"))
			return
		}
		if err := apply(settings.KeySiteName, *req.SiteName); err != nil {
			api.WriteError(w, r, err)
			return
		}
	}
	if req.RegistrationOpen != nil {
		if err := apply(settings.KeyRegistrationOpen, *req.RegistrationOpen); err != nil {
			api.WriteError(w, r, err)
			return
		}
	}
	if req.TrashRetentionDays != nil {
		if *req.TrashRetentionDays < 1 || *req.TrashRetentionDays > 365 {
			api.WriteError(w, r, api.ErrInvalid("回收站保留天数须为 1–365。"))
			return
		}
		if err := apply(settings.KeyTrashRetentionDays, *req.TrashRetentionDays); err != nil {
			api.WriteError(w, r, err)
			return
		}
	}
	if req.WebPQuality != nil {
		if *req.WebPQuality < 30 || *req.WebPQuality > 100 {
			api.WriteError(w, r, api.ErrInvalid("WebP 质量须为 30–100。"))
			return
		}
		if err := apply(settings.KeyWebPQuality, *req.WebPQuality); err != nil {
			api.WriteError(w, r, err)
			return
		}
	}
	if req.AVIFEnabled != nil {
		if *req.AVIFEnabled && !h.avifAvailable() {
			api.WriteError(w, r, api.NewError(http.StatusBadRequest, "AVIF_UNAVAILABLE", "当前运行环境的 libvips 不支持 AVIF 编解码，无法开启 AVIF 变体。"))
			return
		}
		if *req.AVIFEnabled {
			// Enabling AVIF requires the default policy to accept image/avif.
			if p, err := h.DB.StoragePolicy.Query().Where(storagepolicy.IsDefault(true)).Only(r.Context()); err == nil {
				has := false
				for _, m := range p.AllowedMimes {
					if m == "image/avif" {
						has = true
						break
					}
				}
				if !has {
					mimes := append(append([]string{}, p.AllowedMimes...), "image/avif")
					if _, err := p.Update().SetAllowedMimes(mimes).Save(r.Context()); err != nil {
						api.WriteError(w, r, err)
						return
					}
					slog.Info("avif enabled: added image/avif to default policy", "policy", p.Name)
				}
			}
		}
		if err := apply(settings.KeyAVIFEnabled, *req.AVIFEnabled); err != nil {
			api.WriteError(w, r, err)
			return
		}
		if !*req.AVIFEnabled {
			slog.Info("avif disabled: uploads still honor policy allowed_mimes")
		}
	}
	if req.KeepOriginal != nil {
		if err := apply(settings.KeyKeepOriginal, *req.KeepOriginal); err != nil {
			api.WriteError(w, r, err)
			return
		}
	}
	audit.Write(r.Context(), h.DB.Client, audit.Entry{
		ActorID: id.UserID, ActorAuthType: audit.AuthSession,
		Action: audit.ActionSettingsUpdated, TargetType: "settings",
	})
	all, _ := h.Settings.All(r.Context())
	all["avif_available"] = h.avifAvailable()
	api.WriteJSON(w, http.StatusOK, map[string]any{"data": all})
}

// ---- audit logs ---------------------------------------------------------------

func (h *Handlers) listAuditLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	preds := []predicate.AuditLog{}
	if action := q.Get("action"); action != "" {
		preds = append(preds, auditlog.ActionEQ(action))
	}
	if actor := q.Get("actor_id"); actor != "" {
		preds = append(preds, auditlog.ActorIDEQ(actor))
	}
	if from := q.Get("from"); from != "" {
		if t, err := time.Parse(time.RFC3339, from); err == nil {
			preds = append(preds, auditlog.CreatedAtGTE(t))
		}
	}
	if to := q.Get("to"); to != "" {
		if t, err := time.Parse(time.RFC3339, to); err == nil {
			preds = append(preds, auditlog.CreatedAtLTE(t))
		}
	}
	limit := 50
	if v := q.Get("limit"); v != "" {
		n := 0
		for _, c := range v {
			if c < '0' || c > '9' {
				break
			}
			n = n*10 + int(c-'0')
		}
		if n > 0 && n <= 200 {
			limit = n
		}
	}
	if cur := q.Get("cursor"); cur != "" {
		if t, id, ok := decodeAdminCursor(cur); ok {
			preds = append(preds, auditlog.Or(
				auditlog.CreatedAtLT(t),
				auditlog.And(auditlog.CreatedAtEQ(t), auditlog.IDLT(id)),
			))
		}
	}

	query := h.DB.AuditLog.Query()
	if len(preds) > 0 {
		query = query.Where(preds...)
	}
	rows, err := query.
		Order(ent.Desc(auditlog.FieldCreatedAt), ent.Desc(auditlog.FieldID)).
		Limit(limit + 1).
		All(r.Context())
	if err != nil {
		api.WriteError(w, r, err)
		return
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	actorIDs := make([]string, 0, len(rows))
	seen := map[string]bool{}
	for _, l := range rows {
		if l.ActorID != nil && !seen[*l.ActorID] {
			seen[*l.ActorID] = true
			actorIDs = append(actorIDs, *l.ActorID)
		}
	}
	usernames := map[string]string{}
	if len(actorIDs) > 0 {
		users, uerr := h.DB.User.Query().Where(user.IDIn(actorIDs...)).All(r.Context())
		if uerr == nil {
			for _, u := range users {
				usernames[u.ID] = u.Username
			}
		}
	}
	out := make([]map[string]any, 0, len(rows))
	for _, l := range rows {
		dto := map[string]any{
			"id":              l.ID,
			"action":          l.Action,
			"actor_auth_type": string(l.ActorAuthType),
			"created_at":      l.CreatedAt.UTC().Format(time.RFC3339),
			"target_type":     strPtr(l.TargetType),
			"target_id":       strPtr(l.TargetID),
			"ip_address":      strPtr(l.IPAddress),
			"detail":          l.DetailJSON,
		}
		if l.ActorID != nil {
			if name, ok := usernames[*l.ActorID]; ok {
				dto["actor_username"] = name
			} else {
				dto["actor_username"] = nil
			}
		} else {
			dto["actor_username"] = nil
		}
		dto["actor_id"] = strPtr(l.ActorID)
		out = append(out, dto)
	}
	var next any
	if hasMore && len(rows) > 0 {
		last := rows[len(rows)-1]
		next = encodeAdminCursor(last.CreatedAt, last.ID)
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{
		"data": out,
		"meta": map[string]any{"next_cursor": next, "has_more": hasMore},
	})
}

func strPtr(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func isoPtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Format(time.RFC3339)
}
