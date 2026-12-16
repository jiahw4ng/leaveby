// Package store keeps LeaveBy's users, places, conversations and API tokens
// in Postgres (docs/LeaveBy design.md, Data model). It implements bot.Store
// and onemap.TokenStore.
//
// The SQL lives in queries/; storedb is generated from it and from the goose
// migrations in /migrations by sqlc (make gen). Open applies the migrations.
package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/onemap"
	"github.com/jiahw4ng/leaveby/internal/store/storedb"
	"github.com/jiahw4ng/leaveby/migrations"
)

var (
	_ bot.Store         = (*Store)(nil)
	_ onemap.TokenStore = (*Store)(nil)
)

// Store is the Postgres store. It is safe for concurrent use.
type Store struct {
	pool *pgxpool.Pool
	q    *storedb.Queries
}

// Open connects to the database at url and applies any pending migrations,
// logging each one applied.
func Open(ctx context.Context, url string, log *slog.Logger) (*Store, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("store: connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: connect: %w", err)
	}
	if err := migrate(ctx, pool, log); err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{pool: pool, q: storedb.New(pool)}, nil
}

// Close closes the store's connections.
func (s *Store) Close() { s.pool.Close() }

func migrate(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) error {
	p, closeDB, err := newMigrator(pool)
	if err != nil {
		return err
	}
	defer closeDB()
	results, err := p.Up(ctx)
	if err != nil {
		return fmt.Errorf("store: migrate: %w", err)
	}
	for _, r := range results {
		log.Info("migration applied", "source", r.Source.Path, "duration", r.Duration)
	}
	return nil
}

// newMigrator returns a goose provider over the pool. Closing the *sql.DB
// it wraps the pool in leaves the pool open.
func newMigrator(pool *pgxpool.Pool) (p *goose.Provider, closeDB func(), err error) {
	db := stdlib.OpenDBFromPool(pool)
	p, err = goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		_ = db.Close()
		return nil, nil, fmt.Errorf("store: migrations: %w", err)
	}
	return p, func() { _ = db.Close() }, nil
}

// inTx runs f in a transaction, committed if f returns nil.
func (s *Store) inTx(ctx context.Context, f func(q *storedb.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }() // a no-op after Commit
	if err := f(s.q.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func isNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// str and unstr map empty strings to NULL and back.
func str(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func unstr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
