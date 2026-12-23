package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
)

// PlanRecurringArgs is the PlanRecurring job: it plans a recurring trip's
// (UC11) trip for one arrival, a few hours ahead (core.PlanAhead), then adds
// the job for the arrival after. There is a job per arrival, not one that
// snoozes for ever, so that each starts with a clean count of failures:
// river waits longer after each, and gives up in the end.
type PlanRecurringArgs struct {
	SeriesID int64 `json:"series_id"`
	ArriveBy int64 `json:"arrive_by"` // Unix time, so that equal arrivals are equal args
}

// NewPlanRecurring is the job for the recurring trip's arrival at arriveBy.
func NewPlanRecurring(seriesID int64, arriveBy time.Time) PlanRecurringArgs {
	return PlanRecurringArgs{SeriesID: seriesID, ArriveBy: arriveBy.Unix()}
}

func (PlanRecurringArgs) Kind() string { return "plan_recurring" }

// InsertOpts makes the job unique per arrival.
func (PlanRecurringArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// Series is a recurring trip as the job reads it, with its user as they are
// now.
type Series struct {
	bot.RecurringTrip
	User bot.User
}

// SeriesStore is what the job needs of the store. *store.Store implements it.
type SeriesStore interface {
	// SeriesForPlanning returns the recurring trip; ok is false if it was
	// deleted.
	SeriesForPlanning(ctx context.Context, id int64) (s Series, ok bool, err error)
	// ScheduleTrip saves t, a day of the recurring trip t.SeriesID, as bot.Store
	// says. If that arrival has its trip already, it returns its ID, even if
	// the user cancelled it. It returns ErrTripReplanned if the recurring
	// trip was deleted, or its places are no longer t's.
	ScheduleTrip(ctx context.Context, telegramID int64, t bot.Trip) (id int64, err error)
	// AdvanceSeries records that the arrival done was dealt with, and adds the
	// job for the next.
	AdvanceSeries(ctx context.Context, id int64, done, next time.Time, lead time.Duration) error
}

// planAttempts is how often a trip is tried while the router is down, a few
// minutes in all with river's backoff, before the user is told.
const planAttempts = 4

// PlanWorker runs PlanRecurring jobs.
type PlanWorker struct {
	river.WorkerDefaults[PlanRecurringArgs]

	Store   SeriesStore
	Sender  bot.Sender
	Planner core.Planner
	Clock   clock.Clock
	Log     *slog.Logger // nil means slog.Default()
}

// Work plans the job's arrival. Whatever comes of it, the recurring trip goes
// on to its next one; only a failure of the store, or of the router at first,
// is retried.
func (w *PlanWorker) Work(ctx context.Context, job *river.Job[PlanRecurringArgs]) error {
	s, ok, err := w.Store.SeriesForPlanning(ctx, job.Args.SeriesID)
	if err != nil {
		return err
	}
	if !ok || s.Next.Unix() != job.Args.ArriveBy {
		return nil // deleted, or dealt with already
	}
	now := w.Clock.Now()
	// A changed lead time runs the job at once, which can be too early.
	if at := s.Next.Add(-core.PlanAhead(s.User.Lead())); now.Before(at) {
		return river.JobSnooze(at.Sub(now))
	}
	next := s.Weekly.Next(s.Next)
	if s.Next.After(now) {
		m, err := w.plan(ctx, s, next, job.Attempt >= planAttempts)
		switch {
		case errors.Is(err, ErrTripReplanned):
			return river.JobSnooze(0) // its places moved meanwhile
		case err != nil:
			return err
		case m != nil:
			w.tell(ctx, s, *m)
		}
	} else { // the bot was down until after the arrival
		w.log().WarnContext(ctx, "recurring trip missed", "series", s.ID, "user", s.User.TelegramID, "arrive_by", s.Next)
		next = s.Weekly.Next(now)
	}
	return w.Store.AdvanceSeries(ctx, s.ID, s.Next, next, s.User.Lead())
}

// plan schedules the trip for s.Next by the route that leaves latest. m is
// what to tell the user, if anything: why there is no trip, or that it goes
// outside their preferences. lastTry says not to retry if the router is down.
func (w *PlanWorker) plan(ctx context.Context, s Series, next time.Time, lastTry bool) (m *bot.Message, err error) {
	fail := func(why bot.PlanFailure) (*bot.Message, error) {
		w.log().InfoContext(ctx, "recurring trip not planned", "series", s.ID, "user", s.User.TelegramID, "arrive_by", s.Next, "why", why)
		m := bot.RecurringFailedMessage(s.RecurringTrip, why, next, w.Clock.Now())
		return &m, nil
	}
	if core.SamePlace(s.From, s.To) {
		return fail(bot.PlanSamePlace)
	}
	plan, kind, err := w.Planner.PlanTrip(ctx, s.From.LatLng, s.To.LatLng, s.Next, "", s.User.Prefs)
	switch {
	case errors.Is(err, core.ErrRoutingUnavailable) && lastTry:
		w.log().WarnContext(ctx, "plan recurring trip", "series", s.ID, "err", err)
		return fail(bot.PlanRoutingDown)
	case err != nil:
		return nil, fmt.Errorf("plan recurring trip: %w", err)
	case kind == core.PlanNoRoute:
		return fail(bot.PlanNoneOnTime)
	}
	t := bot.Trip{
		SeriesID: s.ID, From: s.From, To: s.To, ArriveBy: s.Next,
		Plan: plan, AlertAt: plan.LatestDeparture.Add(-s.User.Lead()),
	}
	id, err := w.Store.ScheduleTrip(ctx, s.User.TelegramID, t)
	switch {
	case errors.Is(err, bot.ErrTooManyTrips):
		return fail(bot.PlanTooManyTrips)
	case err != nil:
		return nil, err
	}
	w.log().InfoContext(ctx, "recurring trip planned", "series", s.ID, "trip", id, "user", s.User.TelegramID,
		"latest_departure", plan.LatestDeparture, "alert_at", t.AlertAt)
	if kind != core.PlanFound {
		m := bot.RecurringRelaxedMessage(t, w.Clock.Now())
		return &m, nil
	}
	return nil, nil
}

// tell sends m. A failure is only logged: a user who blocked the bot must not
// stop the next trips from being planned.
func (w *PlanWorker) tell(ctx context.Context, s Series, m bot.Message) {
	if _, err := w.Sender.Send(ctx, s.User.ChatID, m); err != nil {
		w.log().WarnContext(ctx, "send recurring trip message", "series", s.ID, "user", s.User.TelegramID, "err", err)
	}
}

func (w *PlanWorker) log() *slog.Logger {
	if w.Log != nil {
		return w.Log
	}
	return slog.Default()
}
