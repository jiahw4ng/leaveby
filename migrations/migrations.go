// Package migrations holds LeaveBy's goose SQL migrations, embedded so the
// binary applies them on start-up (store.Open). sqlc reads the same files as
// its schema (sqlc.yaml).
package migrations

import "embed"

// FS holds the migration files.
//
//go:embed *.sql
var FS embed.FS
