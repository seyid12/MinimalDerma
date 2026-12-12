package database

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Config configures the PostgreSQL pgx/v5 connection pool.
type Config struct {
	URL             string
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
	MaxConnIdleTime time.Duration
}

// DB wraps pgxpool.Pool with multi-tenant RLS transaction primitives.
type DB struct {
	Pool *pgxpool.Pool
}

// New establishes a pgx/v5 connection pool and verifies connectivity.
func New(ctx context.Context, cfg Config) (*DB, error) {
	poolCfg, err := pgxpool.ParseConfig(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	if cfg.MaxConns > 0 {
		poolCfg.MaxConns = cfg.MaxConns
	}
	if cfg.MinConns >= 0 {
		poolCfg.MinConns = cfg.MinConns
	}
	if cfg.MaxConnLifetime > 0 {
		poolCfg.MaxConnLifetime = cfg.MaxConnLifetime
	}
	if cfg.MaxConnIdleTime > 0 {
		poolCfg.MaxConnIdleTime = cfg.MaxConnIdleTime
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("create pgx pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}

	return &DB{Pool: pool}, nil
}

// Close shuts down the connection pool cleanly.
func (db *DB) Close() {
	if db != nil && db.Pool != nil {
		db.Pool.Close()
	}
}

// HealthCheck pings PostgreSQL within the caller's context.
func (db *DB) HealthCheck(ctx context.Context) error {
	return db.Pool.Ping(ctx)
}

// WithTenantTx starts a PostgreSQL transaction and sets transaction-local
// `app.current_tenant_id` (parameterized equivalent of `SET LOCAL app.current_tenant_id = '...'`)
// so PostgreSQL Row-Level Security guarantees strict multi-tenant isolation.
func (db *DB) WithTenantTx(ctx context.Context, tenantID uuid.UUID, fn func(tx pgx.Tx) error) error {
	if tenantID == uuid.Nil {
		return errors.New("tenant_id is required for tenant transaction")
	}

	tx, err := db.Pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel: pgx.ReadCommitted,
	})
	if err != nil {
		return fmt.Errorf("begin tenant tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	// set_config(..., true) is transaction-local (identical to SET LOCAL) and injection-safe.
	if _, err := tx.Exec(ctx, `SELECT set_config('app.current_tenant_id', $1, true)`, tenantID.String()); err != nil {
		return fmt.Errorf("set local tenant_id: %w", err)
	}

	if err := fn(tx); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tenant tx: %w", err)
	}
	return nil
}

// WithSystemTx starts a PostgreSQL transaction with transaction-local
// `app.bypass_rls = 'on'` ONLY for controlled cross-tenant system flows
// (authentication lookup, webhook phone_number_id routing, global scheduler/queue claim).
func (db *DB) WithSystemTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	tx, err := db.Pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel: pgx.ReadCommitted,
	})
	if err != nil {
		return fmt.Errorf("begin system tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if _, err := tx.Exec(ctx, `SELECT set_config('app.bypass_rls', 'on', true)`); err != nil {
		return fmt.Errorf("set local bypass_rls: %w", err)
	}

	if err := fn(tx); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit system tx: %w", err)
	}
	return nil
}

// IsPgErrorCode checks if err wraps a PostgreSQL error matching the given SQLSTATE code
// (e.g., "23505" unique_violation, "23P01" exclusion_violation, "23503" foreign_key_violation).
func IsPgErrorCode(err error, code string) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == code
	}
	return false
}

// RunMigrations applies all *.up.sql files from the provided filesystem in order,
// recording applied filenames in schema_migrations.
func RunMigrations(ctx context.Context, db *DB, fsys fs.FS) error {
	_, err := db.Pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version     TEXT PRIMARY KEY,
			applied_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`)
	if err != nil {
		return fmt.Errorf("ensure schema_migrations table: %w", err)
	}

	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return fmt.Errorf("read migrations fs: %w", err)
	}

	var upFiles []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".up.sql") {
			upFiles = append(upFiles, entry.Name())
		}
	}
	sort.Strings(upFiles)

	for _, name := range upFiles {
		var alreadyApplied bool
		err := db.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)`, name).Scan(&alreadyApplied)
		if err != nil {
			return fmt.Errorf("check migration %s: %w", name, err)
		}
		if alreadyApplied {
			continue
		}

		sqlBytes, err := fs.ReadFile(fsys, filepath.Clean(name))
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}

		tx, err := db.Pool.Begin(ctx)
		if err != nil {
			return fmt.Errorf("begin migration %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, string(sqlBytes)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("execute migration %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, name); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("record migration %s: %w", name, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit migration %s: %w", name, err)
		}
	}

	// Ensure least-privilege runtime grants for non-superuser 'salon_app' role
	// while keeping schema_migrations inaccessible and ledger/audit tables append-only.
	if _, err := db.Pool.Exec(ctx, `
		DO $$
		BEGIN
			IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'salon_app') THEN
				GRANT USAGE ON SCHEMA public TO salon_app;
				GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO salon_app;
				GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO salon_app;
				GRANT EXECUTE ON ALL FUNCTIONS IN SCHEMA public TO salon_app;

				IF to_regclass('public.schema_migrations') IS NOT NULL THEN
					REVOKE ALL ON TABLE schema_migrations FROM salon_app;
				END IF;
				IF to_regclass('public.tenants') IS NOT NULL THEN
					REVOKE INSERT, UPDATE, DELETE ON TABLE tenants FROM salon_app;
					GRANT SELECT ON TABLE tenants TO salon_app;
				END IF;
				IF to_regclass('public.payment_transactions') IS NOT NULL THEN
					REVOKE UPDATE ON TABLE payment_transactions FROM salon_app;
					GRANT DELETE ON TABLE payment_transactions TO salon_app;
				END IF;
				IF to_regclass('public.payment_splits') IS NOT NULL THEN
					REVOKE UPDATE ON TABLE payment_splits FROM salon_app;
					GRANT DELETE ON TABLE payment_splits TO salon_app;
				END IF;
				IF to_regclass('public.package_events') IS NOT NULL THEN
					GRANT UPDATE, DELETE ON TABLE package_events TO salon_app;
				END IF;
				IF to_regclass('public.customer_consents') IS NOT NULL THEN
					REVOKE UPDATE ON TABLE customer_consents FROM salon_app;
					GRANT DELETE ON TABLE customer_consents TO salon_app;
				END IF;
				IF to_regclass('public.webhook_processed_events') IS NOT NULL THEN
					REVOKE UPDATE, DELETE ON TABLE webhook_processed_events FROM salon_app;
				END IF;
			END IF;
		END
		$$;
	`); err != nil {
		return fmt.Errorf("grant salon_app privileges after migrations: %w", err)
	}

	return nil
}
