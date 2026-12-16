package store

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// MigrateDown rolls back every migration, for testing the Down sections.
func MigrateDown(ctx context.Context, pool *pgxpool.Pool) error {
	p, closeDB, err := newMigrator(pool)
	if err != nil {
		return err
	}
	defer closeDB()
	_, err = p.DownTo(ctx, 0)
	return err
}
