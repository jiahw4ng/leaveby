package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/jobs"
	"github.com/jiahw4ng/leaveby/internal/store/storedb"
)

// UpcomingTrips returns the user's trips that are scheduled or under way at
// now, soonest first (see bot.Store). Times are in SGT.
func (s *Store) UpcomingTrips(ctx context.Context, telegramID int64, now time.Time) ([]bot.Trip, error) {
	rows, err := s.q.ListUpcomingTrips(ctx, storedb.ListUpcomingTripsParams{TelegramUserID: telegramID, Now: now})
	if err != nil {
		return nil, fmt.Errorf("store: load upcoming trips: %w", err)
	}
	return lo.Map(rows, func(r storedb.ListUpcomingTripsRow, _ int) bot.Trip { return trip(storedb.GetTripRow(r)) }), nil
}

// Trip returns the user's trip tripID (see bot.Store). Times are in SGT.
func (s *Store) Trip(ctx context.Context, telegramID, tripID int64) (bot.Trip, bool, error) {
	r, err := s.q.GetTrip(ctx, storedb.GetTripParams{TelegramUserID: telegramID, TripID: tripID})
	if isNoRows(err) {
		return bot.Trip{}, false, nil
	}
	if err != nil {
		return bot.Trip{}, false, fmt.Errorf("store: load trip %d: %w", tripID, err)
	}
	return trip(r), true, nil
}

func trip(r storedb.GetTripRow) bot.Trip {
	return bot.Trip{
		ID:       r.ID,
		SeriesID: r.RecurringTripID,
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
	}
}

// ScheduleTrip saves t with its RecheckTrip job, in one transaction, or
// returns bot.ErrTooManyTrips or bot.ErrSamePlace. A saved place keeps its
// row, and one equal to the user's home reuses the home's; others get new rows.
func (s *Store) ScheduleTrip(ctx context.Context, telegramID int64, t bot.Trip) (int64, error) {
	if core.SamePlace(t.From, t.To) {
		return 0, bot.ErrSamePlace
	}
	var id int64
	err := s.inTx(ctx, func(tx pgx.Tx, q *storedb.Queries) error {
		u, err := lockedUser(ctx, q, telegramID)
		if err != nil {
			return err
		}
		if t.SeriesID != 0 {
			id, err = q.GetTripOfArrival(ctx, storedb.GetTripOfArrivalParams{RecurringTripID: &t.SeriesID, ArriveBy: t.ArriveBy})
			if !isNoRows(err) {
				return err // planned already, or a failure
			}
		}
		n, err := q.CountTripsToCome(ctx, u.ID)
		if err != nil {
			return err
		}
		if n >= bot.MaxScheduledTrips {
			return bot.ErrTooManyTrips
		}
		from, to, err := tripPlaces(ctx, q, u, t)
		if err != nil {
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
			RecurringTripID: lo.EmptyableToPtr(t.SeriesID),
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

// tripPlaces returns the rows of t's places: its recurring trip's, if it has
// one.
func tripPlaces(ctx context.Context, q *storedb.Queries, u storedb.GetUserRow, t bot.Trip) (from, to int64, err error) {
	if t.SeriesID != 0 {
		return seriesTripPlaces(ctx, q, t)
	}
	if from, err = placeRow(ctx, q, u, t.From); err != nil {
		return 0, 0, err
	}
	to, err = placeRow(ctx, q, u, t.To)
	return from, to, err
}

// placeRow is the row for p: a saved place's own, the home's if p is equal to
// it, or else a new one.
func placeRow(ctx context.Context, q *storedb.Queries, u storedb.GetUserRow, p core.Place) (int64, error) {
	if p.SavedID != 0 {
		// Deleted since it was chosen, its row is still the place.
		ok, err := q.UserHasPlace(ctx, storedb.UserHasPlaceParams{ID: p.SavedID, UserID: u.ID})
		if err != nil {
			return 0, err
		}
		if ok {
			return p.SavedID, nil
		}
	}
	if u.HomePlaceID != nil && u.HomeLat != nil && u.HomeLng != nil &&
		place(u.HomeLabel, *u.HomeLat, *u.HomeLng, u.HomeAddress, u.HomePostalCode) == p {
		return *u.HomePlaceID, nil
	}
	return insertPlace(ctx, q, u.ID, p)
}

// CancelTrip cancels the user's trip tripID; ok is false if it is not
// scheduled or not theirs. Its job finds it cancelled on its next run and
// ends.
func (s *Store) CancelTrip(ctx context.Context, telegramID, tripID int64) (bool, error) {
	n, err := s.q.CancelTrip(ctx, storedb.CancelTripParams{TripID: tripID, TelegramUserID: telegramID})
	if err != nil {
		return false, fmt.Errorf("store: cancel trip %d: %w", tripID, err)
	}
	return n > 0, nil
}

// moveAlerts moves the unsent alerts of the user's scheduled trips to leadMin
// before their latest departures.
func (s *Store) moveAlerts(ctx context.Context, tx pgx.Tx, q *storedb.Queries, userID int64, leadMin int) error {
	trips, err := q.MoveAlerts(ctx, storedb.MoveAlertsParams{UserID: userID, LeadMinutes: int32(leadMin)})
	if err != nil {
		return fmt.Errorf("move alerts: %w", err)
	}
	for _, t := range trips {
		if err := s.wakeJob(ctx, tx, t); err != nil {
			return err
		}
	}
	return nil
}

// wakeJob runs the job of a trip whose alert has moved. The job may be
// waiting for a time that is now too late, so it runs at once, and waits
// again if nothing is due (jobs.Worker). A job already running is left alone:
// it reads the lead time on its next run.
func (s *Store) wakeJob(ctx context.Context, tx pgx.Tx, t storedb.MoveAlertsRow) error {
	first := jobs.FirstRun(core.TripPlan{LatestDeparture: t.LatestDeparture}, t.AlertAt)
	if err := s.wake(ctx, tx, jobs.RecheckTripArgs{TripID: t.ID}, first); err != nil {
		return fmt.Errorf("trip %d: %w", t.ID, err)
	}
	return nil
}

// wake runs a waiting job at once, or adds it, for at, if there is none. The
// job is unique by its args, so inserting it finds the one there is.
func (s *Store) wake(ctx context.Context, tx pgx.Tx, args river.JobArgs, at time.Time) error {
	res, err := s.river.InsertTx(ctx, tx, args, &river.InsertOpts{ScheduledAt: at})
	if err != nil {
		return fmt.Errorf("find job: %w", err)
	}
	if !res.UniqueSkippedAsDuplicate {
		return nil // there was none, and now there is one at the right time
	}
	if _, err := s.river.JobRetryTx(ctx, tx, res.Job.ID); err != nil {
		return fmt.Errorf("run job: %w", err)
	}
	return nil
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
		Status:     r.Status,
		TelegramID: r.TelegramUserID,
		ChatID:     r.TelegramChatID,
		FromHome:   r.FromHome,
		LeadMin:    int(r.LeadMinutes),
		Prefs: core.Prefs{
			BusOn: r.BusOn, MRTOn: r.MrtOn, LRTOn: r.LrtOn,
			MaxWalkM: int(r.MaxWalkM), BufferMin: int(r.BufferMinutes), FareType: r.FareType,
		},
		AlertSentAt:    sgtPtr(r.AlertSentAt),
		AlertMessageID: int(lo.FromPtr(r.AlertMessageID)),
		LeaveNowSentAt: sgtPtr(r.LeaveNowSentAt),
		FallbackSentAt: sgtPtr(r.FallbackSentAt),
		Version:        int(r.PlanVersion),
	}, true, nil
}

// UpdateTripPlan saves what a recheck found: the trip's moved times or new
// route, and the alert time that follows from them.
func (s *Store) UpdateTripPlan(ctx context.Context, tripID int64, version int, p core.TripPlan, alertAt time.Time) error {
	stations := p.RailStations
	if stations == nil {
		stations = []string{} // the column is NOT NULL
	}
	err := ifCurrent(s.q.UpdateTripPlan(ctx, storedb.UpdateTripPlanParams{
		ID:              tripID,
		PlanVersion:     int32(version),
		RouteKey:        p.RouteKey,
		LatestDeparture: p.LatestDeparture,
		SafeDeparture:   timePtr(p.SafeDeparture),
		FirstBoardAt:    p.FirstBoardAt,
		BoardDeadline:   timePtr(p.BoardDeadline),
		RailStations:    stations,
		AlertAt:         alertAt,
	}))
	if err != nil {
		return fmt.Errorf("store: update trip plan: %w", err)
	}
	return nil
}

// RecordCheck adds a row to trip_checks.
func (s *Store) RecordCheck(ctx context.Context, tripID int64, c jobs.Check) error {
	err := s.q.InsertTripCheck(ctx, storedb.InsertTripCheckParams{
		TripID:          tripID,
		CheckedAt:       c.At,
		Kind:            lo.Ternary(c.Full, "full", "cheap"),
		Live:            c.Live,
		Outcome:         c.Outcome,
		LatestDeparture: timePtr(c.LatestDeparture),
	})
	if err != nil {
		return fmt.Errorf("store: record trip check: %w", err)
	}
	return nil
}

// MarkLeaveNowSent records the trip's "leave now" message as sent at at.
func (s *Store) MarkLeaveNowSent(ctx context.Context, tripID int64, version int, at time.Time) error {
	if err := ifCurrent(s.q.MarkLeaveNowSent(ctx, storedb.MarkLeaveNowSentParams{ID: tripID, PlanVersion: int32(version), LeaveNowSentAt: &at})); err != nil {
		return fmt.Errorf("store: mark leave now sent: %w", err)
	}
	return nil
}

// MarkFallbackSent records the trip's fallback message as sent at at.
func (s *Store) MarkFallbackSent(ctx context.Context, tripID int64, version int, at time.Time) error {
	if err := ifCurrent(s.q.MarkFallbackSent(ctx, storedb.MarkFallbackSentParams{ID: tripID, PlanVersion: int32(version), FallbackSentAt: &at})); err != nil {
		return fmt.Errorf("store: mark fallback sent: %w", err)
	}
	return nil
}

// MarkAlertSent records the trip's alert as sent at at, as message
// messageID, which later rechecks may edit.
func (s *Store) MarkAlertSent(ctx context.Context, tripID int64, version int, messageID int, at time.Time) error {
	msg := int64(messageID)
	if err := ifCurrent(s.q.MarkAlertSent(ctx, storedb.MarkAlertSentParams{ID: tripID, PlanVersion: int32(version), AlertSentAt: &at, AlertMessageID: &msg})); err != nil {
		return fmt.Errorf("store: mark alert sent: %w", err)
	}
	return nil
}

// ExpireTrip ends the trip, if it is still scheduled.
func (s *Store) ExpireTrip(ctx context.Context, tripID int64, version int) error {
	if err := ifCurrent(s.q.ExpireTrip(ctx, storedb.ExpireTripParams{ID: tripID, PlanVersion: int32(version)})); err != nil {
		return fmt.Errorf("store: expire trip: %w", err)
	}
	return nil
}

// ifCurrent turns an update by the RecheckTrip job that found no row at its
// version into jobs.ErrTripReplanned.
func ifCurrent(rows int64, err error) error {
	if err == nil && rows == 0 {
		return jobs.ErrTripReplanned
	}
	return err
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
