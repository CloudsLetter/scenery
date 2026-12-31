// Package db opens the Ent client with dialect-tuned connection settings.
//
// SQLite (default): WAL journal, NORMAL synchronous, 5s busy timeout and
// foreign keys enforced on every pooled connection via DSN pragmas; writes
// stay short (metadata + counters) so the single-writer WAL lock is never
// held during file IO or image encoding.
package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"scenery/server/ent"
	// Registers ent runtime defaults (field default functions, hooks).
	_ "scenery/server/ent/runtime"

	// Pure-Go SQLite driver (no cgo needed for the data layer).
	_ "modernc.org/sqlite"
	// PostgreSQL driver (pgx stdlib) is always linked so the default binary
	// supports SCENERY_DB_DRIVER=postgres without a special build tag.
	_ "github.com/jackc/pgx/v5/stdlib"
)

// Options configures the database connection.
type Options struct {
	// Driver: "sqlite3" (default, mapped to modernc.org/sqlite) or "postgres".
	Driver string
	// DSN: for SQLite the database file path; for postgres a libpq URL.
	DSN string
	// MaxOpenConns caps the pool (SQLite: moderate reads, single WAL writer).
	MaxOpenConns int
}

const sqlitePragmaDSN = "file:%s?_fk=1&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"

// DB bundles the ent client with the underlying *sql.DB (used by the
// versioned migration runner and low-level statements).
type DB struct {
	*ent.Client
	SQL *sql.DB
}

// Close closes both handles.
func (d *DB) Close() error {
	if err := d.Client.Close(); err != nil {
		return err
	}
	return d.SQL.Close()
}

// Open creates the ent client for the configured dialect.
func Open(_ context.Context, opts Options) (*DB, error) {
	driver := opts.Driver
	if driver == "" {
		driver = dialect.SQLite
	}
	maxOpen := opts.MaxOpenConns
	if maxOpen <= 0 {
		maxOpen = 8
	}

	var (
		db  *sql.DB
		drv dialect.Driver
		err error
	)
	switch driver {
	case dialect.SQLite:
		path := opts.DSN
		if path == "" {
			return nil, fmt.Errorf("sqlite DSN (file path) is required")
		}
		if !strings.Contains(path, "://") && !strings.HasPrefix(path, "file:") {
			path = buildSQLiteDSN(path)
		}
		db, err = sql.Open("sqlite", path)
		if err != nil {
			return nil, fmt.Errorf("open sqlite: %w", err)
		}
		drv = entsql.OpenDB(dialect.SQLite, db)
	case dialect.Postgres:
		db, err = sql.Open("pgx", opts.DSN)
		if err != nil {
			return nil, fmt.Errorf("open postgres: %w", err)
		}
		drv = entsql.OpenDB(dialect.Postgres, db)
	default:
		return nil, fmt.Errorf("unsupported driver %q", driver)
	}

	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(maxOpen)
	db.SetConnMaxLifetime(30 * time.Minute)
	db.SetConnMaxIdleTime(5 * time.Minute)

	return &DB{Client: ent.NewClient(ent.Driver(drv)), SQL: db}, nil
}

func buildSQLiteDSN(path string) string {
	// Escape only characters that would terminate the URI path; slashes must
	// stay literal so absolute/relative filesystem paths resolve correctly.
	escaped := strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(path)
	return fmt.Sprintf(sqlitePragmaDSN, escaped)
}
