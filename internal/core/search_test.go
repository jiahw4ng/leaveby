package core_test

import (
	"context"
	"testing"
	"time"

	"github.com/samber/lo"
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

	// Probe at 12:00. D is 146's 40:20 (CC's 39:54 does not count, it fails
	// the filters), so requests go at 13:00 - 40:20 - 20:00 = 11:59:40 and
	// 7, 14 and 21 minutes later. Then one refine at 12:15:32, a minute after
	// the latest departure, finds nothing later on time. 6 requests in all.
	require.Equal(t, []time.Time{
		at(t, "11:59:40"), at(t, "12:00"), at(t, "12:06:40"), at(t, "12:13:40"), at(t, "12:15:32"), at(t, "12:20:40"),
	}, departAts(r.Calls()))
	for _, c := range r.Calls() {
		require.Equal(t, core.ModeTransit, c.Mode)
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
}

func TestLatestDeparture_RouteMissingFromOneCall(t *testing.T) {
	r158, r146, rCC := bartleyOasis(t)
	r := coretest.NewRouter(r158, r146, rCC)
	r.HideAt(r158.Key(), at(t, "12:06:40"))
	pl := planner(r, at(t, "11:30"))

	res, err := pl.LatestDeparture(context.Background(), home, dest, at(t, "13:00"), core.DefaultPrefs())
	require.NoError(t, err)
	require.Equal(t, at(t, "12:14:32"), res.Routes[0].Start, "found again by the 12:13:40 request")
}

// OneMap leaves 158's 12:14:32 run out of every window answer. The search
// alone would report its 12:01:32 run, and 146's 12:07:54 as the latest
// departure; refining from 12:08:54 finds the 12:14:32 run.
func TestLatestDeparture_RefineFindsMissedRun(t *testing.T) {
	r158, r146, rCC := bartleyOasis(t)
	r := coretest.NewRouter(r158, r146, rCC)
	r.HideAt(r158.Key(), at(t, "12:06:40"))
	r.HideAt(r158.Key(), at(t, "12:13:40"))
	pl := planner(r, at(t, "11:30"))

	res, err := pl.LatestDeparture(context.Background(), home, dest, at(t, "13:00"), core.DefaultPrefs())
	require.NoError(t, err)
	require.Equal(t, r158.Key(), core.RouteKey(res.Routes[0]))
	require.Equal(t, at(t, "12:14:32"), res.Routes[0].Start)
	require.Contains(t, departAts(r.Calls()), at(t, "12:08:54"), "refined from 146's 12:07:54")
	require.Contains(t, departAts(r.Calls()), at(t, "12:15:32"), "and again from 158's 12:14:32")
}

// If OneMap also leaves the run out of the refine's answer, the search stays
// conservative: an earlier departure than possible, never a later one.
func TestLatestDeparture_ConservativeWhenRunMissed(t *testing.T) {
	r158, r146, rCC := bartleyOasis(t)
	r := coretest.NewRouter(r158, r146, rCC)
	for _, hm := range []string{"12:06:40", "12:13:40", "12:08:54"} {
		r.HideAt(r158.Key(), at(t, hm))
	}
	pl := planner(r, at(t, "11:30"))

	res, err := pl.LatestDeparture(context.Background(), home, dest, at(t, "13:00"), core.DefaultPrefs())
	require.NoError(t, err)
	got, ok := lo.Find(res.Routes, func(it core.Itinerary) bool { return core.RouteKey(it) == r158.Key() })
	require.True(t, ok)
	require.Equal(t, at(t, "12:01:32"), got.Start)
}

// Refining stops after maxRefines (3) extra requests even if each finds a
// later run. A bus every minute, with the window's answers ending at 07:34:
// refining reaches 07:37, short of the 07:40 that would also be on time.
func TestLatestDeparture_RefineIsCapped(t *testing.T) {
	bus := coretest.Route{
		Legs:  []coretest.Leg{{Mode: core.LegBus, Service: "1", From: "A", To: "B", Ride: 20 * time.Minute}},
		First: at(t, "06:00"), Every: time.Minute, Walk: 100,
	}
	r := coretest.NewRouter(bus)
	pl := planner(r, at(t, "06:30"))

	res, err := pl.LatestDeparture(context.Background(), home, dest, at(t, "08:00"), core.DefaultPrefs())
	require.NoError(t, err)
	require.Equal(t, at(t, "07:37"), res.Routes[0].Start)
	require.Len(t, r.Calls(), 5+3)
}

func TestLatestDeparture_PastTimesMoveToNow(t *testing.T) {
	r158, r146, rCC := bartleyOasis(t)
	r := coretest.NewRouter(r158, r146, rCC)
	pl := planner(r, at(t, "12:05"))

	res, err := pl.LatestDeparture(context.Background(), home, dest, at(t, "13:00"), core.DefaultPrefs())
	require.NoError(t, err)
	// Probe 12:00 and the 11:59:40 request both move to 12:05; the duplicate is dropped.
	require.Equal(t, []time.Time{
		at(t, "12:05"), at(t, "12:06:40"), at(t, "12:13:40"), at(t, "12:15:32"), at(t, "12:20:40"),
	}, departAts(r.Calls()))
	require.Equal(t, at(t, "12:14:32"), res.Routes[0].Start)
}

func TestLatestDeparture_PartialFailure(t *testing.T) {
	r158, r146, rCC := bartleyOasis(t)
	r := coretest.NewRouter(r158, r146, rCC)
	r.FailAt(at(t, "12:06:40")) // one of the four
	pl := planner(r, at(t, "11:30"))

	res, err := pl.LatestDeparture(context.Background(), home, dest, at(t, "13:00"), core.DefaultPrefs())
	require.NoError(t, err)
	require.Equal(t, at(t, "12:14:32"), res.Routes[0].Start, "found by the 12:13:40 request")
}

// A failed probe leaves D at 60 minutes, so the window's requests go at
// 11:40-12:01 and miss 158's 12:14:32 run. Refining from the latest
// departure they found (146 at 12:07:54) recovers it.
func TestLatestDeparture_ProbeFails(t *testing.T) {
	r158, r146, rCC := bartleyOasis(t)
	r := coretest.NewRouter(r158, r146, rCC)
	r.FailAt(at(t, "12:00"))
	pl := planner(r, at(t, "11:30"))

	res, err := pl.LatestDeparture(context.Background(), home, dest, at(t, "13:00"), core.DefaultPrefs())
	require.NoError(t, err)
	require.Equal(t, []time.Time{
		at(t, "11:40"), at(t, "11:47"), at(t, "11:54"), at(t, "12:00"), at(t, "12:01"), // probe and window
		at(t, "12:08:54"), at(t, "12:15:32"), // refines
	}, departAts(r.Calls()))
	require.Equal(t, []string{r158.Key(), r146.Key()}, keys(res.Routes))
	require.Equal(t, at(t, "12:14:32"), res.Routes[0].Start)
	require.Equal(t, at(t, "12:07:54"), res.Routes[1].Start)
}

func TestLatestDeparture_AllRequestsFail(t *testing.T) {
	r158, _, _ := bartleyOasis(t)
	r := coretest.NewRouter(r158)
	r.FailAll()
	pl := planner(r, at(t, "11:30"))

	_, err := pl.LatestDeparture(context.Background(), home, dest, at(t, "13:00"), core.DefaultPrefs())
	require.ErrorIs(t, err, core.ErrRoutingUnavailable)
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
