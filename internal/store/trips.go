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

// CurrentTrip returns the user's scheduled trip, or if there is none the last
// one to pass its latest departure (see bot.Store). Times are in SGT.
func (s *Store) CurrentTrip(ctx context.Context, telegramID int64) (bot.Trip, bool, error) {
	r, err := s.q.GetCurrentTrip(ctx, telegramID)
	if isNoRows(err) {
		return bot.Trip{}, false, nil
	}
	if err != nil {
		return bot.Trip{}, false, fmt.Errorf("store: load current trip: %w", err)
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
	err := s.inTx(ctx, func(tx pgx.Tx, q *storedb.Queries) error {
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

// moveAlert moves the unsent alert of the user's scheduled trip, if any, to
// leadMin before its latest departure. The trip's job may be waiting for a
// time that is now too late, so it runs at once, and waits again if nothing
// is due (jobs.Worker). A job already running is left alone: it reads the
// lead time on its next run.
func (s *Store) moveAlert(ctx context.Context, tx pgx.Tx, q *storedb.Queries, userID int64, leadMin int) error {
	t, err := q.MoveAlert(ctx, storedb.MoveAlertParams{UserID: userID, LeadMinutes: int32(leadMin)})
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("move alert: %w", err)
	}
	// The job is unique per trip, so inserting it finds the one there is.
	first := jobs.FirstRun(core.TripPlan{LatestDeparture: t.LatestDeparture}, t.AlertAt)
	res, err := s.river.InsertTx(ctx, tx, jobs.RecheckTripArgs{TripID: t.ID}, &river.InsertOpts{ScheduledAt: first})
	if err != nil {
		return fmt.Errorf("find job of trip %d: %w", t.ID, err)
	}
	if !res.UniqueSkippedAsDuplicate {
		return nil // it had none, and now has one at the right time
	}
	if _, err := s.river.JobRetryTx(ctx, tx, res.Job.ID); err != nil {
		return fmt.Errorf("run job of trip %d: %w", t.ID, err)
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
	}, true, nil
}

// UpdateTripPlan saves what a recheck found: the trip's moved times or new
// route, and the alert time that follows from them.
func (s *Store) UpdateTripPlan(ctx context.Context, tripID int64, p core.TripPlan, alertAt time.Time) error {
	stations := p.RailStations
	if stations == nil {
		stations = []string{} // the column is NOT NULL
	}
	err := s.q.UpdateTripPlan(ctx, storedb.UpdateTripPlanParams{
		ID:              tripID,
		RouteKey:        p.RouteKey,
		LatestDeparture: p.LatestDeparture,
		SafeDeparture:   timePtr(p.SafeDeparture),
		FirstBoardAt:    p.FirstBoardAt,
		BoardDeadline:   timePtr(p.BoardDeadline),
		RailStations:    stations,
		AlertAt:         alertAt,
	})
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
func (s *Store) MarkLeaveNowSent(ctx context.Context, tripID int64, at time.Time) error {
	if err := s.q.MarkLeaveNowSent(ctx, storedb.MarkLeaveNowSentParams{ID: tripID, LeaveNowSentAt: &at}); err != nil {
		return fmt.Errorf("store: mark leave now sent: %w", err)
	}
	return nil
}

// MarkFallbackSent records the trip's fallback message as sent at at.
func (s *Store) MarkFallbackSent(ctx context.Context, tripID int64, at time.Time) error {
	if err := s.q.MarkFallbackSent(ctx, storedb.MarkFallbackSentParams{ID: tripID, FallbackSentAt: &at}); err != nil {
		return fmt.Errorf("store: mark fallback sent: %w", err)
	}
	return nil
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
