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

// MovePlace changes where a saved place is (see bot.Store).
func (s *Store) MovePlace(ctx context.Context, telegramID, placeID int64, p core.Place) (bool, error) {
	var n int64
	err := s.inUserTx(ctx, telegramID, func(q *storedb.Queries, userID int64) error {
		if err := q.DetachTrips(ctx, storedb.DetachTripsParams{PlaceID: placeID, UserID: userID}); err != nil {
			return err
		}
		var err error
		n, err = q.MovePlace(ctx, storedb.MovePlaceParams{
			ID: placeID, UserID: userID,
			Label: str(p.Name), Lat: p.LatLng.Lat, Lng: p.LatLng.Lng, Address: str(p.Address), PostalCode: str(p.PostalCode),
		})
		return err
	})
	if err != nil {
		return false, fmt.Errorf("store: move place %d: %w", placeID, err)
	}
	return n > 0, nil
}

// inUserTx runs f in a transaction with the user's row locked, so what f
// checks about their trips and places still holds when it writes.
func (s *Store) inUserTx(ctx context.Context, telegramID int64, f func(q *storedb.Queries, userID int64) error) error {
	return s.inTx(ctx, func(_ pgx.Tx, q *storedb.Queries) error {
		u, err := q.GetUser(ctx, telegramID)
		if err != nil {
			return fmt.Errorf("user %d: %w", telegramID, err)
		}
		if err := q.LockUser(ctx, u.ID); err != nil {
			return err
		}
		return f(q, u.ID)
	})
}

// DeletePlace deletes the user's saved place, or returns the trips that keep
// it (see bot.Store). ScheduleTrip locks the user too, so no trip can start
// using the place between the check and the deletion.
func (s *Store) DeletePlace(ctx context.Context, telegramID, placeID int64, now time.Time) ([]bot.Trip, error) {
	var inUse []bot.Trip
	err := s.inUserTx(ctx, telegramID, func(q *storedb.Queries, userID int64) error {
		rows, err := q.ListTripsUsingPlace(ctx, storedb.ListTripsUsingPlaceParams{TelegramUserID: telegramID, PlaceID: placeID, Now: now})
		if err != nil {
			return err
		}
		if len(rows) > 0 {
			inUse = lo.Map(rows, func(r storedb.ListTripsUsingPlaceRow, _ int) bot.Trip { return trip(storedb.GetTripRow(r)) })
			return nil
		}
		return q.UnsavePlace(ctx, storedb.UnsavePlaceParams{ID: placeID, UserID: userID})
	})
	if err != nil {
		return nil, fmt.Errorf("store: delete place %d: %w", placeID, err)
	}
	return inUse, nil
}
