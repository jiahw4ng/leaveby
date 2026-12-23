package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/store/storedb"
)

// SavedPlaces returns the user's saved places, oldest first.
func (s *Store) SavedPlaces(ctx context.Context, telegramID int64) ([]core.SavedPlace, error) {
	rows, err := s.q.ListSavedPlaces(ctx, telegramID)
	if err != nil {
		return nil, fmt.Errorf("store: load saved places: %w", err)
	}
	return lo.Map(rows, func(r storedb.ListSavedPlacesRow, _ int) core.SavedPlace {
		p := place(r.Label, r.Lat, r.Lng, r.Address, r.PostalCode)
		p.SavedID = r.ID
		return core.SavedPlace{ID: r.ID, Label: r.SavedLabel, Place: p}
	}), nil
}

// SavePlace saves p under label (see bot.Store).
func (s *Store) SavePlace(ctx context.Context, telegramID int64, label string, p core.Place) (int64, error) {
	var id int64
	err := s.inUserTx(ctx, telegramID, func(q *storedb.Queries, userID int64) error {
		n, err := q.CountSavedPlaces(ctx, storedb.CountSavedPlacesParams{UserID: userID, Label: label})
		switch {
		case err != nil:
			return err
		case n.WithLabel > 0:
			return bot.ErrLabelTaken
		case n.Total >= bot.MaxSavedPlaces:
			return bot.ErrTooManyPlaces
		}
		id, err = q.InsertSavedPlace(ctx, storedb.InsertSavedPlaceParams{
			UserID:     userID,
			SavedLabel: label,
			Label:      str(p.Name),
			Lat:        p.LatLng.Lat,
			Lng:        p.LatLng.Lng,
			Address:    str(p.Address),
			PostalCode: str(p.PostalCode),
		})
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("store: save place: %w", err)
	}
	return id, nil
}

// RenamePlace changes a saved place's label (see bot.Store).
func (s *Store) RenamePlace(ctx context.Context, telegramID, placeID int64, label string) (bool, error) {
	var n int64
	err := s.inUserTx(ctx, telegramID, func(q *storedb.Queries, userID int64) error {
		c, err := q.CountSavedPlaces(ctx, storedb.CountSavedPlacesParams{UserID: userID, Label: label, ExceptID: placeID})
		if err != nil {
			return err
		}
		if c.WithLabel > 0 {
			return bot.ErrLabelTaken
		}
		n, err = q.RenamePlace(ctx, storedb.RenamePlaceParams{ID: placeID, UserID: userID, SavedLabel: label})
		return err
	})
	if err != nil {
		return false, fmt.Errorf("store: rename place %d: %w", placeID, err)
	}
	return n > 0, nil
}

// PlaceUse returns the trips from or to a place (see bot.Store).
func (s *Store) PlaceUse(ctx context.Context, telegramID, placeID int64, now time.Time) (bot.PlaceUse, error) {
	if placeID == 0 {
		u, err := s.q.GetUser(ctx, telegramID)
		if err != nil {
			return bot.PlaceUse{}, fmt.Errorf("store: load user %d: %w", telegramID, err)
		}
		if u.HomePlaceID == nil {
			return bot.PlaceUse{}, nil
		}
		placeID = *u.HomePlaceID
	}
	return placeUse(ctx, s.q, telegramID, placeID, now)
}

func placeUse(ctx context.Context, q *storedb.Queries, telegramID, placeID int64, now time.Time) (bot.PlaceUse, error) {
	rows, err := q.ListTripsUsingPlace(ctx, storedb.ListTripsUsingPlaceParams{TelegramUserID: telegramID, PlaceID: placeID, Now: now})
	if err != nil {
		return bot.PlaceUse{}, fmt.Errorf("store: load trips using place %d: %w", placeID, err)
	}
	series, err := q.ListRecurringTrips(ctx, telegramID)
	if err != nil {
		return bot.PlaceUse{}, fmt.Errorf("store: load recurring trips using place %d: %w", placeID, err)
	}
	return bot.PlaceUse{
		Trips: lo.Map(rows, func(r storedb.ListTripsUsingPlaceRow, _ int) bot.Trip { return trip(storedb.GetTripRow(r)) }),
		Series: lo.FilterMap(series, func(r storedb.ListRecurringTripsRow, _ int) (bot.RecurringTrip, bool) {
			return recurringTrip(r), r.OriginPlaceID == placeID || r.DestPlaceID == placeID
		}),
	}, nil
}

// MovePlace changes where home or a saved place is (see bot.Store).
func (s *Store) MovePlace(ctx context.Context, telegramID, placeID int64, p core.Place, replanned []bot.Trip) (bool, error) {
	var ok bool
	err := s.inTx(ctx, func(tx pgx.Tx, q *storedb.Queries) error {
		u, err := lockedUser(ctx, q, telegramID)
		if err != nil {
			return err
		}
		if placeID == 0 {
			if u.HomePlaceID == nil {
				return nil
			}
			placeID = *u.HomePlaceID
		}
		ok, err = s.movePlace(ctx, tx, q, u.ID, placeID, p, replanned)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("store: move place %d: %w", placeID, err)
	}
	return ok, nil
}

// movePlace moves the row placeID and saves the trips replanned for it. Any
// other trip that uses the row keeps the place as it was, in a row of its own.
func (s *Store) movePlace(ctx context.Context, tx pgx.Tx, q *storedb.Queries, userID, placeID int64, p core.Place, replanned []bot.Trip) (bool, error) {
	kept := []int64{} // not nil, which would be NULL
	for _, t := range replanned {
		n, err := q.ReplanTrip(ctx, storedb.ReplanTripParams{
			ID:              t.ID,
			UserID:          userID,
			PlaceID:         placeID,
			RouteKey:        t.Plan.RouteKey,
			LatestDeparture: t.Plan.LatestDeparture,
			SafeDeparture:   timePtr(t.Plan.SafeDeparture),
			FirstBoardAt:    t.Plan.FirstBoardAt,
			BoardDeadline:   timePtr(t.Plan.BoardDeadline),
			RailStations:    append([]string{}, t.Plan.RailStations...), // the column is NOT NULL
			AlertAt:         t.AlertAt,
		})
		if err != nil {
			return false, err
		}
		if n == 0 {
			continue // cancelled or over since it was planned
		}
		kept = append(kept, t.ID)
		moved := storedb.MoveAlertsRow{ID: t.ID, LatestDeparture: t.Plan.LatestDeparture, AlertAt: t.AlertAt}
		if err := s.wakeJob(ctx, tx, moved); err != nil {
			return false, err
		}
	}
	if err := q.DetachTrips(ctx, storedb.DetachTripsParams{PlaceID: placeID, UserID: userID, Kept: kept}); err != nil {
		return false, err
	}
	n, err := q.MovePlace(ctx, storedb.MovePlaceParams{
		ID: placeID, UserID: userID,
		Label: str(p.Name), Lat: p.LatLng.Lat, Lng: p.LatLng.Lng, Address: str(p.Address), PostalCode: str(p.PostalCode),
	})
	return n > 0, err
}

// inUserTx runs f in a transaction with the user's row locked, so what f
// checks about their trips and places still holds when it writes.
func (s *Store) inUserTx(ctx context.Context, telegramID int64, f func(q *storedb.Queries, userID int64) error) error {
	return s.inTx(ctx, func(_ pgx.Tx, q *storedb.Queries) error {
		u, err := lockedUser(ctx, q, telegramID)
		if err != nil {
			return err
		}
		return f(q, u.ID)
	})
}

// lockedUser locks the user's row, then reads it.
func lockedUser(ctx context.Context, q *storedb.Queries, telegramID int64) (storedb.GetUserRow, error) {
	u, err := q.GetUser(ctx, telegramID)
	if err == nil {
		err = q.LockUser(ctx, u.ID)
	}
	if err == nil {
		u, err = q.GetUser(ctx, telegramID) // it may have changed before the lock
	}
	if err != nil {
		return u, fmt.Errorf("user %d: %w", telegramID, err)
	}
	return u, nil
}

// DeletePlace deletes the user's saved place, or returns the trips that keep
// it (see bot.Store). ScheduleTrip locks the user too, so no trip can start
// using the place between the check and the deletion.
func (s *Store) DeletePlace(ctx context.Context, telegramID, placeID int64, now time.Time) (bot.PlaceUse, error) {
	var inUse bot.PlaceUse
	err := s.inUserTx(ctx, telegramID, func(q *storedb.Queries, userID int64) error {
		var err error
		if inUse, err = placeUse(ctx, q, telegramID, placeID, now); err != nil || inUse.Any() {
			return err
		}
		return q.UnsavePlace(ctx, storedb.UnsavePlaceParams{ID: placeID, UserID: userID})
	})
	if err != nil {
		return bot.PlaceUse{}, fmt.Errorf("store: delete place %d: %w", placeID, err)
	}
	return inUse, nil
}
