// Package jobs is LeaveBy's background work, on river: the RecheckTrip job
// that sends a scheduled trip's alert (design: Rechecks and alerts).
//
// Each scheduled trip has one RecheckTrip job, inserted with the trip in the
// same transaction (store.ScheduleTrip), so a trip saved is never left
// without one. Each run loads the trip and decides what is due: nothing, the
// alert, or the end of the trip. Waiting is done by snoozing the job, which
// river keeps in Postgres, so a restart loses nothing.
//
// This is the minimal job: it sends the alert at the alert time and expires
// the trip once its latest departure passes. Live rechecks against LTA data,
// the leave-now message and the fallback (UC03) are to come, in this job.
package jobs

import (
	"context"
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
	// firstRunBefore is how long before the latest departure the first run
	// is due, if the alert is not due earlier.
	firstRunBefore = 30 * time.Minute
	// recheckEvery is the longest a run waits for the alert. Each run reads
	// the user's lead time, so a change in /prefs applies within this.
	recheckEvery = 5 * time.Minute
)

// FirstRun is when a trip's job first runs: at the alert time, or 30
// minutes before the latest departure if that is earlier.
func FirstRun(p core.TripPlan, alertAt time.Time) time.Time {
	return earliest(alertAt, p.LatestDeparture.Add(-firstRunBefore))
}

// Trip is a trip as the job reads it.
type Trip struct {
	bot.Trip
	Status      string // trips.status: only "scheduled" trips are acted on
	TelegramID  int64
	ChatID      int64
	LeadMin     int       // the user's lead time now
	AlertSentAt time.Time // zero until the alert is sent
}

// StatusScheduled is the status of a trip still to be made.
const StatusScheduled = "scheduled"

// AlertAt is when the alert is due: the latest departure less the user's
// current lead time.
func (t Trip) AlertAt() time.Time {
	return t.Plan.LatestDeparture.Add(-time.Duration(t.LeadMin) * time.Minute)
}

// Store is what the job needs of the store. *store.Store implements it.
type Store interface {
	// TripForRecheck returns the trip, whatever its status; ok is false if
	// there is none.
	TripForRecheck(ctx context.Context, tripID int64) (t Trip, ok bool, err error)
	// MarkAlertSent records the alert sent at at, as message messageID.
	MarkAlertSent(ctx context.Context, tripID int64, messageID int, at time.Time) error
	// ExpireTrip ends the trip if it is still scheduled.
	ExpireTrip(ctx context.Context, tripID int64) error
}

// Worker runs RecheckTrip jobs.
type Worker struct {
	river.WorkerDefaults[RecheckTripArgs]

	Store  Store
	Sender bot.Sender
	Clock  clock.Clock
	Log    *slog.Logger // nil means slog.Default()
}

// Work runs the job once. It ends the job (returns nil) once there is
// nothing left to do for the trip, and otherwise snoozes it until the next
// thing is due. An error retries the run with river's backoff.
func (w *Worker) Work(ctx context.Context, job *river.Job[RecheckTripArgs]) error {
	id := job.Args.TripID
	t, ok, err := w.Store.TripForRecheck(ctx, id)
	if err != nil {
		return err
	}
	if !ok || t.Status != StatusScheduled {
		return nil // replaced, cancelled or already over
	}
	now := w.Clock.Now()
	if !now.Before(t.Plan.LatestDeparture) {
		if err := w.Store.ExpireTrip(ctx, id); err != nil {
			return err
		}
		w.log().InfoContext(ctx, "trip expired", "trip", id, "user", t.TelegramID)
		return nil
	}
	if t.AlertSentAt.IsZero() {
		if due := t.AlertAt(); now.Before(due) {
			return river.JobSnooze(min(due.Sub(now), recheckEvery))
		}
		if err := w.sendAlert(ctx, t, now); err != nil {
			return err
		}
	}
	return river.JobSnooze(t.Plan.LatestDeparture.Sub(now)) // the last run expires the trip
}

// sendAlert sends the alert, then records it. A failure to record leaves
// the alert unsent as far as the next run knows, so a retry may send it
// twice; the other order could lose it (design: Rechecks and alerts).
func (w *Worker) sendAlert(ctx context.Context, t Trip, now time.Time) error {
	msgID, err := w.Sender.Send(ctx, t.ChatID, bot.AlertMessage(t.Trip, now))
	if err != nil {
		return fmt.Errorf("send alert: %w", err)
	}
	if err := w.Store.MarkAlertSent(ctx, t.ID, msgID, now); err != nil {
		return fmt.Errorf("record alert: %w", err)
	}
	w.log().InfoContext(ctx, "alert sent", "trip", t.ID, "user", t.TelegramID,
		"latest_departure", t.Plan.LatestDeparture, "late", now.Sub(t.AlertAt()).Round(time.Second))
	return nil
}

func (w *Worker) log() *slog.Logger {
	if w.Log != nil {
		return w.Log
	}
	return slog.Default()
}

// NewClient returns a river client that works RecheckTrip jobs with w.
// Start it to begin working, and Stop it before the pool closes.
func NewClient(pool *pgxpool.Pool, w *Worker, log *slog.Logger) (*river.Client[pgx.Tx], error) {
	workers := river.NewWorkers()
	river.AddWorker(workers, w)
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
