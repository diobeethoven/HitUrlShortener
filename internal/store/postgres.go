package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const schema = `
CREATE TABLE IF NOT EXISTS links (
	seq        BIGSERIAL,
	code       TEXT PRIMARY KEY,
	url        TEXT NOT NULL,
	clicks     BIGINT NOT NULL DEFAULT 0,
	created_at TIMESTAMPTZ NOT NULL,
	expires_at TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS links_seq_idx ON links (seq DESC);`

// schemaLock serialises schema creation when several replicas start at once.
const schemaLock = 0x6b6c79726f // "klyro"

// Postgres stores links in PostgreSQL, so several instances can share them.
type Postgres struct{ pool *pgxpool.Pool }

// OpenPostgres connects and creates the schema. For a highly available cluster
// list every node and require the primary:
//
//	postgres://u:p@db1,db2,db3/klyro?target_session_attrs=read-write
func OpenPostgres(ctx context.Context, url string) (*Postgres, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}
	// Recycle connections so a switchover is noticed even on idle pools.
	cfg.MaxConnLifetime = 5 * time.Minute
	cfg.HealthCheckPeriod = 10 * time.Second
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect database: %w", err)
	}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", int64(schemaLock)); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, schema)
		return err
	})
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("create schema: %w", err)
	}
	return &Postgres{pool: pool}, nil
}

func (p *Postgres) Close() error { p.pool.Close(); return nil }

func (p *Postgres) Ping(ctx context.Context) error { return p.pool.Ping(ctx) }

func (p *Postgres) Create(ctx context.Context, l Link) error {
	_, err := p.pool.Exec(ctx,
		`INSERT INTO links (code, url, clicks, created_at, expires_at) VALUES ($1,$2,$3,$4,$5)`,
		l.Code, l.URL, l.Clicks, l.CreatedAt, l.ExpiresAt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" { // unique_violation
		return ErrConflict
	}
	return err
}

func (p *Postgres) Get(ctx context.Context, code string) (Link, error) {
	l, err := scanLink(p.pool.QueryRow(ctx,
		`SELECT code, url, clicks, created_at, expires_at FROM links WHERE code = $1`, code))
	if errors.Is(err, pgx.ErrNoRows) {
		return Link{}, ErrNotFound
	}
	return l, err
}

func (p *Postgres) IncrementClicks(ctx context.Context, code string) error {
	return affectOne(p.pool.Exec(ctx, `UPDATE links SET clicks = clicks + 1 WHERE code = $1`, code))
}

func (p *Postgres) Delete(ctx context.Context, code string) error {
	return affectOne(p.pool.Exec(ctx, `DELETE FROM links WHERE code = $1`, code))
}

func (p *Postgres) List(ctx context.Context, limit int) ([]Link, error) {
	rows, err := p.pool.Query(ctx,
		`SELECT code, url, clicks, created_at, expires_at FROM links ORDER BY seq DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Link, error) { return scanLink(r) })
}

func scanLink(row pgx.Row) (Link, error) {
	var l Link
	err := row.Scan(&l.Code, &l.URL, &l.Clicks, &l.CreatedAt, &l.ExpiresAt)
	l.CreatedAt = l.CreatedAt.UTC()
	if l.ExpiresAt != nil {
		t := l.ExpiresAt.UTC()
		l.ExpiresAt = &t
	}
	return l, err
}

func affectOne(tag pgconn.CommandTag, err error) error {
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
