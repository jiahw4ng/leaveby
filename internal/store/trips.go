package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/jobs"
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
// place with its RecheckTrip job, in one transaction. A place equal to the
// user's home reuses the home's row; others get new rows. The closed trip's
// job finds it no longer scheduled and ends.
func (s *Store) ScheduleTrip(ctx context.Context, telegramID int64, t bot.Trip) (int64, error) {
	var id int64
	err := s.inRawTx(ctx, func(tx pgx.Tx, q *storedb.Queries) error {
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
		if err != nil {
			return err
		}
		_, err = s.river.InsertTx(ctx, tx, jobs.RecheckTripArgs{TripID: id},
			&river.InsertOpts{ScheduledAt: jobs.FirstRun(t.Plan, t.AlertAt)})
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("store: schedule trip: %w", err)
	}
	return id, nil
}

// TripForRecheck returns the trip with the given ID, whatever its status,
// for its RecheckTrip job. Times are in SGT.
func (s *Store) TripForRecheck(ctx context.Context, tripID int64) (jobs.Trip, bool, error) {
	r, err := s.q.GetTripForRecheck(ctx, tripID)
	if isNoRows(err) {
		return jobs.Trip{}, false, nil
	}
	if err != nil {
		return jobs.Trip{}, false, fmt.Errorf("store: load trip %d: %w", tripID, err)
	}
	return jobs.Trip{
		Trip: bot.Trip{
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
		},
		Status:      r.Status,
		TelegramID:  r.TelegramUserID,
		ChatID:      r.TelegramChatID,
		LeadMin:     int(r.LeadMinutes),
		AlertSentAt: sgtPtr(r.AlertSentAt),
	}, true, nil
}

// MarkAlertSent records the trip's alert as sent at at, as message
// messageID, which later rechecks may edit.
func (s *Store) MarkAlertSent(ctx context.Context, tripID int64, messageID int, at time.Time) error {
	msg := int64(messageID)
	if err := s.q.MarkAlertSent(ctx, storedb.MarkAlertSentParams{ID: tripID, AlertSentAt: &at, AlertMessageID: &msg}); err != nil {
		return fmt.Errorf("store: mark alert sent: %w", err)
	}
	return nil
}

// ExpireTrip ends the trip, if it is still scheduled.
func (s *Store) ExpireTrip(ctx context.Context, tripID int64) error {
	if err := s.q.ExpireTrip(ctx, tripID); err != nil {
		return fmt.Errorf("store: expire trip: %w", err)
	}
	return nil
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
