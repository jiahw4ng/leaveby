package core

import (
	"context"
	"math"
	"slices"
	"time"

	"github.com/samber/lo"
)

// PlanKind says which path of UC01 a search ended on.
type PlanKind int

const (
	// PlanFound: on-time routes exist within the user's filters (step 8).
	PlanFound PlanKind = iota
	// PlanFiltersExclude: the user's mode filters exclude every on-time
	// route, but one exists with all modes on (7b).
	PlanFiltersExclude
	// PlanWalkExceeds: every on-time route walks further than the user's
	// maximum. The routes are offered anyway, with their walking distances,
	// for the user to accept or decline, like 7b. Prefs.MaxWalkM is raised to
	// the longest walk offered; if a mode also had to be turned on, Prefs
	// says so too.
	PlanWalkExceeds
	// PlanNoRoute: no public transport route arrives on time, even with all
	// modes on and any walking distance (7a). Earliest, if set, is the
	// soonest arrival found, shown with a ride-hailing suggestion.
	PlanNoRoute
)

// PlanResult is the outcome of Plan.
type PlanResult struct {
	Kind PlanKind
	// Search holds the routes to offer, and the pool to find their earlier
	// runs in. For PlanNoRoute it is the search with the user's own filters.
	Search SearchResult
	// Prefs are the preferences Search's routes satisfy: the user's own for
	// PlanFound and PlanNoRoute, relaxed for the other kinds. Pass them to
	// SafeDeparture and Fallback for the route the user picks, so those
	// search under the same rules.
	Prefs       Prefs
	Earliest    Itinerary
	HasEarliest bool
}

// Plan runs the latest-departure search for UC01 and decides between step 8
// and extensions 7a and 7b (design: No route).
//
// When nothing on time fits the user's filters, it relaxes them as little as
// it can, in this order, and reports which it had to relax, so the user
// hears that their filters are the problem (US4: never silently ignore
// them):
//
//  1. The user's filters as set                     PlanFound
//  2. All modes on, within the walking limit (7b)   PlanFiltersExclude
//  3. The user's modes, walking further             PlanWalkExceeds
//  4. All modes on, walking further                 PlanWalkExceeds
//  5. Nothing on time                               PlanNoRoute (7a)
//
// Step 2 costs a second search; the others reuse what was fetched. Routing
// failures return ErrRoutingUnavailable (7c).
func (pl Planner) Plan(ctx context.Context, from, to LatLng, arriveBy time.Time, p Prefs) (PlanResult, error) {
	own, err := pl.LatestDeparture(ctx, from, to, arriveBy, p)
	if err != nil {
		return PlanResult{}, err
	}
	if len(own.Routes) > 0 {
		return PlanResult{Kind: PlanFound, Search: own, Prefs: p}, nil
	}

	all := own
	if !p.AllModesOn() {
		if all, err = pl.LatestDeparture(ctx, from, to, arriveBy, p.WithAllModes()); err != nil {
			return PlanResult{}, err
		}
		if len(all.Routes) > 0 {
			return PlanResult{Kind: PlanFiltersExclude, Search: all, Prefs: p.WithAllModes()}, nil
		}
	}

	if res, ok := walkExceeds(own, p); ok {
		return res, nil
	}
	if res, ok := walkExceeds(all, p.WithAllModes()); ok {
		return res, nil
	}
	return noRoute(p, own, all), nil
}

// walkExceeds offers search's on-time over-walk routes (steps 3 and 4), with
// p's walking limit raised to cover them all.
func walkExceeds(search SearchResult, p Prefs) (PlanResult, bool) {
	routes := latestPerRoute(search.OverWalk, search.ArriveBy)
	if len(routes) == 0 {
		return PlanResult{}, false
	}
	longest := lo.MaxBy(routes, func(a, b Itinerary) bool { return a.WalkDistance > b.WalkDistance })
	p.MaxWalkM = int(math.Ceil(longest.WalkDistance))
	relaxed := SearchResult{
		ArriveBy: search.ArriveBy,
		Routes:   routes,
		Pool:     slices.Concat(search.Pool, search.OverWalk),
	}
	return PlanResult{Kind: PlanWalkExceeds, Search: relaxed, Prefs: p}, true
}

// noRoute builds the 7a result. The earliest arrival is taken across every
// search tried, over-walk routes included: they are still the soonest way
// there by public transport.
func noRoute(p Prefs, searches ...SearchResult) PlanResult {
	pool := lo.FlatMap(searches, func(s SearchResult, _ int) []Itinerary { return slices.Concat(s.Pool, s.OverWalk) })
	earliest, ok := earliestArrival(pool)
	return PlanResult{Kind: PlanNoRoute, Search: searches[0], Prefs: p, Earliest: earliest, HasEarliest: ok}
}
