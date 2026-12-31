package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

// migrationsFS holds the versioned SQL migrations, applied in filename order.
// Generated from the Ent schema with tools/ddldump (see AGENTS.md).
//
//go:embed migrations/*.sql migrations/postgres/*.sql
var migrationsFS embed.FS

const migrationsTable = `CREATE TABLE IF NOT EXISTS schema_migrations (
	version TEXT PRIMARY KEY,
	applied_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
)`

// Migrate applies pending versioned migrations. Runtime auto-migration of the
// ent schema is intentionally not used; every schema change must land as a
// new numbered .sql file here.
// Migrate applies pending migrations for the given dialect ("sqlite3" when
// omitted, or "postgres"). Each dialect has its own embedded SQL directory.
func Migrate(ctx context.Context, db *sql.DB, driver ...string) error {
	dialect := "sqlite3"
	if len(driver) > 0 && driver[0] != "" {
		dialect = driver[0]
	}
	if _, err := db.ExecContext(ctx, migrationsTable); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	pattern := "migrations/*.sql"
	if dialect == "postgres" {
		pattern = "migrations/postgres/*.sql"
	}
	files, err := fs.Glob(migrationsFS, pattern)
	if err != nil {
		return err
	}
	sort.Strings(files)

	for _, f := range files {
		version := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(f, "migrations/"), "postgres/"), ".sql")
		applied, err := isApplied(ctx, db, dialect, version)
		if err != nil {
			return err
		}
		if applied {
			continue
		}
		body, err := migrationsFS.ReadFile(f)
		if err != nil {
			return err
		}
		if err := applyFile(ctx, db, dialect, version, string(body)); err != nil {
			return fmt.Errorf("apply migration %s: %w", version, err)
		}
	}
	return nil
}

func isApplied(ctx context.Context, db *sql.DB, dialect, version string) (bool, error) {
	var one int
	err := db.QueryRowContext(ctx,
		rewritePlaceholders(dialect, `SELECT 1 FROM schema_migrations WHERE version = ?`), version).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func applyFile(ctx context.Context, db *sql.DB, dialect, version, body string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// DDL statements are one per statement terminated by ";" — split and
	// execute individually to be portable across drivers.
	for _, stmt := range splitStatements(body) {
		if _, err := tx.ExecContext(ctx, rewritePlaceholders(dialect, stmt)); err != nil {
			return fmt.Errorf("stmt %q: %w", firstWords(stmt), err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		rewritePlaceholders(dialect, `INSERT INTO schema_migrations (version) VALUES (?)`), version); err != nil {
		return err
	}
	return tx.Commit()
}

func splitStatements(body string) []string {
	var out []string
	for _, stmt := range strings.Split(body, ";") {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" {
			continue
		}
		// Strip leading comment lines that belong to the file, not SQL.
		stmt = strings.TrimPrefix(stmt, "\n")
		out = append(out, stmt)
	}
	return out
}

func firstWords(s string) string {
	words := strings.Fields(s)
	if len(words) > 4 {
		words = words[:4]
	}
	return strings.Join(words, " ")
}

// rewritePlaceholders converts "?" placeholders to PostgreSQL "$n" style.
// Migration statements themselves contain no "?" literals.
func rewritePlaceholders(dialect, stmt string) string {
	if dialect != "postgres" {
		return stmt
	}
	n := 0
	var b strings.Builder
	for _, r := range stmt {
		if r == '?' {
			n++
			fmt.Fprintf(&b, "$%d", n)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
