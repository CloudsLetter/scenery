// Package db opens the Ent client with dialect-tuned connection settings.
//
// SQLite (default): WAL journal, NORMAL synchronous, 5s busy timeout, foreign
// keys enforced and BEGIN IMMEDIATE write transactions. The Ent client is
// wired to a split driver: reads use a pooled read-only handle while writes
// and transactions share a single MaxOpenConns=1 write connection. This keeps
// the "concurrent readers + single writer" promise from docs/ARCHITECTURE.md
// and eliminates SQLITE_BUSY_SNAPSHOT upgrade races under mixed load.
package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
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
	// MaxOpenConns caps the read pool (SQLite: moderate reads, single WAL writer).
	MaxOpenConns int
}

const sqlitePragmaDSN = "file:%s?_txlock=immediate&_fk=1&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"

// DB bundles the ent client with the underlying *sql.DB (used by the
// versioned migration runner and low-level statements).
type DB struct {
	*ent.Client
	SQL *sql.DB
}

// Close closes the ent client (and both pooled handles).
func (d *DB) Close() error {
	return d.Client.Close()
}

// splitDriver routes reads to the read pool and writes/transactions to the
// single write connection for SQLite.
type splitDriver struct {
	write *entsql.Driver
	read  *entsql.Driver
	once  sync.Once
	err   error
}

func (d *splitDriver) Dialect() string { return dialect.SQLite }
func (d *splitDriver) Exec(ctx context.Context, query string, args, v any) error {
	return d.write.Exec(ctx, query, args, v)
}
func (d *splitDriver) Query(ctx context.Context, query string, args, v any) error {
	return d.read.Query(ctx, query, args, v)
}
func (d *splitDriver) Tx(ctx context.Context) (dialect.Tx, error) { return d.write.Tx(ctx) }
func (d *splitDriver) BeginTx(ctx context.Context, opts *sql.TxOptions) (dialect.Tx, error) {
	return d.write.BeginTx(ctx, opts)
}
func (d *splitDriver) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return d.write.ExecContext(ctx, query, args...)
}
func (d *splitDriver) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return d.read.QueryContext(ctx, query, args...)
}
func (d *splitDriver) Close() error {
	d.once.Do(func() {
		werr := d.write.Close()
		rerr := d.read.Close()
		if werr != nil {
			d.err = werr
		} else {
			d.err = rerr
		}
	})
	return d.err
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
		drv dialect.Driver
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
		writeDB, err := sql.Open("sqlite", path)
		if err != nil {
			return nil, fmt.Errorf("open sqlite write pool: %w", err)
		}
		writeDB.SetMaxOpenConns(1)
		writeDB.SetMaxIdleConns(1)
		writeDB.SetConnMaxLifetime(30 * time.Minute)
		writeDB.SetConnMaxIdleTime(5 * time.Minute)

		readDB, err := sql.Open("sqlite", path)
		if err != nil {
			_ = writeDB.Close()
			return nil, fmt.Errorf("open sqlite read pool: %w", err)
		}
		readDB.SetMaxOpenConns(maxOpen)
		readDB.SetMaxIdleConns(maxOpen)
		readDB.SetConnMaxLifetime(30 * time.Minute)
		readDB.SetConnMaxIdleTime(5 * time.Minute)

		drv = &splitDriver{
			write: entsql.OpenDB(dialect.SQLite, writeDB),
			read:  entsql.OpenDB(dialect.SQLite, readDB),
		}
		return &DB{Client: ent.NewClient(ent.Driver(drv)), SQL: writeDB}, nil
	case dialect.Postgres:
		db, err := sql.Open("pgx", opts.DSN)
		if err != nil {
			return nil, fmt.Errorf("open postgres: %w", err)
		}
		db.SetMaxOpenConns(maxOpen)
		db.SetMaxIdleConns(maxOpen)
		db.SetConnMaxLifetime(30 * time.Minute)
		db.SetConnMaxIdleTime(5 * time.Minute)
		drv = entsql.OpenDB(dialect.Postgres, db)
		return &DB{Client: ent.NewClient(ent.Driver(drv)), SQL: db}, nil
	default:
		return nil, fmt.Errorf("unsupported driver %q", driver)
	}
}

func buildSQLiteDSN(path string) string {
	// Escape only characters that would terminate the URI path; slashes must
	// stay literal so absolute/relative filesystem paths resolve correctly.
	escaped := strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(path)
	return fmt.Sprintf(sqlitePragmaDSN, escaped)
}
