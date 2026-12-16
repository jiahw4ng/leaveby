package store

import (
	"context"
	"fmt"

	"github.com/jiahw4ng/leaveby/internal/onemap"
	"github.com/jiahw4ng/leaveby/internal/store/storedb"
)

// LoadToken returns the stored API token; ok is false if there is none.
func (s *Store) LoadToken(ctx context.Context, name string) (onemap.Token, bool, error) {
	r, err := s.q.GetAPIToken(ctx, name)
	if isNoRows(err) {
		return onemap.Token{}, false, nil
	}
	if err != nil {
		return onemap.Token{}, false, fmt.Errorf("store: load token: %w", err)
	}
	return onemap.Token{Name: r.Name, Token: r.Token, ExpiresAt: r.ExpiresAt}, true, nil
}

// SaveToken stores t, replacing any token of the same name.
func (s *Store) SaveToken(ctx context.Context, t onemap.Token) error {
	err := s.q.UpsertAPIToken(ctx, storedb.UpsertAPITokenParams{Name: t.Name, Token: t.Token, ExpiresAt: t.ExpiresAt})
	if err != nil {
		return fmt.Errorf("store: save token: %w", err)
	}
	return nil
}
