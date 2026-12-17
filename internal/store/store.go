// Package store keeps LeaveBy's users, places, trips, conversations and API
// tokens in Postgres (docs/LeaveBy design.md, Data model). It implements
// bot.Store, jobs.Store and onemap.TokenStore.
//
// The SQL lives in queries/; storedb is generated from it and from the goose
// migrations in /migrations by sqlc (make gen). Open applies the migrations,
// then river's, for its job tables in the same database.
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
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/jobs"
	"github.com/jiahw4ng/leaveby/internal/onemap"
	"github.com/jiahw4ng/leaveby/internal/store/storedb"
	"github.com/jiahw4ng/leaveby/migrations"
)

// this is a compile-time check that Store implements the interfaces it should
var (
	_ bot.Store         = (*Store)(nil)
	_ jobs.Store        = (*Store)(nil)
	_ onemap.TokenStore = (*Store)(nil)
)

// Store is the Postgres store. It is safe for concurrent use.
type Store struct {
	pool *pgxpool.Pool
	q    *storedb.Queries
	// river inserts jobs, in the transaction that needs them. It works none:
	// jobs.NewClient makes the client that does.
	river *river.Client[pgx.Tx]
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
	rc, err := river.NewClient(riverpgxv5.New(pool), &river.Config{Logger: log})
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: job client: %w", err)
	}
	return &Store{pool: pool, q: storedb.New(pool), river: rc}, nil
}

// Close closes the store's connections.
func (s *Store) Close() { s.pool.Close() }

// Pool is the store's connection pool, for the river client that works jobs.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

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
	m, err := rivermigrate.New(riverpgxv5.New(pool), &rivermigrate.Config{Logger: log})
	if err != nil {
		return fmt.Errorf("store: river migrations: %w", err)
	}
	res, err := m.Migrate(ctx, rivermigrate.DirectionUp, nil)
	if err != nil {
		return fmt.Errorf("store: river migrate: %w", err)
	}
	for _, v := range res.Versions {
		log.Info("river migration applied", "version", v.Version, "duration", v.Duration)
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
	return s.inRawTx(ctx, func(tx pgx.Tx, q *storedb.Queries) error { return f(q) })
}

// inRawTx is inTx, also giving f the transaction, for river's inserts.
func (s *Store) inRawTx(ctx context.Context, f func(tx pgx.Tx, q *storedb.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }() // a no-op after Commit
	if err := f(tx, s.q.WithTx(tx)); err != nil {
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
