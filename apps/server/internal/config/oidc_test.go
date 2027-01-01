package config

import "testing"

func TestLoadOIDCConfigDefaultsAndValidation(t *testing.T) {
	t.Setenv("SCENERY_OIDC_ISSUER", "")
	t.Setenv("SCENERY_OIDC_CLIENT_ID", "")
	cfg, err := loadOIDCConfig()
	if err != nil || cfg.Enabled {
		t.Fatalf("empty config should be disabled: %+v err=%v", cfg, err)
	}

	t.Setenv("SCENERY_OIDC_ISSUER", "https://idp.example.com/")
	t.Setenv("SCENERY_OIDC_CLIENT_ID", "scenery")
	cfg, err = loadOIDCConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Enabled || cfg.Issuer != "https://idp.example.com" || cfg.Scopes != "openid email profile" || cfg.DisplayName != "SSO" || !cfg.AutoCreate || cfg.SyncGroups {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}

	t.Setenv("SCENERY_OIDC_CLIENT_ID", "")
	if _, err := loadOIDCConfig(); err == nil {
		t.Fatal("expected partial OIDC config to fail")
	}
}
