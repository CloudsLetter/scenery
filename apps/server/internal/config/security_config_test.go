package config

import (
	"testing"
	"time"
)

func TestSecurityAndTimeoutEnv(t *testing.T) {
	t.Setenv("SCENERY_DATA_DIR", t.TempDir())
	t.Setenv("SCENERY_TRUST_PROXY", "1")
	t.Setenv("SCENERY_TRUST_PROXY_HOPS", "2")
	t.Setenv("SCENERY_READ_TIMEOUT", "45s")
	t.Setenv("SCENERY_WRITE_TIMEOUT", "90s")
	t.Setenv("SCENERY_IDLE_TIMEOUT", "3m")
	t.Setenv("SCENERY_SHARE_LOCKOUT", "5s")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.TrustProxy || cfg.TrustProxyHops != 2 {
		t.Fatalf("proxy cfg: %+v", cfg)
	}
	if cfg.ReadTimeout != 45*time.Second || cfg.WriteTimeout != 90*time.Second || cfg.IdleTimeout != 3*time.Minute {
		t.Fatalf("timeouts: %v %v %v", cfg.ReadTimeout, cfg.WriteTimeout, cfg.IdleTimeout)
	}
	if cfg.ShareLockout != 5*time.Second {
		t.Fatalf("share lockout = %v", cfg.ShareLockout)
	}
	// Invalid values fall back to safe defaults.
	t.Setenv("SCENERY_TRUST_PROXY_HOPS", "abc")
	t.Setenv("SCENERY_READ_TIMEOUT", "nonsense")
	cfg2, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg2.TrustProxyHops != 1 || cfg2.ReadTimeout != 2*time.Minute {
		t.Fatalf("fallback cfg: hops=%d read=%v", cfg2.TrustProxyHops, cfg2.ReadTimeout)
	}
}
