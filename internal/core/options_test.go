package core_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// route builds a one-leg bus itinerary for service svc.
func route(t *testing.T, svc, start string, walk float64, transfers int) core.Itinerary {
	s := at(t, start)
	return core.Itinerary{
		Start: s, End: s.Add(30 * time.Minute), WalkDistance: walk, Transfers: transfers,
		Legs: []core.Leg{{Mode: core.LegBus, Transit: true, RouteShortName: svc, From: core.Stop{Code: "1"}, To: core.Stop{Code: "2"}}},
	}
}

func faresByService(cents map[string]int) core.FareFunc {
	return func(it core.Itinerary) (core.Fare, bool) {
		c, ok := cents[it.Legs[0].RouteShortName]
		return core.Fare{Cents: c}, ok
	}
}

func labelsByService(opts []core.RouteOption) map[string][]core.Option {
	out := map[string][]core.Option{}
	for _, o := range opts {
		out[o.Itinerary.Legs[0].RouteShortName] = o.Labels
	}
	return out
}

func TestRouteOptions(t *testing.T) {
	routes := []core.Itinerary{
		route(t, "A", "12:14", 600, 2), // leaves latest
		route(t, "B", "12:08", 450, 2), // cheapest
		route(t, "C", "12:05", 200, 1), // least walking and fewest transfers
	}
	opts := core.RouteOptions(routes, faresByService(map[string]int{"A": 186, "B": 150, "C": 190}))

	require.Equal(t, map[string][]core.Option{
		"A": {core.OptLeaveLatest},
		"B": {core.OptCheapest},
		"C": {core.OptLeastWalking, core.OptFewestTransfers},
	}, labelsByService(opts))
	require.Len(t, opts, 3, "a route winning several options is shown once")
	require.Equal(t, core.OptLeaveLatest, opts[0].Labels[0], "options in display order")
	require.Equal(t, 150, opts[1].Fare.Cents)
}

func TestRouteOptions_TiesGoToLaterDeparture(t *testing.T) {
	routes := []core.Itinerary{
		route(t, "early", "12:00", 300, 1),
		route(t, "late", "12:10", 300, 1),
	}
	opts := core.RouteOptions(routes, faresByService(map[string]int{"early": 186, "late": 186}))
	require.Equal(t, map[string][]core.Option{
		"late": {core.OptLeaveLatest, core.OptCheapest, core.OptLeastWalking, core.OptFewestTransfers},
	}, labelsByService(opts))
}

func TestRouteOptions_MissingFareRanksLast(t *testing.T) {
	routes := []core.Itinerary{
		route(t, "nofare", "12:10", 300, 1),
		route(t, "priced", "12:00", 500, 2),
	}
	opts := core.RouteOptions(routes, faresByService(map[string]int{"priced": 300}))
	require.Equal(t, []core.Option{core.OptCheapest}, labelsByService(opts)["priced"])
	require.False(t, opts[0].HasFare)
}

func TestRouteOptions_Empty(t *testing.T) {
	require.Nil(t, core.RouteOptions(nil, nil))
}
