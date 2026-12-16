package core_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/core/coretest"
)

func itin(walk float64, legModes ...string) core.Itinerary {
	it := core.Itinerary{WalkDistance: walk}
	if len(legModes) == 0 {
		it.Legs = []core.Leg{{Mode: core.LegWalk, Distance: walk}}
	}
	for _, m := range legModes {
		it.Legs = append(it.Legs, core.Leg{Mode: m, Transit: true, RouteShortName: "X"})
	}
	return it
}

func TestPassesFilters(t *testing.T) {
	all := core.DefaultPrefs()
	noLRT := all
	noLRT.LRTOn = false
	noBus := all
	noBus.BusOn = false

	cases := []struct {
		name string
		it   core.Itinerary
		p    core.Prefs
		want bool
	}{
		{"walk-only 6.9 km after the last train", itin(6900), all, false},
		{"walk-only within the limit", itin(800), all, true},
		{"walk exactly at the limit", itin(1000, core.LegBus), all, true},
		{"walk 1,003 m", itin(1003, core.LegMRT), all, false},
		{"LRT leg with LRT off", itin(300, core.LegBus, core.LegLRT), noLRT, false},
		{"MRT leg with LRT off", itin(300, core.LegMRT), noLRT, true},
		{"bus leg with bus off", itin(300, core.LegBus, core.LegMRT), noBus, false},
		{"unknown transit mode", itin(300, "FERRY"), all, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Equal(t, c.want, core.PassesFilters(c.it, c.p))
		})
	}
}

func TestCheckHorizon(t *testing.T) {
	now := at(t, "23:55")
	require.NoError(t, core.CheckHorizon(now, on(t, 17, "23:50")))
	require.ErrorIs(t, core.CheckHorizon(now, on(t, 18, "00:00")), core.ErrBeyondHorizon)
	require.ErrorIs(t, core.CheckHorizon(now, now), core.ErrArrivalPassed)
}

// The query allows exactly the user's modes.
func TestQueryModes(t *testing.T) {
	r158, _, _ := bartleyOasis(t)
	r := coretest.NewRouter(r158)
	p := core.DefaultPrefs()
	p.LRTOn = false

	_, err := planner(r, at(t, "11:30")).LatestDeparture(context.Background(), home, dest, at(t, "13:00"), p)
	require.NoError(t, err)
	require.Equal(t, core.Modes{Bus: true, MRT: true}, r.Calls()[0].Modes)
}

// A router may return routes on modes the query does not allow (Google
// does); the mode filter still drops them.
func TestModeFilter_RouterIgnoresModes(t *testing.T) {
	bus := coretest.Route{
		Legs:  []coretest.Leg{{Mode: core.LegBus, Service: "975", From: "44001", To: "44009", Ride: 12 * time.Minute}},
		First: at(t, "06:00"), Every: 10 * time.Minute, WalkTo: 3 * time.Minute, Walk: 300,
	}
	lrt := coretest.Route{
		Legs:  []coretest.Leg{{Mode: core.LegLRT, Service: "BP", From: "BP3", To: "BP6", Ride: 8 * time.Minute}},
		First: at(t, "06:00"), Every: 5 * time.Minute, WalkTo: 2 * time.Minute, Walk: 200,
	}
	r := coretest.NewRouter(lrt, bus)
	r.IgnoreModes = true

	p := core.DefaultPrefs()
	p.LRTOn = false
	res, err := planner(r, at(t, "07:00")).LatestDeparture(context.Background(), home, dest, at(t, "08:00"), p)
	require.NoError(t, err)
	require.Equal(t, []string{bus.Key()}, keys(res.Routes))
}
