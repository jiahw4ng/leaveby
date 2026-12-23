package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/jobs"
	"github.com/jiahw4ng/leaveby/internal/store/storedb"
)

// RecurringTrips returns the user's recurring trips, oldest first. Times are
// in SGT.
func (s *Store) RecurringTrips(ctx context.Context, telegramID int64) ([]bot.RecurringTrip, error) {
	rows, err := s.q.ListRecurringTrips(ctx, telegramID)
	if err != nil {
		return nil, fmt.Errorf("store: load recurring trips: %w", err)
	}
	return lo.Map(rows, func(r storedb.ListRecurringTripsRow, _ int) bot.RecurringTrip { return recurringTrip(r) }), nil
}

func recurringTrip(r storedb.ListRecurringTripsRow) bot.RecurringTrip {
	return bot.RecurringTrip{
		ID:     r.ID,
		From:   place(r.FromLabel, r.FromLat, r.FromLng, r.FromAddress, r.FromPostalCode),
		To:     place(r.ToLabel, r.ToLat, r.ToLng, r.ToAddress, r.ToPostalCode),
		Weekly: core.Weekly{Days: core.Days(r.Days), Minute: int(r.ArriveMinute)},
		Next:   sgt(r.NextArriveBy),
	}
}

// SaveRecurringTrip saves r with the job that plans its first trip, in one
// transaction (see bot.Store).
func (s *Store) SaveRecurringTrip(ctx context.Context, telegramID int64, r bot.RecurringTrip) (int64, error) {
	if core.SamePlace(r.From, r.To) {
		return 0, bot.ErrSamePlace
	}
	var id int64
	err := s.inTx(ctx, func(tx pgx.Tx, q *storedb.Queries) error {
		u, err := lockedUser(ctx, q, telegramID)
		if err != nil {
			return err
		}
		n, err := q.CountRecurringTrips(ctx, u.ID)
		if err != nil {
			return err
		}
		if n >= bot.MaxRecurringTrips {
			return bot.ErrTooManyRecurring
		}
		from, err := placeRow(ctx, q, u, r.From)
		if err != nil {
			return err
		}
		to, err := placeRow(ctx, q, u, r.To)
		if err != nil {
			return err
		}
		id, err = q.InsertRecurringTrip(ctx, storedb.InsertRecurringTripParams{
			UserID: u.ID, OriginPlaceID: from, DestPlaceID: to,
			ArriveMinute: int16(r.Weekly.Minute), Days: int16(r.Weekly.Days), NextArriveBy: r.Next,
		})
		if err != nil {
			return err
		}
		return s.insertPlanJob(ctx, tx, id, r.Next, lead(u.LeadMinutes))
	})
	if err != nil {
		return 0, fmt.Errorf("store: save recurring trip: %w", err)
	}
	return id, nil
}

// DeleteRecurringTrip deletes the user's recurring trip and cancels its trip
// still to leave, if one is planned. Its job finds it gone and ends.
func (s *Store) DeleteRecurringTrip(ctx context.Context, telegramID, id int64) (bool, error) {
	var n int64
	err := s.inUserTx(ctx, telegramID, func(q *storedb.Queries, userID int64) error {
		rows, err := q.ListRecurringTrips(ctx, telegramID)
		if err != nil {
			return err
		}
		if !lo.ContainsBy(rows, func(r storedb.ListRecurringTripsRow) bool { return r.ID == id }) {
			return nil
		}
		if err := q.CancelRecurringTrips(ctx, &id); err != nil {
			return err
		}
		n, err = q.DeleteRecurringTrip(ctx, storedb.DeleteRecurringTripParams{ID: id, UserID: userID})
		return err
	})
	if err != nil {
		return false, fmt.Errorf("store: delete recurring trip %d: %w", id, err)
	}
	return n > 0, nil
}

// SeriesForPlanning returns a recurring trip for its PlanRecurring job.
func (s *Store) SeriesForPlanning(ctx context.Context, id int64) (jobs.Series, bool, error) {
	r, err := s.q.GetRecurringTrip(ctx, id)
	if isNoRows(err) {
		return jobs.Series{}, false, nil
	}
	if err != nil {
		return jobs.Series{}, false, fmt.Errorf("store: load recurring trip %d: %w", id, err)
	}
	u, _, err := getUser(ctx, s.q, r.TelegramUserID)
	if err != nil {
		return jobs.Series{}, false, fmt.Errorf("store: load user: %w", err)
	}
	return jobs.Series{RecurringTrip: recurringTrip(seriesRow(r)), User: u}, true, nil
}

// AdvanceSeries records that the arrival done was dealt with, and adds the
// job that plans the one after, next. Doing it again changes nothing.
func (s *Store) AdvanceSeries(ctx context.Context, id int64, done, next time.Time, lead time.Duration) error {
	err := s.inTx(ctx, func(tx pgx.Tx, q *storedb.Queries) error {
		n, err := q.AdvanceRecurringTrip(ctx, storedb.AdvanceRecurringTripParams{ID: id, Done: done, NextArriveBy: next})
		if err != nil || n == 0 {
			return err
		}
		return s.insertPlanJob(ctx, tx, id, next, lead)
	})
	if err != nil {
		return fmt.Errorf("store: advance recurring trip %d: %w", id, err)
	}
	return nil
}

func (s *Store) insertPlanJob(ctx context.Context, tx pgx.Tx, id int64, arriveBy time.Time, lead time.Duration) error {
	_, err := s.river.InsertTx(ctx, tx, jobs.NewPlanRecurring(id, arriveBy),
		&river.InsertOpts{ScheduledAt: arriveBy.Add(-core.PlanAhead(lead))})
	return err
}

// movePlanJobs runs the waiting PlanRecurring jobs of the user's recurring
// trips, whose time follows the lead time; each waits again if it is early.
func (s *Store) movePlanJobs(ctx context.Context, tx pgx.Tx, q *storedb.Queries, telegramID int64, lead time.Duration) error {
	rows, err := q.ListRecurringTrips(ctx, telegramID)
	if err != nil {
		return fmt.Errorf("move recurring trips: %w", err)
	}
	for _, r := range rows {
		if err := s.wake(ctx, tx, jobs.NewPlanRecurring(r.ID, r.NextArriveBy), r.NextArriveBy.Add(-core.PlanAhead(lead))); err != nil {
			return fmt.Errorf("recurring trip %d: %w", r.ID, err)
		}
	}
	return nil
}

// seriesTripPlaces returns the place rows of the recurring trip that t is a
// day of. The trip may have been planned from places moved since, or for a
// recurring trip deleted since: that is jobs.ErrTripReplanned.
func seriesTripPlaces(ctx context.Context, q *storedb.Queries, t bot.Trip) (from, to int64, err error) {
	r, err := q.GetRecurringTrip(ctx, t.SeriesID)
	if isNoRows(err) {
		return 0, 0, jobs.ErrTripReplanned
	}
	if err != nil {
		return 0, 0, err
	}
	now := recurringTrip(seriesRow(r))
	if now.From.LatLng != t.From.LatLng || now.To.LatLng != t.To.LatLng {
		return 0, 0, jobs.ErrTripReplanned
	}
	return r.OriginPlaceID, r.DestPlaceID, nil
}

func seriesRow(r storedb.GetRecurringTripRow) storedb.ListRecurringTripsRow {
	return storedb.ListRecurringTripsRow{
		ID: r.ID, ArriveMinute: r.ArriveMinute, Days: r.Days, NextArriveBy: r.NextArriveBy,
		OriginPlaceID: r.OriginPlaceID, DestPlaceID: r.DestPlaceID,
		FromLabel: r.FromLabel, FromLat: r.FromLat, FromLng: r.FromLng, FromAddress: r.FromAddress, FromPostalCode: r.FromPostalCode,
		ToLabel: r.ToLabel, ToLat: r.ToLat, ToLng: r.ToLng, ToAddress: r.ToAddress, ToPostalCode: r.ToPostalCode,
	}
}

func lead(minutes int32) time.Duration { return time.Duration(minutes) * time.Minute }
