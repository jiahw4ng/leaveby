package store_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/core/coretest"
	"github.com/jiahw4ng/leaveby/internal/jobs"
	"github.com/jiahw4ng/leaveby/internal/store"
)

// saveSeries saves a user living at Bartley, with Work at Oasis and a trip
// there every day, arriving next at next.
func saveSeries(t *testing.T, s *store.Store, next time.Time) (r bot.RecurringTrip, workID int64) {
	t.Helper()
	ctx := context.Background()
	u := bot.NewUser(5, 50)
	home := bartley
	u.Home = &home
	require.NoError(t, s.SaveUser(ctx, u))
	workID, err := s.SavePlace(ctx, 5, "Work", oasis)
	require.NoError(t, err)
	work := oasis
	work.SavedID = workID
	r = bot.RecurringTrip{
		From: home, To: work, Next: next,
		Weekly: core.Weekly{Days: core.EveryDay, Minute: next.Hour()*60 + next.Minute()},
	}
	r.ID, err = s.SaveRecurringTrip(ctx, 5, r)
	require.NoError(t, err)
	r.To = oasis // read back without the saved place's ID
	return r, workID
}

func minuteFromNow(d time.Duration) time.Time {
	return time.Now().In(clock.SGT).Add(d).Truncate(time.Minute)
}

func seriesTrip(r bot.RecurringTrip) bot.Trip {
	leave := r.Next.Add(-40 * time.Minute)
	return bot.Trip{
		SeriesID: r.ID, From: r.From, To: r.To, ArriveBy: r.Next,
		Plan:    core.TripPlan{RouteKey: "BUS:158:62071>62139", LatestDeparture: leave, FirstBoardAt: leave},
		AlertAt: leave.Add(-15 * time.Minute),
	}
}

const planJobs = `SELECT count(*) FROM river_job WHERE kind = 'plan_recurring'`

func TestSaveRecurringTrip(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	next := minuteFromNow(24 * time.Hour)
	r, _ := saveSeries(t, s, next)
	all, err := s.RecurringTrips(ctx, 5)
	require.NoError(t, err)
	assert.Equal(t, []bot.RecurringTrip{r}, all)
	assert.Equal(t, 2, count(t, pool, `SELECT count(*) FROM places`), "it points at home and Work")

	var at time.Time
	require.NoError(t, pool.QueryRow(ctx, `SELECT scheduled_at FROM river_job WHERE kind = 'plan_recurring'`).Scan(&at))
	assert.True(t, next.Add(-135*time.Minute).Equal(at), "2 h and the lead time before")

	_, err = s.SaveRecurringTrip(ctx, 5, bot.RecurringTrip{From: oasis, To: oasis, Next: next, Weekly: r.Weekly})
	require.ErrorIs(t, err, bot.ErrSamePlace)
	for range bot.MaxRecurringTrips - 1 {
		_, err = s.SaveRecurringTrip(ctx, 5, r)
		require.NoError(t, err)
	}
	_, err = s.SaveRecurringTrip(ctx, 5, r)
	require.ErrorIs(t, err, bot.ErrTooManyRecurring)
}

func TestSeriesTrip_OncePerArrival(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	r, workID := saveSeries(t, s, minuteFromNow(3*time.Hour))
	id, err := s.ScheduleTrip(ctx, 5, seriesTrip(r))
	require.NoError(t, err)
	got, _, err := s.Trip(ctx, 5, id)
	require.NoError(t, err)
	assert.Equal(t, r.ID, got.SeriesID)
	assert.Equal(t, 2, count(t, pool, `SELECT count(*) FROM places`), "the trip points at the same places")

	again, err := s.ScheduleTrip(ctx, 5, seriesTrip(r))
	require.NoError(t, err)
	assert.Equal(t, id, again)
	_, err = s.CancelTrip(ctx, 5, id)
	require.NoError(t, err)
	again, err = s.ScheduleTrip(ctx, 5, seriesTrip(r))
	require.NoError(t, err)
	assert.Equal(t, id, again, "a retry does not bring back a cancelled trip")
	assert.Equal(t, 1, count(t, pool, `SELECT count(*) FROM trips`))

	// Planned from a place that has moved since.
	mall := core.Place{Name: "TAMPINES MALL", LatLng: core.LatLng{Lat: 1.3525, Lng: 103.9447}}
	_, err = s.MovePlace(ctx, 5, workID, mall, nil)
	require.NoError(t, err)
	next := r
	next.Next = r.Next.AddDate(0, 0, 1)
	_, err = s.ScheduleTrip(ctx, 5, seriesTrip(next))
	require.ErrorIs(t, err, jobs.ErrTripReplanned)
	series, ok, err := s.SeriesForPlanning(ctx, r.ID)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, mall, series.To, "it follows the place")
	assert.Equal(t, int64(5), series.User.TelegramID)
}

func TestAdvanceSeries(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	r, _ := saveSeries(t, s, minuteFromNow(24*time.Hour))
	next := r.Next.AddDate(0, 0, 1)
	for range 2 { // a retry changes nothing
		require.NoError(t, s.AdvanceSeries(ctx, r.ID, r.Next, next, 15*time.Minute))
		all, err := s.RecurringTrips(ctx, 5)
		require.NoError(t, err)
		assert.True(t, next.Equal(all[0].Next))
		assert.Equal(t, 2, count(t, pool, planJobs))
	}
}

func TestSaveUser_LeadTimeMovesPlanJobs(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	saveSeries(t, s, minuteFromNow(3*time.Hour))
	require.Equal(t, 1, count(t, pool, planJobs+` AND state = 'scheduled'`))
	u, _, err := s.User(ctx, 5)
	require.NoError(t, err)
	u.LeadMin = 90
	require.NoError(t, s.SaveUser(ctx, u))
	assert.Equal(t, 1, count(t, pool, planJobs), "the same job")
	assert.Equal(t, 1, count(t, pool, planJobs+` AND state = 'available' AND scheduled_at <= now()`), "runs at once")
}

func TestDeleteRecurringTrip(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	r, workID := saveSeries(t, s, minuteFromNow(3*time.Hour))
	id, err := s.ScheduleTrip(ctx, 5, seriesTrip(r))
	require.NoError(t, err)
	require.NoError(t, s.SaveUser(ctx, bot.NewUser(6, 60)))

	inUse, err := s.DeletePlace(ctx, 5, workID, time.Now())
	require.NoError(t, err)
	assert.Len(t, inUse.Trips, 1)
	assert.Equal(t, []bot.RecurringTrip{r}, inUse.Series)

	ok, err := s.DeleteRecurringTrip(ctx, 6, r.ID)
	require.NoError(t, err)
	assert.False(t, ok, "another user's")
	assert.Equal(t, "scheduled", status(t, pool, id))
	ok, err = s.DeleteRecurringTrip(ctx, 5, r.ID)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "cancelled", status(t, pool, id))
	_, ok, err = s.SeriesForPlanning(ctx, r.ID)
	require.NoError(t, err)
	assert.False(t, ok, "so its job ends")
	_, err = s.ScheduleTrip(ctx, 5, seriesTrip(r))
	require.ErrorIs(t, err, jobs.ErrTripReplanned, "deleted while being planned")

	inUse, err = s.DeletePlace(ctx, 5, workID, time.Now())
	require.NoError(t, err)
	assert.False(t, inUse.Any())
}

// TestRecurring_EndToEnd runs the real river workers: a recurring trip due to
// be planned gets its trip, and the job for the next day.
func TestRecurring_EndToEnd(t *testing.T) {
	ctx := context.Background()
	s, pool := open(t)
	router := coretest.NewRouter(coretest.Route{
		Legs:  []coretest.Leg{{Mode: core.LegBus, Service: "146", From: "62101", To: "65009", Ride: 30 * time.Minute, Dist: 9000}},
		First: minuteFromNow(-time.Hour), Every: 5 * time.Minute,
		WalkTo: 5 * time.Minute, WalkFrom: 5 * time.Minute, Walk: 300,
	})
	sender := &recordingSender{sent: make(chan bot.Message, 4)}
	worker, err := jobs.NewClient(s.Pool(),
		&jobs.Worker{Store: s, Sender: sender, Rechecker: unchanged{}, Clock: clock.Real{}, Log: quiet},
		&jobs.PlanWorker{Store: s, Sender: sender, Planner: core.Planner{Router: router, Clock: clock.Real{}}, Clock: clock.Real{}, Log: quiet},
		slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	require.NoError(t, worker.Start(ctx))
	t.Cleanup(func() { _ = worker.Stop(context.Background()) })

	r, _ := saveSeries(t, s, minuteFromNow(2*time.Hour))
	require.Eventually(t, func() bool {
		all, err := s.RecurringTrips(ctx, 5)
		return err == nil && all[0].Next.Equal(r.Next.AddDate(0, 0, 1))
	}, 15*time.Second, 50*time.Millisecond, "on to tomorrow")
	trips, err := s.UpcomingTrips(ctx, 5, time.Now())
	require.NoError(t, err)
	require.Len(t, trips, 1)
	assert.Equal(t, r.ID, trips[0].SeriesID)
	assert.True(t, r.Next.Equal(trips[0].ArriveBy))
	assert.Equal(t, 1, count(t, pool, `SELECT count(*) FROM river_job WHERE kind = 'recheck_trip'`))
	assert.Equal(t, 1, count(t, pool, planJobs+` AND state = 'scheduled'`))
	assert.Empty(t, sender.sent)
}
