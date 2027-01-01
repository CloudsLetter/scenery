// Package config loads and validates environment configuration. Secrets are
// never logged or exposed through any API.
package config

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Config is the process configuration.
type Config struct {
	Addr      string // listen address
	DataDir   string // sqlite db, blobs and secret key live here
	Driver    string // "sqlite3" (default) | "postgres"
	DSN       string // sqlite file path or postgres URL
	SecretKey []byte // 32 bytes; AES-256-GCM policy secrets + HMAC signing
	PublicURL string // external base URL used when building image links
	// WebDir optionally overrides the embedded frontend root (an exported
	// `out/` directory). Empty serves the frontend embedded at build time.
	WebDir   string
	LogLevel string
	// TrustProxy enables X-Forwarded-For handling (set when behind a reverse
	// proxy you control).
	TrustProxy     bool
	TrustProxyHops int
	ReadTimeout    time.Duration
	WriteTimeout   time.Duration
	IdleTimeout    time.Duration
	ShareLockout   time.Duration
	OIDC           OIDCConfig
}

// OIDCConfig configures optional generic OpenID Connect SSO. When Issuer or
// ClientID are empty SSO is disabled; otherwise both are required.
type OIDCConfig struct {
	Enabled        bool
	Issuer         string
	ClientID       string
	ClientSecret   string
	Scopes         string
	DisplayName    string
	AllowedDomains []string
	AutoCreate     bool
	SyncGroups     bool
}

const secretKeyFile = "secret.key"

// Load reads the environment and derives a validated configuration.
func Load() (*Config, error) {
	cfg := &Config{
		Addr:           envOr("SCENERY_ADDR", ":8080"),
		DataDir:        envOr("SCENERY_DATA_DIR", "./data"),
		Driver:         envOr("SCENERY_DB_DRIVER", "sqlite3"),
		PublicURL:      envOr("SCENERY_PUBLIC_URL", "http://localhost:8080"),
		WebDir:         envOr("SCENERY_WEB_DIR", ""),
		LogLevel:       envOr("SCENERY_LOG_LEVEL", "info"),
		TrustProxy:     os.Getenv("SCENERY_TRUST_PROXY") == "1",
		TrustProxyHops: envIntOr("SCENERY_TRUST_PROXY_HOPS", 1),
		ReadTimeout:    envDurationOr("SCENERY_READ_TIMEOUT", 2*time.Minute),
		WriteTimeout:   envDurationOr("SCENERY_WRITE_TIMEOUT", 2*time.Minute),
		IdleTimeout:    envDurationOr("SCENERY_IDLE_TIMEOUT", 2*time.Minute),
		ShareLockout:   envDurationOr("SCENERY_SHARE_LOCKOUT", 15*time.Minute),
	}

	oidc, err := loadOIDCConfig()
	if err != nil {
		return nil, err
	}
	cfg.OIDC = oidc

	switch cfg.Driver {
	case "sqlite3":
		if cfg.DSN = os.Getenv("SCENERY_DATABASE_URL"); cfg.DSN == "" {
			cfg.DSN = filepath.Join(cfg.DataDir, "scenery.db")
		}
	case "postgres":
		if os.Getenv("SCENERY_DATABASE_URL") == "" {
			return nil, errors.New("SCENERY_DATABASE_URL is required for DB_DRIVER=postgres")
		}
		cfg.DSN = os.Getenv("SCENERY_DATABASE_URL")
	default:
		return nil, fmt.Errorf("unsupported SCENERY_DB_DRIVER %q (want sqlite3 or postgres)", cfg.Driver)
	}

	if cfg.TrustProxyHops <= 0 {
		cfg.TrustProxyHops = 1
	}
	if cfg.ReadTimeout <= 0 {
		cfg.ReadTimeout = 2 * time.Minute
	}
	if cfg.WriteTimeout <= 0 {
		cfg.WriteTimeout = 2 * time.Minute
	}
	if cfg.IdleTimeout <= 0 {
		cfg.IdleTimeout = 2 * time.Minute
	}
	if cfg.ShareLockout <= 0 {
		cfg.ShareLockout = 15 * time.Minute
	}

	if cfg.Addr == "" {
		return nil, errors.New("SCENERY_ADDR must not be empty")
	}

	cfg.PublicURL = strings.TrimRight(cfg.PublicURL, "/")
	u, err := url.Parse(cfg.PublicURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("invalid SCENERY_PUBLIC_URL %q", cfg.PublicURL)
	}

	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	key, err := loadOrCreateSecretKey(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	cfg.SecretKey = key

	return cfg, nil
}

// loadOrCreateSecretKey returns the instance secret: from SCENERY_SECRET_KEY
// (64 hex chars, base64 of 32 bytes, or a 32-char raw string) or a generated
// key persisted in the data dir.
func loadOrCreateSecretKey(dataDir string) ([]byte, error) {
	if fromEnv := os.Getenv("SCENERY_SECRET_KEY"); fromEnv != "" {
		key, err := parseSecretKey(fromEnv)
		if err != nil {
			return nil, err
		}
		return key, nil
	}

	path := filepath.Join(dataDir, secretKeyFile)
	if raw, err := os.ReadFile(path); err == nil {
		key, err := hex.DecodeString(strings.TrimSpace(string(raw)))
		if err == nil && len(key) == 32 {
			return key, nil
		}
		// Corrupt key file: refuse to start rather than silently rotate.
		return nil, fmt.Errorf("corrupt secret key file %s; move it away to regenerate (invalidates sessions and encrypted policy secrets)", path)
	}

	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, []byte(hex.EncodeToString(key)), 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

func parseSecretKey(raw string) ([]byte, error) {
	v := strings.TrimSpace(raw)
	if b, err := hex.DecodeString(v); err == nil && len(b) == 32 {
		return b, nil
	}
	if b, err := base64.StdEncoding.DecodeString(v); err == nil && len(b) == 32 {
		return b, nil
	}
	if b, err := base64.RawStdEncoding.DecodeString(v); err == nil && len(b) == 32 {
		return b, nil
	}
	if len(v) == 32 {
		return []byte(v), nil
	}
	return nil, errors.New("SCENERY_SECRET_KEY must decode to 32 bytes (64-char hex, base64, or 32-char raw string)")
}

func envIntOr(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n := 0
	for _, r := range v {
		if r < '0' || r > '9' {
			return fallback
		}
		n = n*10 + int(r-'0')
	}
	if n <= 0 {
		return fallback
	}
	return n
}

func envDurationOr(key string, fallback time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return fallback
	}
	return d
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func loadOIDCConfig() (OIDCConfig, error) {
	issuer := strings.TrimRight(strings.TrimSpace(os.Getenv("SCENERY_OIDC_ISSUER")), "/")
	clientID := strings.TrimSpace(os.Getenv("SCENERY_OIDC_CLIENT_ID"))
	if issuer == "" && clientID == "" {
		return OIDCConfig{}, nil
	}
	if issuer == "" || clientID == "" {
		return OIDCConfig{}, errors.New("SCENERY_OIDC_ISSUER and SCENERY_OIDC_CLIENT_ID must be set together")
	}
	u, err := url.Parse(issuer)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return OIDCConfig{}, fmt.Errorf("invalid SCENERY_OIDC_ISSUER %q", issuer)
	}
	scopes := strings.TrimSpace(os.Getenv("SCENERY_OIDC_SCOPES"))
	if scopes == "" {
		scopes = "openid email profile"
	}
	if !strings.Contains(" "+scopes+" ", " openid ") {
		scopes = "openid " + scopes
	}
	displayName := strings.TrimSpace(os.Getenv("SCENERY_OIDC_DISPLAY_NAME"))
	if displayName == "" {
		displayName = "SSO"
	}
	var domains []string
	if raw := strings.TrimSpace(os.Getenv("SCENERY_OIDC_ALLOWED_DOMAINS")); raw != "" {
		for _, d := range strings.Split(raw, ",") {
			d = strings.ToLower(strings.TrimSpace(d))
			if d != "" {
				domains = append(domains, strings.TrimPrefix(d, "@"))
			}
		}
	}
	return OIDCConfig{
		Enabled:        true,
		Issuer:         issuer,
		ClientID:       clientID,
		ClientSecret:   os.Getenv("SCENERY_OIDC_CLIENT_SECRET"),
		Scopes:         scopes,
		DisplayName:    displayName,
		AllowedDomains: domains,
		AutoCreate:     os.Getenv("SCENERY_OIDC_AUTO_CREATE") != "0",
		SyncGroups:     os.Getenv("SCENERY_OIDC_SYNC_GROUPS") == "1",
	}, nil
}
