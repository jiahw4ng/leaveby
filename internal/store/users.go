package store

import (
	"context"
	"fmt"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/store/storedb"
)

// User returns the user with the given Telegram ID; ok is false if there is
// none.
func (s *Store) User(ctx context.Context, telegramID int64) (bot.User, bool, error) {
	u, ok, err := getUser(ctx, s.q, telegramID)
	if err != nil {
		return bot.User{}, false, fmt.Errorf("store: load user: %w", err)
	}
	return u, ok, nil
}

func getUser(ctx context.Context, q *storedb.Queries, telegramID int64) (bot.User, bool, error) {
	r, err := q.GetUser(ctx, telegramID)
	if isNoRows(err) {
		return bot.User{}, false, nil
	}
	if err != nil {
		return bot.User{}, false, err
	}
	u := bot.User{
		TelegramID: r.TelegramUserID,
		ChatID:     r.TelegramChatID,
		Prefs: core.Prefs{
			BusOn:     r.BusOn,
			MRTOn:     r.MrtOn,
			LRTOn:     r.LrtOn,
			MaxWalkM:  int(r.MaxWalkM),
			BufferMin: int(r.BufferMinutes),
			FareType:  r.FareType,
		},
	}
	if r.HomePlaceID != nil && r.HomeLat != nil && r.HomeLng != nil {
		u.Home = &core.Place{
			Name:       unstr(r.HomeLabel),
			Address:    unstr(r.HomeAddress),
			PostalCode: unstr(r.HomePostalCode),
			LatLng:     core.LatLng{Lat: *r.HomeLat, Lng: *r.HomeLng},
		}
	}
	return u, true, nil
}

// SaveUser creates or updates the user. A home that differs from the stored
// one becomes a new places row; the old row is kept, since trips may refer to
// it. A nil home clears the user's home.
func (s *Store) SaveUser(ctx context.Context, u bot.User) error {
	err := s.inTx(ctx, func(q *storedb.Queries) error {
		old, _, err := getUser(ctx, q, u.TelegramID)
		if err != nil {
			return err
		}
		row, err := q.UpsertUser(ctx, storedb.UpsertUserParams{
			TelegramUserID: u.TelegramID,
			TelegramChatID: u.ChatID,
			BusOn:          u.Prefs.BusOn,
			MrtOn:          u.Prefs.MRTOn,
			LrtOn:          u.Prefs.LRTOn,
			FareType:       u.Prefs.FareType,
			BufferMinutes:  int32(u.Prefs.BufferMin),
			MaxWalkM:       int32(u.Prefs.MaxWalkM),
		})
		if err != nil {
			return err
		}
		if samePlace(old.Home, u.Home) {
			return nil
		}
		var homeID *int64
		if h := u.Home; h != nil {
			id, err := q.InsertPlace(ctx, storedb.InsertPlaceParams{
				UserID:     row.ID,
				Label:      str(h.Name),
				Lat:        h.LatLng.Lat,
				Lng:        h.LatLng.Lng,
				Address:    str(h.Address),
				PostalCode: str(h.PostalCode),
			})
			if err != nil {
				return err
			}
			homeID = &id
		}
		return q.SetUserHome(ctx, storedb.SetUserHomeParams{ID: row.ID, HomePlaceID: homeID})
	})
	if err != nil {
		return fmt.Errorf("store: save user: %w", err)
	}
	return nil
}

// samePlace reports whether a and b are both nil or hold the same place.
func samePlace(a, b *core.Place) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
