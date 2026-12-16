package core_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/core/coretest"
)

func TestLatestDeparture_BartleyOasis(t *testing.T) {
	r158, r146, rCC := bartleyOasis(t)
	r := coretest.NewRouter(r158, r146, rCC)
	pl := planner(r, at(t, "11:30"))

	res, err := pl.LatestDeparture(context.Background(), home, dest, at(t, "13:00"), core.DefaultPrefs())
	require.NoError(t, err)

	// The CC route walks 1,003 m and is dropped at the default 1,000 m.
	require.Equal(t, []string{r158.Key(), r146.Key()}, keys(res.Routes))
	require.Equal(t, at(t, "12:14:32"), res.Routes[0].Start)
	require.Equal(t, at(t, "12:57:14"), res.Routes[0].End)
	require.Equal(t, at(t, "12:07:54"), res.Routes[1].Start)
	require.Equal(t, at(t, "12:48:14"), res.Routes[1].End)

	// One arrive-by request, then one refine a minute after the latest
	// departure, which finds nothing later on time.
	require.Equal(t, []call{arriveByCall(at(t, "13:00")), departAtCall(at(t, "12:15:32"))}, calls(r))
	for _, q := range r.Calls() {
		require.True(t, q.Modes.All())
	}
}

func TestLatestDeparture_DesignExample(t *testing.T) {
	// Bus every 10 min from 07:00, 25 min ride, 5 min walk at each end.
	bus := coretest.Route{
		Legs:     []coretest.Leg{{Mode: core.LegBus, Service: "10", From: "A", To: "B", Ride: 25 * time.Minute}},
		First:    at(t, "07:00"),
		Every:    10 * time.Minute,
		WalkTo:   5 * time.Minute,
		WalkFrom: 5 * time.Minute,
		Walk:     400,
	}
	pl := planner(coretest.NewRouter(bus), at(t, "06:00"))

	res, err := pl.LatestDeparture(context.Background(), home, dest, at(t, "08:00"), core.DefaultPrefs())
	require.NoError(t, err)
	// Leave 07:25, catch the 07:30 bus, arrive 08:00.
	require.Len(t, res.Routes, 1)
	require.Equal(t, at(t, "07:25"), res.Routes[0].Start)
	require.Equal(t, at(t, "08:00"), res.Routes[0].End)
	require.Contains(t, departures(res.Pool), at(t, "07:15"), "the arrive-by answer's earlier runs are pooled too")
}

// The arrive-by answer leaves 158 out, so 146's 12:07:54 looks latest.
// Refining from 12:08:54 finds 158's 12:14:32 run, and refining again from
// 12:15:32 finds nothing later.
func departures(its []core.Itinerary) []time.Time {
	out := make([]time.Time, len(its))
	for i, it := range its {
		out[i] = it.Start
	}
	return out
}

func TestLatestDeparture_RefineFindsMissedRun(t *testing.T) {
	r158, r146, rCC := bartleyOasis(t)
	r := coretest.NewRouter(r158, r146, rCC)
	r.HideAt(r158.Key(), at(t, "13:00"))
	pl := planner(r, at(t, "11:30"))

	res, err := pl.LatestDeparture(context.Background(), home, dest, at(t, "13:00"), core.DefaultPrefs())
	require.NoError(t, err)
	require.Equal(t, r158.Key(), core.RouteKey(res.Routes[0]))
	require.Equal(t, at(t, "12:14:32"), res.Routes[0].Start)
	require.Equal(t, []call{
		arriveByCall(at(t, "13:00")), departAtCall(at(t, "12:08:54")), departAtCall(at(t, "12:15:32")),
	}, calls(r))
}

// If the refine's answer also leaves the run out, the search stays
// conservative: an earlier departure than possible, never a later one.
func TestLatestDeparture_ConservativeWhenRunMissed(t *testing.T) {
	r158, r146, rCC := bartleyOasis(t)
	r := coretest.NewRouter(r158, r146, rCC)
	r.HideAt(r158.Key(), at(t, "13:00"))
	r.HideAt(r158.Key(), at(t, "12:08:54"))
	pl := planner(r, at(t, "11:30"))

	res, err := pl.LatestDeparture(context.Background(), home, dest, at(t, "13:00"), core.DefaultPrefs())
	require.NoError(t, err)
	require.Equal(t, []string{r146.Key()}, keys(res.Routes))
	require.Equal(t, at(t, "12:07:54"), res.Routes[0].Start)
}

// Refining stops after maxRefines (3) extra requests even if each finds a
// later run. The arrive-by answer leaves out a bus that runs every minute,
// so the slower bus's 07:34 looks latest; refining reaches 07:37, short of
// the 07:40 that would also be on time.
func TestLatestDeparture_RefineIsCapped(t *testing.T) {
	everyMinute := coretest.Route{
		Legs:  []coretest.Leg{{Mode: core.LegBus, Service: "1", From: "A", To: "B", Ride: 20 * time.Minute}},
		First: at(t, "06:00"), Every: time.Minute, Walk: 100,
	}
	slower := coretest.Route{
		Legs:  []coretest.Leg{{Mode: core.LegBus, Service: "2", From: "C", To: "D", Ride: 26 * time.Minute}},
		First: at(t, "06:00"), Every: 2 * time.Minute, Walk: 100,
	}
	r := coretest.NewRouter(everyMinute, slower)
	r.HideAt(everyMinute.Key(), at(t, "08:00"))
	r.MaxPerCall = 1 // each answer moves on by one run
	pl := planner(r, at(t, "06:30"))

	res, err := pl.LatestDeparture(context.Background(), home, dest, at(t, "08:00"), core.DefaultPrefs())
	require.NoError(t, err)
	require.Equal(t, at(t, "07:37"), res.Routes[0].Start)
	require.Len(t, r.Calls(), 1+3)
}

// An arrive-by answer can hold runs that have already left; they are
// dropped. At 12:10, 146's 12:07:54 run is gone, so only 158 is offered.
func TestLatestDeparture_DropsRunsAlreadyGone(t *testing.T) {
	r158, r146, rCC := bartleyOasis(t)
	pl := planner(coretest.NewRouter(r158, r146, rCC), at(t, "12:10"))

	res, err := pl.LatestDeparture(context.Background(), home, dest, at(t, "13:00"), core.DefaultPrefs())
	require.NoError(t, err)
	require.Equal(t, []string{r158.Key()}, keys(res.Routes))
	for _, it := range res.Pool {
		require.False(t, it.Start.Before(at(t, "12:10")), "run leaving %s", it.Start)
	}
}

// When nothing in the arrive-by answer is on time and catchable, the search
// asks for runs leaving now, which gives the earliest arrival for 7a.
func TestLatestDeparture_NothingOnTimeAsksFromNow(t *testing.T) {
	r158, _, _ := bartleyOasis(t)
	r := coretest.NewRouter(r158)
	pl := planner(r, at(t, "12:30"))

	res, err := pl.LatestDeparture(context.Background(), home, dest, at(t, "13:00"), core.DefaultPrefs())
	require.NoError(t, err)
	require.Empty(t, res.Routes)
	require.Equal(t, []call{arriveByCall(at(t, "13:00")), departAtCall(at(t, "12:30"))}, calls(r))
	require.NotEmpty(t, res.Pool, "runs leaving from now")
}

func TestLatestDeparture_RefineFailureKeepsResult(t *testing.T) {
	r158, r146, rCC := bartleyOasis(t)
	r := coretest.NewRouter(r158, r146, rCC)
	r.FailAt(at(t, "12:15:32"))
	pl := planner(r, at(t, "11:30"))

	res, err := pl.LatestDeparture(context.Background(), home, dest, at(t, "13:00"), core.DefaultPrefs())
	require.NoError(t, err)
	require.Equal(t, at(t, "12:14:32"), res.Routes[0].Start)
}

func TestLatestDeparture_RoutingDown(t *testing.T) {
	r158, _, _ := bartleyOasis(t)
	r := coretest.NewRouter(r158)
	r.FailAll()
	pl := planner(r, at(t, "11:30"))

	_, err := pl.LatestDeparture(context.Background(), home, dest, at(t, "13:00"), core.DefaultPrefs())
	require.ErrorIs(t, err, core.ErrRoutingUnavailable)
	require.Len(t, r.Calls(), 1)
}

func TestLatestDeparture_Horizon(t *testing.T) {
	r158, _, _ := bartleyOasis(t)
	r := coretest.NewRouter(r158)
	pl := planner(r, at(t, "11:30"))
	ctx := context.Background()

	_, err := pl.LatestDeparture(ctx, home, dest, on(t, 18, "08:00"), core.DefaultPrefs())
	require.ErrorIs(t, err, core.ErrBeyondHorizon)
	_, err = pl.LatestDeparture(ctx, home, dest, at(t, "11:00"), core.DefaultPrefs())
	require.ErrorIs(t, err, core.ErrArrivalPassed)
	require.Empty(t, r.Calls(), "rejected before any routing call")

	_, err = pl.LatestDeparture(ctx, home, dest, on(t, 17, "23:50"), core.DefaultPrefs())
	require.NoError(t, err, "tomorrow is allowed")
}

func TestLatestDeparture_CancelledContext(t *testing.T) {
	r158, _, _ := bartleyOasis(t)
	pl := planner(coretest.NewRouter(r158), at(t, "11:30"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := pl.LatestDeparture(ctx, home, dest, at(t, "13:00"), core.DefaultPrefs())
	require.ErrorIs(t, err, context.Canceled)
}
