package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SCENERY_DATA_DIR", dir)
	unset := []string{"SCENERY_SECRET_KEY", "SCENERY_DATABASE_URL", "SCENERY_DB_DRIVER", "SCENERY_PUBLIC_URL", "SCENERY_ADDR"}
	for _, k := range unset {
		os.Unsetenv(k)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Driver != "sqlite3" {
		t.Fatalf("driver = %q", cfg.Driver)
	}
	if cfg.DSN != filepath.Join(dir, "scenery.db") {
		t.Fatalf("dsn = %q", cfg.DSN)
	}
	if len(cfg.SecretKey) != 32 {
		t.Fatalf("secret key len = %d", len(cfg.SecretKey))
	}

	// Reload must reuse the persisted key.
	cfg2, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if string(cfg.SecretKey) != string(cfg2.SecretKey) {
		t.Fatal("secret key not persisted across restarts")
	}
}

func TestSecretKeyFromEnv(t *testing.T) {
	t.Setenv("SCENERY_SECRET_KEY", "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	t.Setenv("SCENERY_DATA_DIR", t.TempDir())
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SecretKey[0] != 0x00 || cfg.SecretKey[31] != 0xff {
		t.Fatal("unexpected key bytes")
	}

	t.Setenv("SCENERY_SECRET_KEY", "too-short")
	if _, err := Load(); err == nil {
		t.Fatal("expected error for short secret key")
	}
}

func TestInvalidDriverAndURL(t *testing.T) {
	t.Setenv("SCENERY_DATA_DIR", t.TempDir())
	t.Setenv("SCENERY_SECRET_KEY", "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")

	t.Setenv("SCENERY_DB_DRIVER", "mysql")
	if _, err := Load(); err == nil {
		t.Fatal("expected unsupported driver error")
	}

	t.Setenv("SCENERY_DB_DRIVER", "sqlite3")
	t.Setenv("SCENERY_PUBLIC_URL", "not-a-url")
	if _, err := Load(); err == nil {
		t.Fatal("expected invalid public url error")
	}

	t.Setenv("SCENERY_DB_DRIVER", "postgres")
	os.Unsetenv("SCENERY_DATABASE_URL")
	if _, err := Load(); err == nil {
		t.Fatal("expected missing postgres DSN error")
	}
}
