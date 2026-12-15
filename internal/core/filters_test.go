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
		{"walk 1,003 m", itin(1003, core.LegSubway), all, false},
		{"LRT leg with LRT off", itin(300, core.LegBus, core.LegTram), noLRT, false},
		{"MRT leg with LRT off", itin(300, core.LegSubway), noLRT, true},
		{"bus leg with bus off", itin(300, core.LegBus, core.LegSubway), noBus, false},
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

// Mode table: which OneMap mode is requested for the user's filters.
func TestModeChoice(t *testing.T) {
	bus := coretest.Route{
		Legs:  []coretest.Leg{{Mode: core.LegBus, Service: "975", From: "44001", To: "44009", Ride: 12 * time.Minute}},
		First: at(t, "06:00"), Every: 10 * time.Minute, WalkTo: 3 * time.Minute, Walk: 300,
	}
	lrt := coretest.Route{
		Legs:  []coretest.Leg{{Mode: core.LegTram, Service: "BP", From: "BP3", To: "BP6", Ride: 8 * time.Minute}},
		First: at(t, "06:00"), Every: 5 * time.Minute, WalkTo: 2 * time.Minute, Walk: 200,
	}
	mrt := coretest.Route{
		Legs:  []coretest.Leg{{Mode: core.LegSubway, Service: "DT", From: "DT1", To: "DT5", Ride: 9 * time.Minute}},
		First: at(t, "06:00"), Every: 5 * time.Minute, WalkTo: 6 * time.Minute, Walk: 500,
	}
	with := func(bus, mrt, lrt bool) core.Prefs {
		p := core.DefaultPrefs()
		p.BusOn, p.MRTOn, p.LRTOn = bus, mrt, lrt
		return p
	}

	cases := []struct {
		name      string
		p         core.Prefs
		wantModes []core.Mode // distinct modes requested
		wantKeys  []string
	}{
		{"all modes", with(true, true, true), []core.Mode{core.ModeTransit}, []string{lrt.Key(), bus.Key(), mrt.Key()}},
		{"bus only", with(true, false, false), []core.Mode{core.ModeBus}, []string{bus.Key()}},
		{"MRT only", with(false, true, false), []core.Mode{core.ModeRail}, []string{mrt.Key()}},
		{"MRT and LRT", with(false, true, true), []core.Mode{core.ModeRail}, []string{lrt.Key(), mrt.Key()}},
		{"bus and MRT", with(true, true, false), []core.Mode{core.ModeTransit}, []string{bus.Key(), mrt.Key()}},
		{"bus and LRT", with(true, false, true), []core.Mode{core.ModeTransit}, []string{lrt.Key(), bus.Key()}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := coretest.NewRouter(bus, lrt, mrt)
			res, err := planner(r, at(t, "07:00")).LatestDeparture(context.Background(), home, dest, at(t, "08:00"), c.p)
			require.NoError(t, err)
			require.ElementsMatch(t, c.wantModes, distinctModes(r.Calls()))
			require.ElementsMatch(t, c.wantKeys, keys(res.Routes))
		})
	}
}

// transit can return only the best route (the LRT alone for Keat Hong to
// Bukit Panjang). With LRT off, core then also requests bus.
func TestModeChoice_TransitHidesBus(t *testing.T) {
	bus := coretest.Route{
		Legs:  []coretest.Leg{{Mode: core.LegBus, Service: "975", From: "44001", To: "44009", Ride: 12 * time.Minute}},
		First: at(t, "06:00"), Every: 10 * time.Minute, WalkTo: 3 * time.Minute, Walk: 300,
	}
	lrt := coretest.Route{
		Legs:  []coretest.Leg{{Mode: core.LegTram, Service: "BP", From: "BP3", To: "BP6", Ride: 8 * time.Minute}},
		First: at(t, "06:00"), Every: 5 * time.Minute, WalkTo: 2 * time.Minute, Walk: 200,
	}
	r := coretest.NewRouter(lrt, bus)
	r.MaxPerCall = 1 // transit answers with the LRT only

	p := core.DefaultPrefs()
	p.LRTOn = false
	res, err := planner(r, at(t, "07:00")).LatestDeparture(context.Background(), home, dest, at(t, "08:00"), p)
	require.NoError(t, err)
	require.Equal(t, []string{bus.Key()}, keys(res.Routes))
	require.ElementsMatch(t, []core.Mode{core.ModeTransit, core.ModeBus}, distinctModes(r.Calls()))
}

func distinctModes(calls []coretest.Call) []core.Mode {
	seen := map[core.Mode]bool{}
	var out []core.Mode
	for _, c := range calls {
		if !seen[c.Mode] {
			seen[c.Mode] = true
			out = append(out, c.Mode)
		}
	}
	return out
}
