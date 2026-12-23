package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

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
		LeadMin: int(r.LeadMinutes),
	}
	if r.HomePlaceID != nil && r.HomeLat != nil && r.HomeLng != nil {
		h := place(r.HomeLabel, *r.HomeLat, *r.HomeLng, r.HomeAddress, r.HomePostalCode)
		u.Home = &h
	}
	return u, true, nil
}

// SaveUser creates or updates the user. A home that differs from the stored
// one moves the home's places row; trips from or to it keep the old place, so
// use MovePlace to change the home of a user with trips. A nil home clears the user's home. A changed lead time also moves the
// alerts of the user's scheduled trips (UC03 *j).
func (s *Store) SaveUser(ctx context.Context, u bot.User) error {
	err := s.inTx(ctx, func(tx pgx.Tx, q *storedb.Queries) error {
		old, existed, err := getUser(ctx, q, u.TelegramID)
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
			LeadMinutes:    int32(u.LeadMin),
			MaxWalkM:       int32(u.Prefs.MaxWalkM),
		})
		if err != nil {
			return err
		}
		if existed && old.LeadMin != u.LeadMin {
			if err := s.moveAlerts(ctx, tx, q, row.ID, u.LeadMin); err != nil {
				return err
			}
			if err := s.movePlanJobs(ctx, tx, q, u.TelegramID, u.Lead()); err != nil {
				return err
			}
		}
		if samePlace(old.Home, u.Home) {
			return nil
		}
		if u.Home != nil && row.HomePlaceID != nil {
			_, err := s.movePlace(ctx, tx, q, row.ID, *row.HomePlaceID, *u.Home, nil)
			return err
		}
		var homeID *int64
		if h := u.Home; h != nil {
			id, err := insertPlace(ctx, q, row.ID, *h)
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

func insertPlace(ctx context.Context, q *storedb.Queries, userID int64, p core.Place) (int64, error) {
	return q.InsertPlace(ctx, storedb.InsertPlaceParams{
		UserID:     userID,
		Label:      str(p.Name),
		Lat:        p.LatLng.Lat,
		Lng:        p.LatLng.Lng,
		Address:    str(p.Address),
		PostalCode: str(p.PostalCode),
	})
}

func place(label *string, lat, lng float64, address, postalCode *string) core.Place {
	return core.Place{
		Name:       unstr(label),
		Address:    unstr(address),
		PostalCode: unstr(postalCode),
		LatLng:     core.LatLng{Lat: lat, Lng: lng},
	}
}

// samePlace reports whether a and b are both nil or hold the same place.
func samePlace(a, b *core.Place) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
