package store_test

import (
	"context"
	"log/slog"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/jobs"
	"github.com/jiahw4ng/leaveby/internal/store"
)

// scheduleTrip saves a user with a trip leaving at latest, alerting
// 15 min before.
func scheduleTrip(t *testing.T, s *store.Store, latest time.Time) (bot.Trip, int64) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, s.SaveUser(ctx, bot.NewUser(5, 50)))
	trip := bot.Trip{
		From: bartley, To: oasis, ArriveBy: latest.Add(40 * time.Minute),
		Plan: core.TripPlan{
			RouteKey: "BUS:158:62071>62139", LatestDeparture: latest,
			SafeDeparture: latest.Add(-10 * time.Minute), FirstBoardAt: latest.Add(3 * time.Minute),
		},
		AlertAt: latest.Add(-15 * time.Minute),
	}
	id, err := s.ScheduleTrip(ctx, 5, trip)
	require.NoError(t, err)
	trip.ID = id
	return trip, id
}

func TestScheduleTrip_InsertsItsJob(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	latest := time.Now().In(clock.SGT).Add(2 * time.Hour).Truncate(time.Second)
	_, id := scheduleTrip(t, s, latest)

	var args string
	var scheduledAt time.Time
	require.NoError(t, pool.QueryRow(ctx,
		`SELECT args::text, scheduled_at FROM river_job WHERE kind = 'recheck_trip'`).Scan(&args, &scheduledAt))
	assert.JSONEq(t, `{"trip_id": `+itoa(id)+`}`, args)
	assert.WithinDuration(t, latest.Add(-30*time.Minute), scheduledAt, time.Second, "30 min before, the earlier of that and the alert time")

	// Another trip gets its own job.
	_, id2 := scheduleTrip(t, s, latest.Add(time.Hour))
	assert.Equal(t, 2, count(t, pool, `SELECT count(*) FROM river_job`))
	assert.Equal(t, 1, count(t, pool, `SELECT count(*) FROM river_job WHERE args->>'trip_id' = $1`, itoa(id2)))
}

func TestSaveUser_LeadTimeMovesTheAlert(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	latest := time.Now().In(clock.SGT).Add(2 * time.Hour).Truncate(time.Second)
	_, id := scheduleTrip(t, s, latest)
	waiting := `SELECT count(*) FROM river_job WHERE state = 'scheduled' AND scheduled_at > now()`
	require.Equal(t, 1, count(t, pool, waiting))

	u := bot.NewUser(5, 50)
	u.Prefs.BufferMin = 20
	require.NoError(t, s.SaveUser(ctx, u))
	assert.Equal(t, 1, count(t, pool, waiting), "another setting leaves the job waiting")

	u.LeadMin = 60
	require.NoError(t, s.SaveUser(ctx, u))
	got, _, err := s.Trip(ctx, 5, id)
	require.NoError(t, err)
	assert.True(t, latest.Add(-time.Hour).Equal(got.AlertAt), "the stored alert time")
	assert.Equal(t, 1, count(t, pool, `SELECT count(*) FROM river_job`), "the same job")
	assert.Equal(t, 1, count(t, pool, `SELECT count(*) FROM river_job WHERE state = 'available' AND scheduled_at <= now()`), "due at once")

	// Once the alert is sent, its time no longer matters.
	require.NoError(t, s.MarkAlertSent(ctx, id, 0, 1, time.Now()))
	u.LeadMin = 30
	require.NoError(t, s.SaveUser(ctx, u))
	got, _, err = s.Trip(ctx, 5, id)
	require.NoError(t, err)
	assert.True(t, latest.Add(-time.Hour).Equal(got.AlertAt))
}

// TestLeadTime_EndToEnd runs the real river worker: a longer lead time that
// makes a waiting trip's alert due sends it, though its job was to run later.
func TestLeadTime_EndToEnd(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	sender := &recordingSender{sent: make(chan bot.Message, 1)}
	worker, err := jobs.NewClient(s.Pool(), &jobs.Worker{Store: s, Sender: sender, Rechecker: unchanged{}, Clock: clock.Real{}, Log: quiet}, &jobs.PlanWorker{Store: s}, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	require.NoError(t, worker.Start(ctx))
	t.Cleanup(func() { _ = worker.Stop(context.Background()) })

	scheduleTrip(t, s, time.Now().Add(50*time.Minute)) // job in 20 min
	u := bot.NewUser(5, 50)
	u.LeadMin = 45 // alert in 5 min: the job runs, and waits
	require.NoError(t, s.SaveUser(ctx, u))
	require.Eventually(t, func() bool {
		return count(t, pool, `SELECT count(*) FROM river_job WHERE state = 'scheduled'
			AND scheduled_at BETWEEN now() + interval '4 min' AND now() + interval '6 min'`) == 1
	}, 15*time.Second, 50*time.Millisecond, "waiting for the new alert time")
	assert.Empty(t, sender.sent)

	u.LeadMin = 60 // alert 10 min ago
	require.NoError(t, s.SaveUser(ctx, u))
	select {
	case m := <-sender.sent:
		assert.Contains(t, m.Text, "⏰ <b>Leave by")
	case <-time.After(15 * time.Second):
		t.Fatal("no alert sent")
	}
}

func TestTripForRecheck(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	_, ok, err := s.TripForRecheck(ctx, 99)
	require.NoError(t, err)
	assert.False(t, ok)

	latest := time.Now().In(clock.SGT).Add(time.Hour).Truncate(time.Second)
	trip, id := scheduleTrip(t, s, latest)
	got, ok, err := s.TripForRecheck(ctx, id)
	require.NoError(t, err)
	require.True(t, ok)
	trip.Plan.RailStations = []string{}
	assert.Equal(t, jobs.Trip{
		Trip: trip, Status: "scheduled", TelegramID: 5, ChatID: 50,
		LeadMin: bot.DefaultLeadMin, Prefs: core.DefaultPrefs(),
	}, got)

	sentAt := latest.Add(-15 * time.Minute)
	require.NoError(t, s.MarkAlertSent(ctx, id, 0, 321, sentAt))
	got, _, err = s.TripForRecheck(ctx, id)
	require.NoError(t, err)
	assert.True(t, sentAt.Equal(got.AlertSentAt))

	require.NoError(t, s.MarkLeaveNowSent(ctx, id, 0, latest.Add(-2*time.Minute)))
	require.NoError(t, s.MarkFallbackSent(ctx, id, 0, latest.Add(-time.Minute)))
	got, _, err = s.TripForRecheck(ctx, id)
	require.NoError(t, err)
	assert.Equal(t, 321, got.AlertMessageID)
	assert.True(t, latest.Add(-2*time.Minute).Equal(got.LeaveNowSentAt))
	assert.True(t, latest.Add(-time.Minute).Equal(got.FallbackSentAt))

	require.NoError(t, s.ExpireTrip(ctx, id, 0))
	assert.Equal(t, "expired", status(t, pool, id))
	_, ok, err = s.Trip(ctx, 5, id)
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestCancelTrip(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	_, id := scheduleTrip(t, s, time.Now().Add(time.Hour))
	require.NoError(t, s.SaveUser(ctx, bot.NewUser(6, 60)))

	ok, err := s.CancelTrip(ctx, 6, id)
	require.NoError(t, err)
	assert.False(t, ok, "another user's trip")
	assert.Equal(t, "scheduled", status(t, pool, id))

	ok, err = s.CancelTrip(ctx, 5, id)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "cancelled", status(t, pool, id))
	_, ok, err = s.Trip(ctx, 5, id)
	require.NoError(t, err)
	assert.False(t, ok)

	ok, err = s.CancelTrip(ctx, 5, id)
	require.NoError(t, err)
	assert.False(t, ok, "already cancelled")
}

func TestUpcomingTrips(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	now := time.Now()
	upcoming := func(now time.Time) []int64 {
		t.Helper()
		trips, err := s.UpcomingTrips(ctx, 5, now)
		require.NoError(t, err)
		return lo.Map(trips, func(tr bot.Trip, _ int) int64 { return tr.ID })
	}
	assert.Empty(t, upcoming(now))
	// Each arrives 40 min after its latest departure.
	_, later := scheduleTrip(t, s, now.Add(2*time.Hour))
	_, sooner := scheduleTrip(t, s, now.Add(time.Hour))
	assert.Equal(t, []int64{sooner, later}, upcoming(now), "the soonest first")

	require.NoError(t, s.ExpireTrip(ctx, sooner, 0))
	assert.Equal(t, []int64{sooner, later}, upcoming(now.Add(90*time.Minute)), "under way")
	assert.Equal(t, []int64{later}, upcoming(now.Add(101*time.Minute)), "arrived")
	_, ok, err := s.Trip(ctx, 5, sooner)
	require.NoError(t, err)
	assert.True(t, ok)

	require.NoError(t, s.SaveUser(ctx, bot.NewUser(6, 60)))
	_, ok, err = s.Trip(ctx, 6, sooner)
	require.NoError(t, err)
	assert.False(t, ok, "another user's trip")

	_, err = s.CancelTrip(ctx, 5, later)
	require.NoError(t, err)
	assert.Equal(t, []int64{sooner}, upcoming(now), "not a cancelled one")
	require.NoError(t, s.MarkFallbackSent(ctx, sooner, 0, now))
	assert.Empty(t, upcoming(now), "nor one given up on")
	_, ok, err = s.Trip(ctx, 5, sooner)
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestSaveUser_LeadTimeMovesEveryUnsentAlert(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	latest := time.Now().In(clock.SGT).Add(2 * time.Hour).Truncate(time.Second)
	_, sent := scheduleTrip(t, s, latest)
	_, second := scheduleTrip(t, s, latest.Add(time.Hour))
	_, third := scheduleTrip(t, s, latest.Add(2*time.Hour))
	require.NoError(t, s.MarkAlertSent(ctx, sent, 0, 1, time.Now()))

	u := bot.NewUser(5, 50)
	u.LeadMin = 60
	require.NoError(t, s.SaveUser(ctx, u))
	for id, want := range map[int64]time.Time{
		sent: latest.Add(-15 * time.Minute), second: latest, third: latest.Add(time.Hour),
	} {
		got, _, err := s.Trip(ctx, 5, id)
		require.NoError(t, err)
		assert.True(t, want.Equal(got.AlertAt), "trip %d alerts at %s, want %s", id, got.AlertAt, want)
	}
	assert.Equal(t, 3, count(t, pool, `SELECT count(*) FROM river_job`), "the same jobs")
	assert.Equal(t, 2, count(t, pool, `SELECT count(*) FROM river_job WHERE state = 'available' AND scheduled_at <= now()`), "both due at once")
}

func TestExpireTrip_KeepsAnEndedTrip(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	_, id := scheduleTrip(t, s, time.Now().Add(time.Hour))
	_, err := pool.Exec(ctx, `UPDATE trips SET status = 'cancelled' WHERE id = $1`, id)
	require.NoError(t, err)
	require.NoError(t, s.ExpireTrip(ctx, id, 0))
	assert.Equal(t, "cancelled", status(t, pool, id))
}

// TestAlert_EndToEnd runs the real river worker: a trip saved after its
// alert time gets its alert straight away.
func TestAlert_EndToEnd(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	sender := &recordingSender{sent: make(chan bot.Message, 1)}
	worker, err := jobs.NewClient(s.Pool(), &jobs.Worker{Store: s, Sender: sender, Rechecker: unchanged{}, Clock: clock.Real{}, Log: quiet}, &jobs.PlanWorker{Store: s}, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	require.NoError(t, worker.Start(ctx))
	t.Cleanup(func() { _ = worker.Stop(context.Background()) })

	_, id := scheduleTrip(t, s, time.Now().Add(10*time.Minute)) // alert time 5 min ago
	select {
	case m := <-sender.sent:
		assert.Contains(t, m.Text, "⏰ <b>Leave by")
		assert.Contains(t, m.Text, "🚌 158")
	case <-time.After(15 * time.Second):
		t.Fatal("no alert sent")
	}
	require.Eventually(t, func() bool {
		return count(t, pool, `SELECT count(*) FROM trips WHERE id = $1 AND alert_sent_at IS NOT NULL`, id) == 1
	}, 5*time.Second, 50*time.Millisecond)
	require.Eventually(t, func() bool {
		return count(t, pool, `SELECT count(*) FROM river_job WHERE state = 'scheduled'`) == 1
	}, 5*time.Second, 50*time.Millisecond, "snoozed until the next recheck")
	assert.Equal(t, 1, count(t, pool, `SELECT count(*) FROM trip_checks WHERE trip_id = $1`, id))
}

type recordingSender struct {
	mu   sync.Mutex
	sent chan bot.Message
	n    int
}

func (r *recordingSender) Send(_ context.Context, chat int64, m bot.Message) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.n++
	r.sent <- m
	return r.n, nil
}

func (r *recordingSender) Edit(context.Context, int64, int, bot.Message) error { return nil }

func (r *recordingSender) RemoveButtons(context.Context, int64, int) error { return nil }

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestTripForRecheck_FromHomeAndPrefs(t *testing.T) {
	ctx := context.Background()
	s, _ := open(t)
	home := bartley
	u := bot.NewUser(5, 50)
	u.Home = &home
	u.Prefs.BusOn, u.Prefs.MaxWalkM, u.Prefs.FareType = false, 500, "student"
	require.NoError(t, s.SaveUser(ctx, u))
	latest := time.Now().Add(time.Hour)
	id, err := s.ScheduleTrip(ctx, 5, bot.Trip{
		From: bartley, To: oasis, ArriveBy: latest.Add(time.Hour),
		Plan: core.TripPlan{RouteKey: "MRT:NE:NE12>NE17", LatestDeparture: latest, FirstBoardAt: latest}, AlertAt: latest,
	})
	require.NoError(t, err)
	got, _, err := s.TripForRecheck(ctx, id)
	require.NoError(t, err)
	assert.True(t, got.FromHome, "the trip starts from the home's row")
	assert.Equal(t, u.Prefs, got.Prefs)

	id2, err := s.ScheduleTrip(ctx, 5, bot.Trip{
		From: oasis, To: bartley, ArriveBy: latest.Add(time.Hour),
		Plan: core.TripPlan{RouteKey: "MRT:NE:NE17>NE12", LatestDeparture: latest, FirstBoardAt: latest}, AlertAt: latest,
	})
	require.NoError(t, err)
	got, _, err = s.TripForRecheck(ctx, id2)
	require.NoError(t, err)
	assert.False(t, got.FromHome)
}

func TestUpdateTripPlanAndRecordCheck(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	latest := time.Now().In(clock.SGT).Add(time.Hour).Truncate(time.Second)
	_, id := scheduleTrip(t, s, latest)

	moved := core.TripPlan{
		RouteKey: "MRT:NE:NE12>NE17", LatestDeparture: latest.Add(-6 * time.Minute),
		FirstBoardAt: latest.Add(-3 * time.Minute), RailStations: []string{"NE12", "NE17"},
	}
	require.NoError(t, s.UpdateTripPlan(ctx, id, 0, moved, moved.LatestDeparture.Add(-15*time.Minute)))
	got, _, err := s.TripForRecheck(ctx, id)
	require.NoError(t, err)
	assert.Equal(t, moved, got.Plan, "a zero safe departure and boarding deadline are saved as none")
	assert.True(t, moved.LatestDeparture.Add(-15*time.Minute).Equal(got.Trip.AlertAt), "the stored alert time")

	require.NoError(t, s.RecordCheck(ctx, id, jobs.Check{At: latest.Add(-20 * time.Minute), Full: true, Live: false, Outcome: "rerouted", LatestDeparture: moved.LatestDeparture}))
	require.NoError(t, s.RecordCheck(ctx, id, jobs.Check{At: latest.Add(-15 * time.Minute), Live: true, Outcome: "unchanged", LatestDeparture: moved.LatestDeparture}))
	assert.Equal(t, 1, count(t, pool, `SELECT count(*) FROM trip_checks WHERE trip_id = $1 AND kind = 'full' AND outcome = 'rerouted' AND NOT live`, id))
	assert.Equal(t, 1, count(t, pool, `SELECT count(*) FROM trip_checks WHERE trip_id = $1 AND kind = 'cheap' AND live`, id))
}

// unchanged is a Rechecker that finds nothing new.
type unchanged struct{}

func (unchanged) Recheck(_ context.Context, in core.RecheckInput) core.RecheckResult {
	return core.RecheckResult{Outcome: core.Unchanged, Plan: in.Plan}
}

// What a recheck found for a plan since replaced is refused.
func TestRecheckOfAReplannedTrip(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	id, err := func() (int64, error) {
		require.NoError(t, s.SaveUser(ctx, bot.NewUser(5, 50)))
		return s.SavePlace(ctx, 5, "Work", oasis)
	}()
	require.NoError(t, err)
	work := oasis
	work.SavedID = id
	latest := time.Now().In(clock.SGT).Add(time.Hour).Truncate(time.Second)
	tripID, err := s.ScheduleTrip(ctx, 5, bot.Trip{
		From: bartley, To: work, ArriveBy: latest.Add(time.Hour),
		Plan: core.TripPlan{RouteKey: "BUS:158:62071>62139", LatestDeparture: latest, FirstBoardAt: latest}, AlertAt: latest,
	})
	require.NoError(t, err)
	loaded, _, err := s.TripForRecheck(ctx, tripID)
	require.NoError(t, err)

	mall := core.Place{Name: "TAMPINES MALL", LatLng: core.LatLng{Lat: 1.3525, Lng: 103.9447}}
	_, err = s.MovePlace(ctx, 5, id, mall, []bot.Trip{loaded.Trip})
	require.NoError(t, err)
	want, _, err := s.TripForRecheck(ctx, tripID)
	require.NoError(t, err)
	require.Equal(t, loaded.Version+1, want.Version)

	old, now := loaded.Version, time.Now()
	require.ErrorIs(t, s.UpdateTripPlan(ctx, tripID, old, core.TripPlan{RouteKey: "BUS:1:1>2"}, now), jobs.ErrTripReplanned)
	require.ErrorIs(t, s.MarkAlertSent(ctx, tripID, old, 1, now), jobs.ErrTripReplanned)
	require.ErrorIs(t, s.MarkLeaveNowSent(ctx, tripID, old, now), jobs.ErrTripReplanned)
	require.ErrorIs(t, s.MarkFallbackSent(ctx, tripID, old, now), jobs.ErrTripReplanned)
	require.ErrorIs(t, s.ExpireTrip(ctx, tripID, old), jobs.ErrTripReplanned)
	got, _, err := s.TripForRecheck(ctx, tripID)
	require.NoError(t, err)
	assert.Equal(t, want, got)

	require.NoError(t, s.ExpireTrip(ctx, tripID, want.Version))
	assert.Equal(t, "expired", status(t, pool, tripID))
}
