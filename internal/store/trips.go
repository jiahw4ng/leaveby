package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/store/storedb"
)

// ScheduledTrip returns the user's scheduled trip; ok is false if there is
// none. Times are in SGT.
func (s *Store) ScheduledTrip(ctx context.Context, telegramID int64) (bot.Trip, bool, error) {
	r, err := s.q.GetScheduledTrip(ctx, telegramID)
	if isNoRows(err) {
		return bot.Trip{}, false, nil
	}
	if err != nil {
		return bot.Trip{}, false, fmt.Errorf("store: load scheduled trip: %w", err)
	}
	return bot.Trip{
		ID:       r.ID,
		From:     place(r.FromLabel, r.FromLat, r.FromLng, r.FromAddress, r.FromPostalCode),
		To:       place(r.ToLabel, r.ToLat, r.ToLng, r.ToAddress, r.ToPostalCode),
		ArriveBy: sgt(r.ArriveBy),
		Plan: core.TripPlan{
			RouteKey:        r.RouteKey,
			LatestDeparture: sgt(r.LatestDeparture),
			SafeDeparture:   sgtPtr(r.SafeDeparture),
			FirstBoardAt:    sgt(r.FirstBoardAt),
			BoardDeadline:   sgtPtr(r.BoardDeadline),
			RailStations:    r.RailStations,
		},
		AlertAt: sgt(r.AlertAt),
	}, true, nil
}

// ScheduleTrip closes the user's scheduled trip, if any, and saves t in its
// place, in one transaction. A place equal to the user's home reuses the
// home's row; others get new rows.
func (s *Store) ScheduleTrip(ctx context.Context, telegramID int64, t bot.Trip) (int64, error) {
	var id int64
	err := s.inTx(ctx, func(q *storedb.Queries) error {
		u, err := q.GetUser(ctx, telegramID)
		if err != nil {
			return fmt.Errorf("user %d: %w", telegramID, err)
		}
		placeID := func(p core.Place) (int64, error) {
			if u.HomePlaceID != nil && u.HomeLat != nil && u.HomeLng != nil &&
				place(u.HomeLabel, *u.HomeLat, *u.HomeLng, u.HomeAddress, u.HomePostalCode) == p {
				return *u.HomePlaceID, nil
			}
			return insertPlace(ctx, q, u.ID, p)
		}
		from, err := placeID(t.From)
		if err != nil {
			return err
		}
		to, err := placeID(t.To)
		if err != nil {
			return err
		}
		if err := q.CloseScheduledTrip(ctx, u.ID); err != nil {
			return err
		}
		stations := t.Plan.RailStations
		if stations == nil {
			stations = []string{} // the column is NOT NULL
		}
		id, err = q.InsertTrip(ctx, storedb.InsertTripParams{
			UserID:          u.ID,
			OriginPlaceID:   from,
			DestPlaceID:     to,
			ArriveBy:        t.ArriveBy,
			RouteKey:        t.Plan.RouteKey,
			LatestDeparture: t.Plan.LatestDeparture,
			SafeDeparture:   timePtr(t.Plan.SafeDeparture),
			FirstBoardAt:    t.Plan.FirstBoardAt,
			BoardDeadline:   timePtr(t.Plan.BoardDeadline),
			RailStations:    stations,
			AlertAt:         t.AlertAt,
		})
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("store: schedule trip: %w", err)
	}
	return id, nil
}

// timePtr maps a zero time to NULL.
func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func sgt(t time.Time) time.Time { return t.In(clock.SGT) }

// sgtPtr maps NULL to the zero time.
func sgtPtr(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return sgt(*t)
}
