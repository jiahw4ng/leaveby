// Package jobs is LeaveBy's background work, on river: the PlanRecurring job
// that plans the trips of a recurring trip (UC11; recurring.go), and the
// RecheckTrip job that rechecks a scheduled trip against live data and sends
// its messages (UC03; design: Rechecks and alerts).
//
// Each scheduled trip has one RecheckTrip job, inserted with the trip in the
// same transaction (store.ScheduleTrip), so a trip saved is never left
// without one. Each run loads the trip, rechecks it (core.Rechecker), saves
// what moved, sends or edits what is due, and snoozes the job until the next
// thing is due. river keeps the job in Postgres, so a restart loses nothing.
//
// The messages: the alert at the alert time, edited silently when the
// latest departure moves, an update with sound when it moves 2 minutes or
// more earlier, the new route when the planned one breaks, "leave now" 2
// minutes before the latest departure, and one fallback if nothing arrives
// on time any more. The job ends when the latest departure passes, after a
// fallback, or when the trip is no longer scheduled.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
)

// RecheckTripArgs is the RecheckTrip job: one per scheduled trip.
type RecheckTripArgs struct {
	TripID int64 `json:"trip_id"`
}

func (RecheckTripArgs) Kind() string { return "recheck_trip" }

// InsertOpts makes the job unique per trip, so a retried or doubled save
// cannot create two.
func (RecheckTripArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

const (
	// firstRunBefore is how long before the latest departure rechecks start,
	// if the alert is not due earlier.
	firstRunBefore = 30 * time.Minute
	// Rechecks run every recheckEvery, and every finalRecheckEvery in the
	// last finalStretch before the latest departure (UC03 1). Each run reads
	// the user's lead time, and a change in /prefs runs the job at once.
	recheckEvery      = 5 * time.Minute
	finalStretch      = 10 * time.Minute
	finalRecheckEvery = time.Minute
	// leaveNowBefore is when "leave now" goes (UC03 4).
	leaveNowBefore = 2 * time.Minute
)

// FirstRun is when a trip's job first runs: at the alert time, or 30
// minutes before the latest departure if that is earlier.
func FirstRun(p core.TripPlan, alertAt time.Time) time.Time {
	return earliest(alertAt, p.LatestDeparture.Add(-firstRunBefore))
}

// Trip is a trip as the job reads it.
type Trip struct {
	bot.Trip
	Status         string // trips.status: only "scheduled" trips are acted on
	TelegramID     int64
	ChatID         int64
	FromHome       bool       // the trip starts at the user's home
	LeadMin        int        // the user's lead time now
	Prefs          core.Prefs // the user's preferences now, for a re-route
	AlertSentAt    time.Time  // zero until the alert is sent
	AlertMessageID int        // the alert's Telegram message, to edit; 0 if unknown
	LeaveNowSentAt time.Time  // zero until "leave now" is sent
	FallbackSentAt time.Time  // zero until the fallback is sent
	Version        int        // goes up when the trip is planned again for a moved place
}

// StatusScheduled is the status of a trip still to be made.
const StatusScheduled = "scheduled"

// AlertAt is when the alert is due: the latest departure less the user's
// current lead time.
func (t Trip) AlertAt() time.Time {
	return t.Plan.LatestDeparture.Add(-time.Duration(t.LeadMin) * time.Minute)
}

func (t Trip) leaveNowAt() time.Time { return t.Plan.LatestDeparture.Add(-leaveNowBefore) }

// Check is one recheck, as trip_checks records it.
type Check struct {
	At              time.Time
	Full            bool // searched again, not only LTA
	Live            bool
	Outcome         string
	LatestDeparture time.Time
}

// ErrTripReplanned is Store refusing a change to a trip that was planned again
// (bot.Store.MovePlace) since the version given.
var ErrTripReplanned = errors.New("trip was planned again")

// Store is what the job needs of the store. *store.Store implements it. The
// methods that change a trip take the version loaded, and change nothing and
// return ErrTripReplanned if it is no longer the trip's.
type Store interface {
	// TripForRecheck returns the trip, whatever its status; ok is false if
	// there is none.
	TripForRecheck(ctx context.Context, tripID int64) (t Trip, ok bool, err error)
	// UpdateTripPlan saves a recheck's moved times or new route.
	UpdateTripPlan(ctx context.Context, tripID int64, version int, p core.TripPlan, alertAt time.Time) error
	RecordCheck(ctx context.Context, tripID int64, c Check) error
	// MarkAlertSent records the alert sent at at, as message messageID.
	MarkAlertSent(ctx context.Context, tripID int64, version int, messageID int, at time.Time) error
	MarkLeaveNowSent(ctx context.Context, tripID int64, version int, at time.Time) error
	MarkFallbackSent(ctx context.Context, tripID int64, version int, at time.Time) error
	// ExpireTrip ends the trip if it is still scheduled.
	ExpireTrip(ctx context.Context, tripID int64, version int) error
}

// Rechecker rechecks a trip against live data. core.Rechecker implements it.
type Rechecker interface {
	Recheck(ctx context.Context, in core.RecheckInput) core.RecheckResult
}

// Worker runs RecheckTrip jobs.
type Worker struct {
	river.WorkerDefaults[RecheckTripArgs]

	Store     Store
	Sender    bot.Sender
	Rechecker Rechecker
	Clock     clock.Clock
	Log       *slog.Logger // nil means slog.Default()
}

// Work runs the job once. It ends the job (returns nil) once there is
// nothing left to do for the trip, and otherwise snoozes it until the next
// thing is due. An error retries the run with river's backoff.
//
// If the trip is planned again meanwhile, because its start or destination
// moved, what this run knows is out of date, so it starts over at once.
func (w *Worker) Work(ctx context.Context, job *river.Job[RecheckTripArgs]) error {
	err := w.run(ctx, job.Args.TripID)
	if errors.Is(err, ErrTripReplanned) {
		w.log().InfoContext(ctx, "trip planned again during its recheck", "trip", job.Args.TripID)
		return river.JobSnooze(0)
	}
	return err
}

func (w *Worker) run(ctx context.Context, id int64) error {
	t, ok, err := w.Store.TripForRecheck(ctx, id)
	if err != nil {
		return err
	}
	if !ok || t.Status != StatusScheduled {
		return nil // cancelled or already over
	}
	now := w.Clock.Now()
	if !now.Before(t.Plan.LatestDeparture) {
		return w.expire(ctx, t)
	}
	// A changed lead time runs the job at once (store.SaveUser), which can be
	// before rechecks are to start.
	if first := FirstRun(t.Plan, t.AlertAt()); t.AlertSentAt.IsZero() && now.Before(first) {
		return w.snooze(ctx, t, first.Sub(now))
	}

	res := w.recheck(ctx, t, now)
	if err := w.checkCurrent(ctx, t); err != nil { // before sending what it found
		return err
	}
	if res.Outcome == core.NoOnTime {
		return w.giveUp(ctx, t, res, now)
	}
	info := bot.AlertInfo{Live: res.Live, Notes: res.Notes}
	if res.Outcome != core.Unchanged {
		if t, err = w.apply(ctx, t, res, info, now); err != nil {
			return err
		}
	}
	if t.AlertSentAt.IsZero() && !now.Before(t.AlertAt()) {
		if err := w.sendAlert(ctx, t, bot.AlertMessage(t.Trip, info, now), now); err != nil {
			return err
		}
		t.AlertSentAt = now
	}
	// "Leave now" follows an alert sent before its time; an alert sent at or
	// after it says the same.
	if lna := t.leaveNowAt(); t.LeaveNowSentAt.IsZero() && !now.Before(lna) && t.AlertSentAt.Before(lna) {
		if err := w.send(ctx, t, "leave now", bot.LeaveNowMessage(t.Trip)); err != nil {
			return err
		}
		if err := w.Store.MarkLeaveNowSent(ctx, t.ID, t.Version, now); err != nil {
			return fmt.Errorf("record leave now: %w", err)
		}
		t.LeaveNowSentAt = now
	}
	return w.snooze(ctx, t, nextRun(t, now).Sub(now))
}

// snooze puts the job off by d, unless the trip was planned again since it
// was loaded: d is then for the old times.
func (w *Worker) snooze(ctx context.Context, t Trip, d time.Duration) error {
	if err := w.checkCurrent(ctx, t); err != nil {
		return err
	}
	return river.JobSnooze(d)
}

// checkCurrent returns ErrTripReplanned if t was planned again since it was
// loaded.
func (w *Worker) checkCurrent(ctx context.Context, t Trip) error {
	now, ok, err := w.Store.TripForRecheck(ctx, t.ID)
	if err == nil && ok && now.Version != t.Version {
		return ErrTripReplanned
	}
	return err
}

// recheck rechecks the trip and records the check. Failed lookups and a
// failed record are logged: the recheck still stands.
func (w *Worker) recheck(ctx context.Context, t Trip, now time.Time) core.RecheckResult {
	res := w.Rechecker.Recheck(ctx, core.RecheckInput{
		Plan: t.Plan, From: t.From.LatLng, To: t.To.LatLng, ArriveBy: t.ArriveBy, Prefs: t.Prefs,
	})
	for _, p := range res.Problems {
		w.log().WarnContext(ctx, "recheck lookup failed", "trip", t.ID, "err", p)
	}
	c := Check{At: now, Full: res.Full, Live: res.Live, Outcome: res.Outcome.String(), LatestDeparture: res.Plan.LatestDeparture}
	if err := w.Store.RecordCheck(ctx, t.ID, c); err != nil {
		w.log().WarnContext(ctx, "record trip check", "trip", t.ID, "err", err)
	}
	if res.Outcome != core.Unchanged {
		w.log().InfoContext(ctx, "trip rechecked", "trip", t.ID, "user", t.TelegramID, "outcome", c.Outcome,
			"latest_departure", res.Plan.LatestDeparture, "was", t.Plan.LatestDeparture, "live", res.Live)
	}
	return res
}

// apply saves a moved or new plan and tells the user as UC03 says: a new
// route always, with sound; a sent alert is edited silently, and followed by
// an update with sound if the departure moved noticeably earlier. A new
// route sent when the alert is due stands in for the alert.
func (w *Worker) apply(ctx context.Context, t Trip, res core.RecheckResult, info bot.AlertInfo, now time.Time) (Trip, error) {
	was := t.Plan.LatestDeparture
	t.Plan = res.Plan
	t.Trip.AlertAt = t.AlertAt()
	if err := w.Store.UpdateTripPlan(ctx, t.ID, t.Version, t.Plan, t.AlertAt()); err != nil {
		return t, fmt.Errorf("save recheck: %w", err)
	}
	alertSent := !t.AlertSentAt.IsZero()
	if alertSent {
		w.editAlert(ctx, t, bot.AlertMessage(t.Trip, info, now))
	}
	switch {
	case res.Outcome == core.Rerouted && !alertSent && !now.Before(t.AlertAt()):
		if err := w.sendAlert(ctx, t, bot.RerouteMessage(t.Trip, res, t.FromHome, now), now); err != nil {
			return t, err
		}
		t.AlertSentAt = now
	case res.Outcome == core.Rerouted:
		if err := w.send(ctx, t, "new route", bot.RerouteMessage(t.Trip, res, t.FromHome, now)); err != nil {
			return t, err
		}
	case res.Outcome == core.MovedEarlier && alertSent:
		if err := w.send(ctx, t, "earlier", bot.EarlierMessage(t.Trip, was)); err != nil {
			return t, err
		}
	}
	return t, nil
}

// giveUp sends the fallback, once, and ends the trip (UC03 *d).
func (w *Worker) giveUp(ctx context.Context, t Trip, res core.RecheckResult, now time.Time) error {
	if t.FallbackSentAt.IsZero() {
		if err := w.send(ctx, t, "fallback", bot.FallbackMessage(t.Trip, res)); err != nil {
			return err
		}
		if err := w.Store.MarkFallbackSent(ctx, t.ID, t.Version, now); err != nil {
			return fmt.Errorf("record fallback: %w", err)
		}
	}
	return w.expire(ctx, t)
}

func (w *Worker) expire(ctx context.Context, t Trip) error {
	if err := w.Store.ExpireTrip(ctx, t.ID, t.Version); err != nil {
		return err
	}
	w.log().InfoContext(ctx, "trip expired", "trip", t.ID, "user", t.TelegramID)
	return nil
}

// sendAlert sends m as the alert, then records it. Telegram is outside the
// transaction, so a failure to record can mean a retry sends it twice; the
// other order could lose it (design: Rechecks and alerts).
func (w *Worker) sendAlert(ctx context.Context, t Trip, m bot.Message, now time.Time) error {
	msgID, err := w.Sender.Send(ctx, t.ChatID, m)
	if err != nil {
		return fmt.Errorf("send alert: %w", err)
	}
	if err := w.Store.MarkAlertSent(ctx, t.ID, t.Version, msgID, now); err != nil {
		return fmt.Errorf("record alert: %w", err)
	}
	w.log().InfoContext(ctx, "alert sent", "trip", t.ID, "user", t.TelegramID,
		"latest_departure", t.Plan.LatestDeparture, "late", now.Sub(t.AlertAt()).Round(time.Second))
	return nil
}

func (w *Worker) send(ctx context.Context, t Trip, what string, m bot.Message) error {
	if _, err := w.Sender.Send(ctx, t.ChatID, m); err != nil {
		return fmt.Errorf("send %s: %w", what, err)
	}
	w.log().InfoContext(ctx, what+" sent", "trip", t.ID, "user", t.TelegramID)
	return nil
}

// editAlert edits the sent alert. A failed edit leaves it out of date,
// which the messages after it correct, so it is only logged.
func (w *Worker) editAlert(ctx context.Context, t Trip, m bot.Message) {
	if t.AlertMessageID == 0 {
		return
	}
	if err := w.Sender.Edit(ctx, t.ChatID, t.AlertMessageID, m); err != nil {
		w.log().WarnContext(ctx, "edit alert", "trip", t.ID, "err", err)
	}
}

// nextRun is when the job runs next: the next recheck, or sooner if the
// alert, "leave now" or the latest departure comes first.
func nextRun(t Trip, now time.Time) time.Time {
	every := recheckEvery
	if t.Plan.LatestDeparture.Sub(now) <= finalStretch {
		every = finalRecheckEvery
	}
	next := earliest(now.Add(every), t.Plan.LatestDeparture)
	if t.AlertSentAt.IsZero() && t.AlertAt().After(now) {
		next = earliest(next, t.AlertAt())
	}
	if t.LeaveNowSentAt.IsZero() && t.leaveNowAt().After(now) {
		next = earliest(next, t.leaveNowAt())
	}
	return next
}

func (w *Worker) log() *slog.Logger {
	if w.Log != nil {
		return w.Log
	}
	return slog.Default()
}

// NewClient returns a river client that works RecheckTrip jobs with w and
// PlanRecurring jobs with pw.
// Start it to begin working, and Stop it before the pool closes.
func NewClient(pool *pgxpool.Pool, w *Worker, pw *PlanWorker, log *slog.Logger) (*river.Client[pgx.Tx], error) {
	workers := river.NewWorkers()
	river.AddWorker(workers, w)
	river.AddWorker(workers, pw)
	c, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues:  map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 10}},
		Workers: workers,
		Logger:  log,
	})
	if err != nil {
		return nil, fmt.Errorf("jobs: new client: %w", err)
	}
	return c, nil
}

func earliest(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}
