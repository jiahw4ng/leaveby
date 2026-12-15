package core

import (
	"context"
	"time"

	"github.com/samber/lo"
)

// PlanKind says which path of UC01 a search ended on.
type PlanKind int

const (
	// PlanFound: on-time routes exist within the user's filters (step 8).
	PlanFound PlanKind = iota
	// PlanFiltersExclude: the user's mode filters exclude every on-time
	// route, but one exists with all modes on (7b). Search holds the
	// all-modes result, to offer if the user accepts.
	PlanFiltersExclude
	// PlanNoRoute: no public transport route arrives on time, even with all
	// modes on (7a). Earliest, if set, is the soonest arrival found, shown
	// with a ride-hailing suggestion.
	PlanNoRoute
)

// PlanResult is the outcome of Plan.
type PlanResult struct {
	Kind        PlanKind
	Search      SearchResult
	Earliest    Itinerary
	HasEarliest bool
}

// Plan runs the latest-departure search for UC01 and decides between steps
// 8, 7a and 7b (design: No route).
//
// With a mode off and nothing on time, it searches once more with all modes
// on, so the user hears that their filters are the problem (US4: never
// silently ignore them). Routing failures return ErrRoutingUnavailable (7c).
func (pl Planner) Plan(ctx context.Context, from, to LatLng, arriveBy time.Time, p Prefs) (PlanResult, error) {
	res, err := pl.LatestDeparture(ctx, from, to, arriveBy, p)
	if err != nil {
		return PlanResult{}, err
	}
	if len(res.Routes) > 0 {
		return PlanResult{Kind: PlanFound, Search: res}, nil
	}
	if p.AllModesOn() {
		return noRoute(res), nil
	}

	all, err := pl.LatestDeparture(ctx, from, to, arriveBy, p.WithAllModes())
	if err != nil {
		return PlanResult{}, err
	}
	if len(all.Routes) > 0 {
		return PlanResult{Kind: PlanFiltersExclude, Search: all}, nil
	}
	return noRoute(res, all), nil
}

// noRoute builds the 7a result from the first search, with the earliest
// arrival across every search tried.
func noRoute(searches ...SearchResult) PlanResult {
	pool := lo.FlatMap(searches, func(s SearchResult, _ int) []Itinerary { return s.Pool })
	earliest, ok := earliestArrival(pool)
	return PlanResult{Kind: PlanNoRoute, Search: searches[0], Earliest: earliest, HasEarliest: ok}
}
