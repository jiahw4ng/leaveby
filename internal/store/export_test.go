package store

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// MigrateDown rolls back every migration, for testing the Down sections.
func MigrateDown(ctx context.Context, pool *pgxpool.Pool) error { return MigrateDownTo(ctx, pool, 0) }

// MigrateDownTo rolls back every migration after version.
func MigrateDownTo(ctx context.Context, pool *pgxpool.Pool, version int64) error {
	p, closeDB, err := newMigrator(pool)
	if err != nil {
		return err
	}
	defer closeDB()
	_, err = p.DownTo(ctx, version)
	return err
}
