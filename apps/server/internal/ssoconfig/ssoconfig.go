// Package ssoconfig persists the admin-managed OIDC SSO configuration in the
// system_settings table. The client secret is always stored as an AES-256-GCM
// ciphertext sealed with the instance SecretKey and is never returned in API
// representations or audit details.
package ssoconfig

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"scenery/server/ent"
	"scenery/server/ent/systemsetting"
	"scenery/server/internal/api"
	"scenery/server/internal/config"
	"scenery/server/internal/settings"
	"scenery/server/internal/storage"
)

// Key is the system_settings row identifier holding the SSO configuration.
const Key = "sso_config"

const (
	DefaultScopes      = "openid email profile"
	DefaultDisplayName = "SSO"

	SourceDB  = "db"
	SourceEnv = "env"

	maxConfigBytes = 4000 // stays below system_settings.value_json max length
)

type storedConfig struct {
	Enabled               bool     `json:"enabled"`
	Issuer                string   `json:"issuer"`
	ClientID              string   `json:"client_id"`
	ClientSecretEncrypted string   `json:"client_secret_encrypted,omitempty"`
	Scopes                string   `json:"scopes"`
	DisplayName           string   `json:"display_name"`
	AllowedDomains        []string `json:"allowed_domains"`
	AutoCreate            bool     `json:"auto_create"`
	SyncGroups            bool     `json:"sync_groups"`
}

// View is the masked admin-facing configuration. It never carries the secret.
type View struct {
	Enabled         bool     `json:"enabled"`
	Issuer          string   `json:"issuer"`
	ClientID        string   `json:"client_id"`
	HasClientSecret bool     `json:"has_client_secret"`
	Scopes          string   `json:"scopes"`
	DisplayName     string   `json:"display_name"`
	AllowedDomains  []string `json:"allowed_domains"`
	AutoCreate      bool     `json:"auto_create"`
	SyncGroups      bool     `json:"sync_groups"`
	Source          string   `json:"source"`
	CallbackURL     string   `json:"callback_url"`
}

// Effective is the resolved runtime configuration used by SSO handlers and
// bootstrap. Config already contains the decrypted client secret.
type Effective struct {
	Config          config.OIDCConfig
	Source          string
	HasClientSecret bool
}

// StringList decodes either a JSON string array or a comma-separated string.
type StringList []string

// UnmarshalJSON accepts ["example.com", ...] and "example.com, corp.example.com".
func (l *StringList) UnmarshalJSON(raw []byte) error {
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		l.set(single)
		return nil
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err != nil {
		return err
	}
	out := make(StringList, 0, len(list))
	for _, item := range list {
		out = append(out, splitDomains(item)...)
	}
	*l = out
	return nil
}

func (l *StringList) set(raw string) {
	*l = splitDomains(raw)
}

func splitDomains(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Patch is a partial update request. Nil pointers preserve the current value.
type Patch struct {
	Enabled           *bool       `json:"enabled"`
	Issuer            *string     `json:"issuer"`
	ClientID          *string     `json:"client_id"`
	ClientSecret      *string     `json:"client_secret"`
	ClearClientSecret *bool       `json:"clear_client_secret"`
	Scopes            *string     `json:"scopes"`
	DisplayName       *string     `json:"display_name"`
	AllowedDomains    *StringList `json:"allowed_domains"`
	AutoCreate        *bool       `json:"auto_create"`
	SyncGroups        *bool       `json:"sync_groups"`
}

// Store reads and writes the persisted SSO configuration.
type Store struct {
	client    *ent.Client
	secretKey []byte
	env       config.OIDCConfig
}

// New builds a Store with the environment configuration as fallback.
func New(client *ent.Client, secretKey []byte, env config.OIDCConfig) *Store {
	return &Store{client: client, secretKey: secretKey, env: env}
}

// Key returns the instance SecretKey used for OIDC state signing.
func (s *Store) Key() []byte { return s.secretKey }

func (s *Store) loadStored(ctx context.Context) (storedConfig, bool, error) {
	row, err := s.client.SystemSetting.Query().
		Where(systemsetting.ID(Key)).
		Only(ctx)
	if ent.IsNotFound(err) {
		return storedConfig{}, false, nil
	}
	if err != nil {
		return storedConfig{}, false, fmt.Errorf("read sso config: %w", err)
	}
	var stored storedConfig
	if err := json.Unmarshal([]byte(row.ValueJSON), &stored); err != nil {
		return storedConfig{}, false, fmt.Errorf("parse sso config: %w", err)
	}
	return stored, true, nil
}

func storedFromEnv(env config.OIDCConfig) storedConfig {
	issuer := strings.TrimRight(strings.TrimSpace(env.Issuer), "/")
	scopes := strings.TrimSpace(env.Scopes)
	if scopes == "" {
		scopes = DefaultScopes
	}
	display := strings.TrimSpace(env.DisplayName)
	if display == "" {
		display = DefaultDisplayName
	}
	autoCreate := env.AutoCreate
	if !env.Enabled && issuer == "" && strings.TrimSpace(env.ClientID) == "" {
		// Zero-value env config: the admin form defaults to auto-create on.
		autoCreate = true
	}
	return storedConfig{
		Enabled:        env.Enabled,
		Issuer:         issuer,
		ClientID:       strings.TrimSpace(env.ClientID),
		Scopes:         scopes,
		DisplayName:    display,
		AllowedDomains: normalizeStoredDomains(env.AllowedDomains),
		AutoCreate:     autoCreate,
		SyncGroups:     env.SyncGroups,
	}
}

func normalizeStoredDomains(values []string) []string {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, raw := range values {
		for _, part := range strings.Split(raw, ",") {
			d := strings.ToLower(strings.TrimSpace(part))
			d = strings.TrimPrefix(d, "@")
			if d == "" || seen[d] {
				continue
			}
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

func viewFromStored(stored storedConfig, hasSecret bool, source string) View {
	domains := stored.AllowedDomains
	if domains == nil {
		domains = []string{}
	}
	scopes := stored.Scopes
	if strings.TrimSpace(scopes) == "" {
		scopes = DefaultScopes
	}
	display := stored.DisplayName
	if strings.TrimSpace(display) == "" {
		display = DefaultDisplayName
	}
	return View{
		Enabled:         stored.Enabled,
		Issuer:          stored.Issuer,
		ClientID:        stored.ClientID,
		HasClientSecret: hasSecret,
		Scopes:          scopes,
		DisplayName:     display,
		AllowedDomains:  domains,
		AutoCreate:      stored.AutoCreate,
		SyncGroups:      stored.SyncGroups,
		Source:          source,
	}
}

// View returns the masked configuration from DB or environment fallback.
func (s *Store) View(ctx context.Context) (View, error) {
	stored, ok, err := s.loadStored(ctx)
	if err != nil {
		return View{}, err
	}
	if ok {
		return viewFromStored(stored, stored.ClientSecretEncrypted != "", SourceDB), nil
	}
	envStored := storedFromEnv(s.env)
	return viewFromStored(envStored, s.env.ClientSecret != "", SourceEnv), nil
}

// Effective resolves the runtime SSO configuration: a DB record (even a
// disabled one) always wins; otherwise the environment configuration applies.
func (s *Store) Effective(ctx context.Context) (Effective, error) {
	stored, ok, err := s.loadStored(ctx)
	if err != nil {
		return Effective{}, err
	}
	if ok {
		secret := ""
		if stored.ClientSecretEncrypted != "" {
			sealed, err := base64.StdEncoding.DecodeString(stored.ClientSecretEncrypted)
			if err != nil {
				return Effective{}, fmt.Errorf("decode sso client secret: %w", err)
			}
			plain, err := storage.DecryptSecret(s.secretKey, sealed)
			if err != nil {
				return Effective{}, fmt.Errorf("decrypt sso client secret: %w", err)
			}
			secret = string(plain)
		}
		cfg := config.OIDCConfig{
			Enabled:        stored.Enabled,
			Issuer:         stored.Issuer,
			ClientID:       stored.ClientID,
			ClientSecret:   secret,
			Scopes:         stored.Scopes,
			DisplayName:    stored.DisplayName,
			AllowedDomains: append([]string{}, stored.AllowedDomains...),
			AutoCreate:     stored.AutoCreate,
			SyncGroups:     stored.SyncGroups,
		}
		if cfg.Scopes == "" {
			cfg.Scopes = DefaultScopes
		}
		if cfg.DisplayName == "" {
			cfg.DisplayName = DefaultDisplayName
		}
		return Effective{Config: cfg, Source: SourceDB, HasClientSecret: stored.ClientSecretEncrypted != ""}, nil
	}
	base := storedFromEnv(s.env)
	cfg := config.OIDCConfig{
		Enabled:        base.Enabled,
		Issuer:         base.Issuer,
		ClientID:       base.ClientID,
		ClientSecret:   s.env.ClientSecret,
		Scopes:         base.Scopes,
		DisplayName:    base.DisplayName,
		AllowedDomains: append([]string{}, base.AllowedDomains...),
		AutoCreate:     base.AutoCreate,
		SyncGroups:     base.SyncGroups,
	}
	return Effective{Config: cfg, Source: SourceEnv, HasClientSecret: cfg.ClientSecret != ""}, nil
}

func normalizeIssuer(raw string) (string, error) {
	issuer := strings.TrimRight(strings.TrimSpace(raw), "/")
	if issuer == "" {
		return "", nil
	}
	u, err := url.Parse(issuer)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", api.ErrInvalid("Issuer 必须是合法的 http(s) URL。")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return "", api.ErrInvalid("Issuer 必须使用 http 或 https 协议。")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", api.ErrInvalid("Issuer 不能包含用户信息、查询参数或片段。")
	}
	if scheme == "http" {
		host := strings.ToLower(u.Hostname())
		if host != "localhost" && host != "127.0.0.1" && host != "::1" {
			return "", api.ErrInvalid("Issuer 必须使用 HTTPS（仅 localhost / 127.0.0.1 允许 HTTP 用于本地测试）。")
		}
	}
	return issuer, nil
}

func normalizeClientID(raw string) (string, error) {
	id := strings.TrimSpace(raw)
	if len(id) > 255 {
		return "", api.ErrInvalid("Client ID 最多 255 个字符。")
	}
	if strings.ContainsAny(id, " \t\r\n") {
		return "", api.ErrInvalid("Client ID 不能包含空白字符。")
	}
	return id, nil
}

func normalizeScopes(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", api.ErrInvalid("Scopes 不能为空。")
	}
	fields := strings.Fields(trimmed)
	if len(fields) > 50 {
		return "", api.ErrInvalid("Scopes 项数过多。")
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(fields)+1)
	hasOpenID := false
	for _, token := range fields {
		if len(token) > 64 {
			return "", api.ErrInvalid("单个 Scope 最多 64 个字符。")
		}
		for _, r := range token {
			ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
				(r >= '0' && r <= '9') || r == '.' || r == '_' ||
				r == '-' || r == ':' || r == '/'
			if !ok {
				return "", api.ErrInvalid("Scopes 包含非法字符。")
			}
		}
		if seen[token] {
			continue
		}
		seen[token] = true
		if token == "openid" {
			hasOpenID = true
		}
		out = append(out, token)
	}
	if len(out) == 0 {
		return "", api.ErrInvalid("Scopes 不能为空。")
	}
	if !hasOpenID {
		out = append([]string{"openid"}, out...)
	}
	return strings.Join(out, " "), nil
}

func normalizeDisplayName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		name = DefaultDisplayName
	}
	if utf8.RuneCountInString(name) > 64 {
		return "", api.ErrInvalid("显示名称最多 64 个字符。")
	}
	return name, nil
}

func validDomain(domain string) bool {
	if len(domain) == 0 || len(domain) > 253 || !strings.Contains(domain, ".") {
		return false
	}
	labels := strings.Split(domain, ".")
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return false
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-') {
				return false
			}
		}
	}
	return true
}

func normalizeDomains(values []string) ([]string, error) {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, raw := range values {
		for _, part := range strings.Split(raw, ",") {
			d := strings.ToLower(strings.TrimSpace(part))
			d = strings.TrimPrefix(d, "@")
			if d == "" {
				continue
			}
			if !validDomain(d) {
				return nil, api.ErrInvalid("允许的邮箱域名不合法：" + d)
			}
			if seen[d] {
				continue
			}
			seen[d] = true
			out = append(out, d)
		}
	}
	if len(out) > 50 {
		return nil, api.ErrInvalid("允许的邮箱域名最多 50 个。")
	}
	return out, nil
}

// Update validates and persists a partial configuration change. An empty or
// omitted client_secret preserves the saved secret; clear_client_secret
// explicitly removes it. On first save the current environment values are used
// as the base so admins can migrate env configuration without re-entering it.
func (s *Store) Update(ctx context.Context, patch Patch, updatedBy string) (View, error) {
	existing, hasRecord, err := s.loadStored(ctx)
	if err != nil {
		return View{}, err
	}
	var base storedConfig
	currentCipher := ""
	preserveEnvSecret := ""
	if hasRecord {
		base = existing
		currentCipher = existing.ClientSecretEncrypted
	} else {
		base = storedFromEnv(s.env)
		preserveEnvSecret = s.env.ClientSecret
	}

	if patch.Enabled != nil {
		base.Enabled = *patch.Enabled
	}
	if patch.Issuer != nil {
		base.Issuer = *patch.Issuer
	}
	if patch.ClientID != nil {
		base.ClientID = *patch.ClientID
	}
	if patch.Scopes != nil {
		base.Scopes = *patch.Scopes
	}
	if patch.DisplayName != nil {
		base.DisplayName = *patch.DisplayName
	}
	if patch.AllowedDomains != nil {
		base.AllowedDomains = append([]string{}, []string(*patch.AllowedDomains)...)
	}
	if patch.AutoCreate != nil {
		base.AutoCreate = *patch.AutoCreate
	}
	if patch.SyncGroups != nil {
		base.SyncGroups = *patch.SyncGroups
	}

	clearRequested := patch.ClearClientSecret != nil && *patch.ClearClientSecret
	newSecret := ""
	if patch.ClientSecret != nil {
		newSecret = strings.TrimSpace(*patch.ClientSecret)
	}
	if clearRequested && newSecret != "" {
		return View{}, api.ErrInvalid("不能同时设置与清除 Client Secret。")
	}
	if clearRequested {
		currentCipher = ""
		preserveEnvSecret = ""
	} else if newSecret != "" {
		sealed, err := storage.EncryptSecret(s.secretKey, []byte(newSecret))
		if err != nil {
			return View{}, fmt.Errorf("encrypt sso client secret: %w", err)
		}
		currentCipher = base64.StdEncoding.EncodeToString(sealed)
		preserveEnvSecret = ""
	}
	if currentCipher == "" && preserveEnvSecret != "" {
		sealed, err := storage.EncryptSecret(s.secretKey, []byte(preserveEnvSecret))
		if err != nil {
			return View{}, fmt.Errorf("encrypt sso client secret: %w", err)
		}
		currentCipher = base64.StdEncoding.EncodeToString(sealed)
	}

	issuer, err := normalizeIssuer(base.Issuer)
	if err != nil {
		return View{}, err
	}
	clientID, err := normalizeClientID(base.ClientID)
	if err != nil {
		return View{}, err
	}
	scopes, err := normalizeScopes(base.Scopes)
	if err != nil {
		return View{}, err
	}
	displayName, err := normalizeDisplayName(base.DisplayName)
	if err != nil {
		return View{}, err
	}
	domains, err := normalizeDomains(base.AllowedDomains)
	if err != nil {
		return View{}, err
	}

	if base.Enabled {
		if issuer == "" {
			return View{}, api.ErrInvalid("启用 SSO 时必须填写 Issuer。")
		}
		if clientID == "" {
			return View{}, api.ErrInvalid("启用 SSO 时必须填写 Client ID。")
		}
		if currentCipher == "" {
			return View{}, api.ErrInvalid("启用 SSO 时必须填写 Client Secret。")
		}
	}

	next := storedConfig{
		Enabled:               base.Enabled,
		Issuer:                issuer,
		ClientID:              clientID,
		ClientSecretEncrypted: currentCipher,
		Scopes:                scopes,
		DisplayName:           displayName,
		AllowedDomains:        domains,
		AutoCreate:            base.AutoCreate,
		SyncGroups:            base.SyncGroups,
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return View{}, err
	}
	if len(raw) > maxConfigBytes {
		return View{}, api.ErrInvalid("SSO 配置内容过长，请缩减允许的邮箱域名列表。")
	}
	if err := settings.New(s.client).Set(ctx, Key, next, updatedBy); err != nil {
		return View{}, err
	}
	return viewFromStored(next, next.ClientSecretEncrypted != "", SourceDB), nil
}
