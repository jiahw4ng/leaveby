package core_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/core/coretest"
)

func TestPlan_Found(t *testing.T) {
	r158, r146, rCC := bartleyOasis(t)
	res, err := planner(coretest.NewRouter(r158, r146, rCC), at(t, "11:30")).
		Plan(context.Background(), home, dest, at(t, "13:00"), core.DefaultPrefs())
	require.NoError(t, err)
	require.Equal(t, core.PlanFound, res.Kind)
	require.Len(t, res.Search.Routes, 2)
}

// Extension 7b: bus is off, only a bus route is on time.
func TestPlan_FiltersExclude(t *testing.T) {
	bus := coretest.Route{
		Legs:  []coretest.Leg{{Mode: core.LegBus, Service: "21", From: "A", To: "B", Ride: 20 * time.Minute}},
		First: at(t, "06:00"), Every: 10 * time.Minute, WalkTo: 5 * time.Minute, Walk: 400,
	}
	slowRail := coretest.Route{
		Legs:  []coretest.Leg{{Mode: core.LegMRT, Service: "NS", From: "NS1", To: "NS9", Ride: 90 * time.Minute}},
		First: at(t, "06:00"), Every: 5 * time.Minute, WalkTo: 5 * time.Minute, Walk: 400,
	}
	p := core.DefaultPrefs()
	p.BusOn = false

	res, err := planner(coretest.NewRouter(bus, slowRail), at(t, "07:20")).
		Plan(context.Background(), home, dest, at(t, "08:00"), p)
	require.NoError(t, err)
	require.Equal(t, core.PlanFiltersExclude, res.Kind)
	require.Equal(t, []string{bus.Key()}, keys(res.Search.Routes))
}

// Extension 7a: nothing arrives on time, even with all modes on.
func TestPlan_NoRoute(t *testing.T) {
	slowBus := coretest.Route{
		Legs:  []coretest.Leg{{Mode: core.LegBus, Service: "21", From: "A", To: "B", Ride: 50 * time.Minute}},
		First: at(t, "06:00"), Every: 10 * time.Minute, WalkTo: 5 * time.Minute, Walk: 400,
	}
	slowRail := coretest.Route{
		Legs:  []coretest.Leg{{Mode: core.LegMRT, Service: "NS", From: "NS1", To: "NS9", Ride: 70 * time.Minute}},
		First: at(t, "06:00"), Every: 5 * time.Minute, WalkTo: 5 * time.Minute, Walk: 400,
	}

	t.Run("all modes on", func(t *testing.T) {
		r := coretest.NewRouter(slowBus, slowRail)
		res, err := planner(r, at(t, "07:30")).Plan(context.Background(), home, dest, at(t, "08:00"), core.DefaultPrefs())
		require.NoError(t, err)
		require.Equal(t, core.PlanNoRoute, res.Kind)
		require.True(t, res.HasEarliest)
		// Leave 07:35, board the 07:40 bus, arrive 08:30.
		require.Equal(t, at(t, "08:30"), res.Earliest.End)
		// Every on-time run has left, so the search also asks for runs
		// leaving now: that is where the earliest arrival comes from.
		require.Equal(t, []call{arriveByCall(at(t, "08:00")), departAtCall(at(t, "07:30"))}, calls(r))
	})

	t.Run("a mode off", func(t *testing.T) {
		p := core.DefaultPrefs()
		p.BusOn = false
		r := coretest.NewRouter(slowBus, slowRail)
		res, err := planner(r, at(t, "07:30")).Plan(context.Background(), home, dest, at(t, "08:00"), p)
		require.NoError(t, err)
		require.Equal(t, core.PlanNoRoute, res.Kind)
		require.Equal(t, at(t, "08:30"), res.Earliest.End, "earliest across both searches: the bus")
		require.True(t, r.Calls()[len(r.Calls())-1].Modes.All(), "searched again with all modes")
	})
}

func TestPlan_RoutingDown(t *testing.T) {
	r158, _, _ := bartleyOasis(t)
	r := coretest.NewRouter(r158)
	r.FailAll()
	_, err := planner(r, at(t, "11:30")).Plan(context.Background(), home, dest, at(t, "13:00"), core.DefaultPrefs())
	require.ErrorIs(t, err, core.ErrRoutingUnavailable)
}

func TestSafeDeparture(t *testing.T) {
	r158, r146, rCC := bartleyOasis(t)
	ctx := context.Background()
	search := func(t *testing.T) (*coretest.Router, core.Planner, core.SearchResult) {
		r := coretest.NewRouter(r158, r146, rCC)
		pl := planner(r, at(t, "11:30"))
		res, err := pl.LatestDeparture(ctx, home, dest, at(t, "13:00"), core.DefaultPrefs())
		require.NoError(t, err)
		r.Reset()
		return r, pl, res
	}

	t.Run("from the pool", func(t *testing.T) {
		r, pl, res := search(t)
		// Buffer 10: arrive by 12:50. 158's 12:14:32 run arrives 12:57:14;
		// its 12:01:32 run (arriving 12:44:14) is already in the pool.
		it, ok, err := pl.SafeDeparture(ctx, res, r158.Key(), home, dest, core.DefaultPrefs())
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, at(t, "12:01:32"), it.Start)
		require.Empty(t, r.Calls(), "no new search")
	})

	t.Run("by searching again", func(t *testing.T) {
		r, pl, res := search(t)
		p := core.DefaultPrefs()
		p.BufferMin = 25 // arrive by 12:35; 146's 11:43:54 run is not in the pool
		it, ok, err := pl.SafeDeparture(ctx, res, r146.Key(), home, dest, p)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, at(t, "11:43:54"), it.Start)
		require.Equal(t, at(t, "12:24:14"), it.End)
		require.Equal(t, []call{arriveByCall(at(t, "12:35"))}, calls(r), "one request, no refine")
	})

	t.Run("routing down", func(t *testing.T) {
		r, pl, res := search(t)
		r.FailAll()
		p := core.DefaultPrefs()
		p.BufferMin = 25
		_, _, err := pl.SafeDeparture(ctx, res, r146.Key(), home, dest, p)
		require.ErrorIs(t, err, core.ErrRoutingUnavailable)
	})

	t.Run("chosen route absent falls back to leave latest", func(t *testing.T) {
		_, pl, res := search(t)
		it, ok, err := pl.SafeDeparture(ctx, res, "BUS:999:1>2", home, dest, core.DefaultPrefs())
		require.NoError(t, err)
		require.True(t, ok)
		// Arriving by 12:50, 146's 12:07:54 run leaves later than 158's 12:01:32.
		require.Equal(t, r146.Key(), core.RouteKey(it))
		require.Equal(t, at(t, "12:07:54"), it.Start)
	})

	t.Run("buffered arrival already passed", func(t *testing.T) {
		pl := planner(coretest.NewRouter(r158), at(t, "12:55"))
		_, ok, err := pl.SafeDeparture(ctx, core.SearchResult{ArriveBy: at(t, "13:00")}, r158.Key(), home, dest, core.DefaultPrefs())
		require.NoError(t, err)
		require.False(t, ok)
	})
}

func TestFallback(t *testing.T) {
	r158, r146, rCC := bartleyOasis(t)
	ctx := context.Background()

	t.Run("next option and minutes late", func(t *testing.T) {
		pl := planner(coretest.NewRouter(r158, r146, rCC), at(t, "11:30"))
		got, err := pl.Fallback(ctx, core.SearchResult{}, home, dest, core.MissedDepartAt(at(t, "12:14:32")), at(t, "13:00"), core.DefaultPrefs())
		require.NoError(t, err)
		require.True(t, got.Found)
		// 146 leaving 12:19:54 arrives 13:00:14; 158's next run arrives 13:10:14;
		// the CC route walks too far.
		require.Equal(t, r146.Key(), core.RouteKey(got.Itinerary))
		require.Equal(t, 14*time.Second, got.Late)
	})

	t.Run("services ended for the night", func(t *testing.T) {
		last := r158
		last.Last = on(t, 16, "23:30")
		walk := coretest.Route{WalkTo: 83 * time.Minute, Walk: 6900} // the only answer at 2 AM
		pl := planner(coretest.NewRouter(last, walk), on(t, 17, "01:00"))
		got, err := pl.Fallback(ctx, core.SearchResult{}, home, dest, on(t, 17, "01:30"), on(t, 17, "02:00"), core.DefaultPrefs())
		require.NoError(t, err)
		require.False(t, got.Found, "only ride-hailing remains")
	})

	t.Run("leave-latest route reuses the refine's answer", func(t *testing.T) {
		r := coretest.NewRouter(r158, r146, rCC)
		pl := planner(r, at(t, "11:30"))
		s, err := pl.LatestDeparture(ctx, home, dest, at(t, "13:00"), core.DefaultPrefs())
		require.NoError(t, err)
		latest := s.Routes[0]
		require.Equal(t, at(t, "12:14:32"), latest.Start)
		searched := len(r.Calls())

		got, err := pl.Fallback(ctx, s, home, dest, core.MissedDepartAt(latest.Start), s.ArriveBy, core.DefaultPrefs())
		require.NoError(t, err)
		require.Len(t, r.Calls(), searched, "the refine already asked about 12:15:32")
		require.Equal(t, r146.Key(), core.RouteKey(got.Itinerary), "same answer as asking again")
		require.Equal(t, 14*time.Second, got.Late)
	})

	t.Run("another route asks the router", func(t *testing.T) {
		r := coretest.NewRouter(r158, r146, rCC)
		pl := planner(r, at(t, "11:30"))
		s, err := pl.LatestDeparture(ctx, home, dest, at(t, "13:00"), core.DefaultPrefs())
		require.NoError(t, err)
		searched := len(r.Calls())

		_, err = pl.Fallback(ctx, s, home, dest, core.MissedDepartAt(at(t, "12:07:54")), s.ArriveBy, core.DefaultPrefs())
		require.NoError(t, err)
		require.Equal(t, []call{departAtCall(at(t, "12:08:54"))}, calls(r)[searched:])
	})

	t.Run("reused answer drops runs that left since", func(t *testing.T) {
		r := coretest.NewRouter(r158, r146, rCC)
		clk := clock.NewFake(at(t, "11:30"))
		pl := core.Planner{Router: r, Clock: clk}
		s, err := pl.LatestDeparture(ctx, home, dest, at(t, "13:00"), core.DefaultPrefs())
		require.NoError(t, err)

		clk.Set(at(t, "12:20"))
		got, err := pl.Fallback(ctx, s, home, dest, core.MissedDepartAt(at(t, "12:14:32")), s.ArriveBy, core.DefaultPrefs())
		require.NoError(t, err)
		require.True(t, got.Found)
		require.False(t, got.Itinerary.Start.Before(at(t, "12:20")), "146 at 12:19:54 has left")
	})

	t.Run("routing down", func(t *testing.T) {
		r := coretest.NewRouter(r158)
		r.FailAll()
		_, err := planner(r, at(t, "11:30")).Fallback(ctx, core.SearchResult{}, home, dest, at(t, "12:15"), at(t, "13:00"), core.DefaultPrefs())
		require.ErrorIs(t, err, core.ErrRoutingUnavailable)
	})
}

// longTrip is shaped like NUS to Aviation Park: about 2 hours by bus, EW line
// and bus, walking 1,466 m in all, so over the default 1,000 m limit. Buses
// board every 15 min from 06:02, so the last run arriving by 13:00 boards
// 10:47 and leaves home 10:40.
func longTrip(t *testing.T) coretest.Route {
	return coretest.Route{
		Legs: []coretest.Leg{
			{Mode: core.LegBus, Service: "95", From: "16009", To: "11361", Ride: 30 * time.Minute},
			{Mode: core.LegMRT, Service: "EW", From: "EW21", To: "EW4", Ride: 50 * time.Minute},
			{Mode: core.LegBus, Service: "35", From: "96041", To: "97231", Ride: 20 * time.Minute},
		},
		First: at(t, "06:02"), Every: 15 * time.Minute,
		WalkTo: 7 * time.Minute, WalkFrom: 10 * time.Minute, Transfer: 5 * time.Minute,
		Walk: 1466,
	}
}

func TestPlan_WalkExceeds(t *testing.T) {
	trip := longTrip(t)
	r := coretest.NewRouter(trip)
	pl := planner(r, at(t, "09:00"))

	res, err := pl.Plan(context.Background(), home, dest, at(t, "13:00"), core.DefaultPrefs())
	require.NoError(t, err)
	require.Equal(t, core.PlanWalkExceeds, res.Kind)
	require.Equal(t, []string{trip.Key()}, keys(res.Search.Routes))
	require.Equal(t, at(t, "10:40"), res.Search.Routes[0].Start)
	require.Equal(t, 1466, res.Prefs.MaxWalkM, "limit raised to cover the offered route")
	require.True(t, res.Prefs.AllModesOn())

	// The over-walk run is refined (from 10:41); no second search, as all
	// modes are on.
	require.Equal(t, []call{arriveByCall(at(t, "13:00")), departAtCall(at(t, "10:41"))}, calls(r))
}

func TestPlan_WalkExceeds_SafeDepartureUsesRelaxedPrefs(t *testing.T) {
	trip := longTrip(t)
	r := coretest.NewRouter(trip)
	r.MaxPerCall = 1 // keep earlier runs out of the pool, so safe departure searches again
	pl := planner(r, at(t, "09:00"))
	ctx := context.Background()

	res, err := pl.Plan(ctx, home, dest, at(t, "13:00"), core.DefaultPrefs())
	require.NoError(t, err)

	// Buffer 15: arrive by 12:45, so board 10:32 and leave 10:25 (the 10:40
	// run arrives 12:47). That run is not in the pool, so this searches
	// again, which only works with the raised walk limit.
	relaxed := res.Prefs
	relaxed.BufferMin = 15
	safe, ok, err := pl.SafeDeparture(ctx, res.Search, trip.Key(), home, dest, relaxed)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, at(t, "10:25"), safe.Start)

	own := core.DefaultPrefs()
	own.BufferMin = 15
	_, ok, err = pl.SafeDeparture(ctx, res.Search, trip.Key(), home, dest, own)
	require.NoError(t, err)
	require.False(t, ok, "with the user's own limit the re-search finds nothing")
}

// A mode had to be turned on as well as the walk limit raised (step 4).
func TestPlan_WalkExceeds_WithModeOff(t *testing.T) {
	trip := longTrip(t) // uses bus
	p := core.DefaultPrefs()
	p.BusOn = false

	res, err := planner(coretest.NewRouter(trip), at(t, "09:00")).Plan(context.Background(), home, dest, at(t, "13:00"), p)
	require.NoError(t, err)
	require.Equal(t, core.PlanWalkExceeds, res.Kind)
	require.True(t, res.Prefs.BusOn, "bus turned on")
	require.Equal(t, 1466, res.Prefs.MaxWalkM)
}

// Turning a mode on (7b) is tried before raising the walk limit.
func TestPlan_ModesRelaxedBeforeWalk(t *testing.T) {
	shortWalkBus := coretest.Route{
		Legs:  []coretest.Leg{{Mode: core.LegBus, Service: "21", From: "A", To: "B", Ride: 20 * time.Minute}},
		First: at(t, "06:00"), Every: 10 * time.Minute, WalkTo: 5 * time.Minute, Walk: 400,
	}
	longWalkRail := coretest.Route{
		Legs:  []coretest.Leg{{Mode: core.LegMRT, Service: "NS", From: "NS1", To: "NS9", Ride: 20 * time.Minute}},
		First: at(t, "06:00"), Every: 5 * time.Minute, WalkTo: 15 * time.Minute, Walk: 1400,
	}
	p := core.DefaultPrefs()
	p.BusOn = false

	res, err := planner(coretest.NewRouter(shortWalkBus, longWalkRail), at(t, "07:00")).
		Plan(context.Background(), home, dest, at(t, "08:00"), p)
	require.NoError(t, err)
	require.Equal(t, core.PlanFiltersExclude, res.Kind)
	require.Equal(t, []string{shortWalkBus.Key()}, keys(res.Search.Routes), "the over-walk rail route is not offered")
	require.Equal(t, 1000, res.Prefs.MaxWalkM, "walk limit untouched")
}

// A long walk-only route is never offered as public transport.
func TestPlan_WalkOnlyNeverOffered(t *testing.T) {
	walk := coretest.Route{WalkTo: 83 * time.Minute, Walk: 6900}
	res, err := planner(coretest.NewRouter(walk), on(t, 17, "01:00")).
		Plan(context.Background(), home, dest, on(t, 17, "03:00"), core.DefaultPrefs())
	require.NoError(t, err)
	require.Equal(t, core.PlanNoRoute, res.Kind)
	require.False(t, res.HasEarliest)
}

// 7a's earliest arrival counts over-walk routes: they are still the soonest
// way there by public transport.
func TestPlan_NoRoute_EarliestIncludesOverWalk(t *testing.T) {
	trip := longTrip(t)
	res, err := planner(coretest.NewRouter(trip), at(t, "12:00")).
		Plan(context.Background(), home, dest, at(t, "13:00"), core.DefaultPrefs())
	require.NoError(t, err)
	require.Equal(t, core.PlanNoRoute, res.Kind)
	require.True(t, res.HasEarliest)
	require.Equal(t, 1466.0, res.Earliest.WalkDistance)
	require.True(t, res.Earliest.End.After(at(t, "13:00")))
}
