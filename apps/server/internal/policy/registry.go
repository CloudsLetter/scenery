package policy

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"scenery/server/ent"
	"scenery/server/internal/storage"
	"scenery/server/internal/storage/local"
	s3drv "scenery/server/internal/storage/s3"
)

// Registry builds and caches storage.StorageDriver instances per policy. Config
// changes bump the epoch; the cache is rebuilt lazily afterwards.
type Registry struct {
	dataDir string
	secret  []byte
	mu      sync.Mutex
	epoch   uint64
	cached  map[string]cachedDriver
}

type cachedDriver struct {
	epoch  uint64
	driver storage.StorageDriver
}

// NewRegistry wires the registry with the instance data dir + secret key.
func NewRegistry(dataDir string, secret []byte) *Registry {
	return &Registry{dataDir: dataDir, secret: secret, cached: map[string]cachedDriver{}}
}

// LocalRoot is the data directory used by local policies; object keys
// already start with the "blobs/" prefix so the tree lands in dataDir/blobs.
func (r *Registry) LocalRoot() string { return r.dataDir }

// DriverFor resolves the policy's driver (building it if needed).
func (r *Registry) DriverFor(ctx context.Context, policy *ent.StoragePolicy) (storage.StorageDriver, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.cached[policy.ID]; ok && c.epoch == r.epoch {
		return c.driver, nil
	}

	var drv storage.StorageDriver
	switch policy.DriverType {
	case "local":
		root := r.LocalRoot()
		if policy.ConfigEncrypted != nil && len(*policy.ConfigEncrypted) > 0 {
			if raw, err := storage.DecryptSecret(r.secret, *policy.ConfigEncrypted); err == nil {
				var cfg struct {
					Root string `json:"root"`
				}
				if json.Unmarshal(raw, &cfg) == nil && cfg.Root != "" {
					resolved, err := safeSubdir(r.dataDir, cfg.Root)
					if err != nil {
						return nil, err
					}
					root = resolved
				}
			}
		}
		d, err := local.New(root)
		if err != nil {
			return nil, err
		}
		drv = d
	case "s3":
		if policy.ConfigEncrypted == nil || len(*policy.ConfigEncrypted) == 0 {
			return nil, fmt.Errorf("s3 policy %s has no stored configuration", policy.Name)
		}
		raw, err := storage.DecryptSecret(r.secret, *policy.ConfigEncrypted)
		if err != nil {
			return nil, fmt.Errorf("decrypt policy config: %w", err)
		}
		var cfg s3drv.Config
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return nil, fmt.Errorf("parse policy config: %w", err)
		}
		d, err := s3drv.New(ctx, cfg)
		if err != nil {
			return nil, err
		}
		drv = d
	default:
		return nil, fmt.Errorf("unknown driver type %q", policy.DriverType)
	}
	r.cached[policy.ID] = cachedDriver{epoch: r.epoch, driver: drv}
	return drv, nil
}

// Invalidate drops all cached drivers (called after policy updates).
func (r *Registry) Invalidate() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.epoch++
	r.cached = map[string]cachedDriver{}
}

// safeSubdir resolves a policy-local root under the instance data directory,
// rejecting absolute or escaping paths.
func safeSubdir(dataDir, root string) (string, error) {
	clean := filepath.Clean(root)
	if filepath.IsAbs(clean) || clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid local policy root %q", root)
	}
	base := filepath.Clean(dataDir)
	full := filepath.Join(base, clean)
	rel, err := filepath.Rel(base, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("local policy root escapes data dir: %q", root)
	}
	return full, nil
}
