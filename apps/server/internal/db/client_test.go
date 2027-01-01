package db

import (
	"context"
	"path/filepath"
	"testing"

	"entgo.io/ent/dialect"
)

// openTest opens a fresh SQLite database with migrations applied.
func openTest(t *testing.T) *DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	d, err := Open(context.Background(), Options{Driver: dialect.SQLite, DSN: path})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := Migrate(context.Background(), d.SQL); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return d
}

func TestMigrateIdempotent(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()

	// Second run must be a no-op, not an error.
	if err := Migrate(ctx, d.SQL); err != nil {
		t.Fatalf("second migrate: %v", err)
	}

	// 11 domain tables + schema_migrations.
	var tables int
	if err := d.SQL.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type = 'table'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 12 {
		t.Fatalf("expected 12 tables, got %d", tables)
	}

	// Migration recorded exactly once.
	var versions int
	if err := d.SQL.QueryRowContext(ctx,
		`SELECT count(*) FROM schema_migrations`).Scan(&versions); err != nil {
		t.Fatal(err)
	}
	if versions != 2 {
		t.Fatalf("expected 2 recorded migrations, got %d", versions)
	}
}

func TestSQLiteWALMode(t *testing.T) {
	d := openTest(t)
	var mode string
	if err := d.SQL.QueryRowContext(context.Background(),
		`PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" {
		t.Fatalf("journal_mode = %q, want wal", mode)
	}
}

func TestForeignKeysEnforced(t *testing.T) {
	d := openTest(t)
	ctx := context.Background()

	// Inserting a session for a nonexistent user must fail.
	_, err := d.SQL.ExecContext(ctx,
		`INSERT INTO sessions (id, token_hash, csrf_secret, expires_at, user_id)
		 VALUES ('sid', 'h', 'c', '2027-01-01 00:00:00', 'no-such-user')`)
	if err == nil {
		t.Fatal("expected FK violation for sessions.user_id")
	}
}
