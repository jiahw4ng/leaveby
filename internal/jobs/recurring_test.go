package jobs_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/core/coretest"
	"github.com/jiahw4ng/leaveby/internal/jobs"
)

const seriesID = 3

type planHarness struct {
	t      *testing.T
	store  *fakeSeriesStore
	sender *fakeSender
	clock  *clock.Fake
	router *coretest.Router
	worker *jobs.PlanWorker
}

// newPlanHarness has a series arriving at 13:00 on Thursdays and Fridays, with
// Thu 17 Dec next, by a bus every 15 minutes that takes 40.
func newPlanHarness(t *testing.T, now time.Time) *planHarness {
	user := bot.NewUser(42, chatID)
	h := &planHarness{
		t: t,
		store: &fakeSeriesStore{series: &jobs.Series{
			User: user,
			RecurringTrip: bot.RecurringTrip{
				ID:     seriesID,
				From:   core.Place{Name: "Bartley", LatLng: core.LatLng{Lat: 1.342, Lng: 103.879}},
				To:     core.Place{Name: "Oasis", LatLng: core.LatLng{Lat: 1.402, Lng: 103.912}},
				Weekly: core.Weekly{Days: 0b0001100, Minute: 13 * 60},
				Next:   at(13, 0),
			},
		}},
		sender: &fakeSender{},
		clock:  clock.NewFake(now),
		router: coretest.NewRouter(coretest.Route{
			Legs:  []coretest.Leg{{Mode: core.LegBus, Service: "146", From: "62101", To: "65009", Ride: 30 * time.Minute, Dist: 9000}},
			First: at(6, 0), Every: 15 * time.Minute,
			WalkTo: 5 * time.Minute, WalkFrom: 5 * time.Minute, Walk: 300,
		}),
	}
	h.worker = &jobs.PlanWorker{
		Store: h.store, Sender: h.sender, Planner: core.Planner{Router: h.router, Clock: h.clock},
		Clock: h.clock, Log: slog.New(slog.DiscardHandler),
	}
	return h
}

func (h *planHarness) work(attempt int) error {
	h.t.Helper()
	return h.worker.Work(context.Background(), &river.Job[jobs.PlanRecurringArgs]{
		JobRow: &rivertype.JobRow{Attempt: attempt}, Args: jobs.NewPlanRecurring(seriesID, at(13, 0)),
	})
}

func (h *planHarness) requireAdvanced() {
	h.t.Helper()
	require.Equal(h.t, []time.Time{at(13, 0).AddDate(0, 0, 1)}, h.store.advanced, "on to Friday")
}

func TestPlanRecurring_SchedulesTheTrip(t *testing.T) {
	h := newPlanHarness(t, at(10, 45))
	require.NoError(t, h.work(1))
	require.Len(t, h.store.trips, 1)
	tr := h.store.trips[0]
	assert.Equal(t, int64(seriesID), tr.SeriesID)
	assert.True(t, at(13, 0).Equal(tr.ArriveBy))
	assert.True(t, at(12, 10).Equal(tr.Plan.LatestDeparture), "got %s", tr.Plan.LatestDeparture)
	assert.True(t, at(11, 55).Equal(tr.AlertAt))
	assert.Empty(t, h.sender.sent, "the alert comes later")
	h.requireAdvanced()
}

func TestPlanRecurring_WaitsUntilItIsTime(t *testing.T) {
	h := newPlanHarness(t, at(10, 0)) // planned at 10:45, 2 h 15 min ahead
	var s *rivertype.JobSnoozeError
	require.ErrorAs(t, h.work(1), &s)
	assert.Equal(t, 45*time.Minute, s.Duration)
	h.store.series.User.LeadMin = 60
	require.NoError(t, h.work(1), "due at once with a longer lead time")
	assert.Len(t, h.store.trips, 1)
}

func TestPlanRecurring_EndsWhenDeletedOrDone(t *testing.T) {
	h := newPlanHarness(t, at(10, 45))
	h.store.series.Next = at(13, 0).AddDate(0, 0, 1) // a retry after it advanced
	require.NoError(t, h.work(1))
	h.store.series = nil
	require.NoError(t, h.work(1))
	assert.Empty(t, h.store.trips)
	assert.Empty(t, h.store.advanced)
}

func TestPlanRecurring_TellsTheUserAndGoesOn(t *testing.T) {
	for name, tt := range map[string]struct {
		setUp func(*planHarness)
		want  string
	}{
		"no route":       {func(h *planHarness) { h.router.Routes = nil }, "No public transport arrives on time."},
		"routing down":   {func(h *planHarness) { h.router.FailAll() }, "I couldn't reach the routing service."},
		"too many trips": {func(h *planHarness) { h.store.scheduleErr = bot.ErrTooManyTrips }, "You already have 10 scheduled trips"},
		"same place":     {func(h *planHarness) { h.store.series.To = h.store.series.From }, "It starts and ends at the same place."},
	} {
		t.Run(name, func(t *testing.T) {
			h := newPlanHarness(t, at(10, 45))
			tt.setUp(h)
			require.NoError(t, h.work(4))
			require.Len(t, h.sender.sent, 1)
			text := h.sender.sent[0].msg.Text
			assert.Equal(t, int64(chatID), h.sender.sent[0].chat)
			assert.Contains(t, text, "I couldn't plan your recurring trip today (Thu 17 Dec)")
			assert.Contains(t, text, tt.want)
			assert.Contains(t, text, "the next one, tomorrow (Fri 18 Dec)")
			assert.Empty(t, h.store.trips)
			h.requireAdvanced()
		})
	}
}

func TestPlanRecurring_RetriesTheRouterFirst(t *testing.T) {
	h := newPlanHarness(t, at(10, 45))
	h.router.FailAll()
	require.ErrorIs(t, h.work(1), core.ErrRoutingUnavailable)
	assert.Empty(t, h.sender.sent)
	assert.Empty(t, h.store.advanced)
}

func TestPlanRecurring_FailedSendGoesOn(t *testing.T) {
	h := newPlanHarness(t, at(10, 45))
	h.router.Routes, h.sender.fail = nil, true
	require.NoError(t, h.work(1), "a user who blocked the bot")
	h.requireAdvanced()
}

func TestPlanRecurring_OutsideThePreferences(t *testing.T) {
	h := newPlanHarness(t, at(10, 45))
	h.store.series.User.Prefs.BusOn = false
	require.NoError(t, h.work(1))
	require.Len(t, h.store.trips, 1)
	require.Len(t, h.sender.sent, 1)
	assert.Contains(t, h.sender.sent[0].msg.Text, "Your recurring trip to <b>Oasis</b> from <b>Bartley</b> by 13:00 today (Thu 17 Dec) uses a route outside your /prefs")
	h.requireAdvanced()
}

func TestPlanRecurring_PlaceMovedMeanwhileStartsOver(t *testing.T) {
	h := newPlanHarness(t, at(10, 45))
	h.store.scheduleErr = jobs.ErrTripReplanned
	var s *rivertype.JobSnoozeError
	require.ErrorAs(t, h.work(1), &s)
	assert.Zero(t, s.Duration)
	assert.Empty(t, h.store.advanced)
}

func TestPlanRecurring_MissedArrivalIsSkipped(t *testing.T) {
	h := newPlanHarness(t, at(13, 0).AddDate(0, 0, 1)) // down until Friday's has passed too
	require.NoError(t, h.work(1))
	assert.Empty(t, h.store.trips)
	assert.Empty(t, h.sender.sent)
	assert.Equal(t, []time.Time{at(13, 0).AddDate(0, 0, 7)}, h.store.advanced)
}

func TestPlanRecurring_StoreFailureRetries(t *testing.T) {
	h := newPlanHarness(t, at(10, 45))
	h.store.scheduleErr = errors.New("database down")
	require.Error(t, h.work(9))
	assert.Empty(t, h.store.advanced)
}

type fakeSeriesStore struct {
	series      *jobs.Series
	trips       []bot.Trip
	advanced    []time.Time
	scheduleErr error
}

func (f *fakeSeriesStore) SeriesForPlanning(context.Context, int64) (jobs.Series, bool, error) {
	if f.series == nil {
		return jobs.Series{}, false, nil
	}
	return *f.series, true, nil
}

func (f *fakeSeriesStore) ScheduleTrip(_ context.Context, _ int64, t bot.Trip) (int64, error) {
	if f.scheduleErr != nil {
		return 0, f.scheduleErr
	}
	f.trips = append(f.trips, t)
	return int64(len(f.trips)), nil
}

func (f *fakeSeriesStore) AdvanceSeries(_ context.Context, _ int64, _, next time.Time, _ time.Duration) error {
	f.advanced = append(f.advanced, next)
	return nil
}
