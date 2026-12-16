package core

import (
	"cmp"
	"slices"
	"time"

	"github.com/samber/lo"
)

// Operations on a pool of itineraries: the runs of several routes gathered
// from many routing requests.

// runID identifies one run: a route at one departure time. Consecutive
// requests often return the same run, so pools are deduplicated by it.
type runID struct {
	routeKey string
	startMs  int64
}

func runIDOf(it Itinerary) runID { return runID{RouteKey(it), it.Start.UnixMilli()} }

// dedupe keeps the first itinerary of each run.
func dedupe(its []Itinerary) []Itinerary { return lo.UniqBy(its, runIDOf) }

// latestPerRoute keeps the latest run of each route that arrives by
// arriveBy, latest departure first. Equal departures are ordered by route
// key, so the output never depends on the order requests came back in.
func latestPerRoute(pool []Itinerary, arriveBy time.Time) []Itinerary {
	byRoute := lo.GroupBy(onTime(pool, arriveBy), RouteKey)
	latest := lo.MapToSlice(byRoute, func(_ string, runs []Itinerary) Itinerary {
		return lo.MaxBy(runs, leavesLater)
	})
	slices.SortFunc(latest, func(a, b Itinerary) int {
		return cmp.Or(b.Start.Compare(a.Start), cmp.Compare(RouteKey(a), RouteKey(b)))
	})
	return latest
}

// latestRunOf returns the latest run of one route in pool arriving by
// arriveBy.
func latestRunOf(pool []Itinerary, routeKey string, arriveBy time.Time) (Itinerary, bool) {
	runs := lo.Filter(onTime(pool, arriveBy), func(it Itinerary, _ int) bool { return RouteKey(it) == routeKey })
	if len(runs) == 0 {
		return Itinerary{}, false
	}
	return lo.MaxBy(runs, leavesLater), true
}

// earliestArrival returns the itinerary that arrives first. Between equal
// arrivals it prefers the later departure: less time waiting around.
func earliestArrival(pool []Itinerary) (Itinerary, bool) {
	if len(pool) == 0 {
		return Itinerary{}, false
	}
	return lo.MinBy(pool, func(a, b Itinerary) bool {
		return a.End.Before(b.End) || (a.End.Equal(b.End) && a.Start.After(b.Start))
	}), true
}

// latestDeparture returns the itinerary in pool that leaves latest and
// arrives by arriveBy.
func latestDeparture(pool []Itinerary, arriveBy time.Time) (Itinerary, bool) {
	runs := onTime(pool, arriveBy)
	if len(runs) == 0 {
		return Itinerary{}, false
	}
	return lo.MaxBy(runs, leavesLater), true
}

func onTime(pool []Itinerary, arriveBy time.Time) []Itinerary {
	return lo.Filter(pool, func(it Itinerary, _ int) bool { return it.ArrivesBy(arriveBy) })
}

func leavesLater(a, b Itinerary) bool { return a.Start.After(b.Start) }
