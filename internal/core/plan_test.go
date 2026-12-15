package core_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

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
		Legs:  []coretest.Leg{{Mode: core.LegSubway, Service: "NS", From: "NS1", To: "NS9", Ride: 90 * time.Minute}},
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
		Legs:  []coretest.Leg{{Mode: core.LegSubway, Service: "NS", From: "NS1", To: "NS9", Ride: 70 * time.Minute}},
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
		require.Len(t, r.Calls(), 1, "every request time is in the past, so all move to now and collapse into the probe")
	})

	t.Run("a mode off", func(t *testing.T) {
		p := core.DefaultPrefs()
		p.BusOn = false
		r := coretest.NewRouter(slowBus, slowRail)
		res, err := planner(r, at(t, "07:30")).Plan(context.Background(), home, dest, at(t, "08:00"), p)
		require.NoError(t, err)
		require.Equal(t, core.PlanNoRoute, res.Kind)
		require.Equal(t, at(t, "08:30"), res.Earliest.End, "earliest across both searches: the bus")
		require.Contains(t, distinctModes(r.Calls()), core.ModeTransit, "searched again with all modes")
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
		p.BufferMin = 15 // arrive by 12:45; 146's 11:55:54 run is not in the pool
		it, ok, err := pl.SafeDeparture(ctx, res, r146.Key(), home, dest, p)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, at(t, "11:55:54"), it.Start)
		require.Equal(t, at(t, "12:36:14"), it.End)
		require.NotEmpty(t, r.Calls())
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
		got, err := pl.Fallback(ctx, home, dest, core.MissedDepartAt(at(t, "12:14:32")), at(t, "13:00"), core.DefaultPrefs())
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
		walk := coretest.Route{WalkTo: 83 * time.Minute, Walk: 6900} // OneMap's only answer at 2 AM
		pl := planner(coretest.NewRouter(last, walk), on(t, 17, "01:00"))
		got, err := pl.Fallback(ctx, home, dest, on(t, 17, "01:30"), on(t, 17, "02:00"), core.DefaultPrefs())
		require.NoError(t, err)
		require.False(t, got.Found, "only ride-hailing remains")
	})

	t.Run("routing down", func(t *testing.T) {
		r := coretest.NewRouter(r158)
		r.FailAll()
		_, err := planner(r, at(t, "11:30")).Fallback(ctx, home, dest, at(t, "12:15"), at(t, "13:00"), core.DefaultPrefs())
		require.ErrorIs(t, err, core.ErrRoutingUnavailable)
	})
}
