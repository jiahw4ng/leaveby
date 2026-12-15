package core

import (
	"context"
	"time"
)

// PlanKind says which UC01 path a search took.
type PlanKind int

const (
	// PlanFound: on-time routes exist within the user's filters (step 8).
	PlanFound PlanKind = iota
	// PlanFiltersExclude: the filters exclude every on-time route, but one
	// exists with all modes on (extension 7b). Search holds the all-modes
	// result, to offer if the user accepts.
	PlanFiltersExclude
	// PlanNoRoute: no public transport route arrives on time, even with all
	// modes on (extension 7a). Earliest is the earliest arrival found, if any.
	PlanNoRoute
)

// PlanResult is the outcome of Plan.
type PlanResult struct {
	Kind   PlanKind
	Search SearchResult
	// Earliest is set for PlanNoRoute when any itinerary passed filters 2-4.
	Earliest    Itinerary
	HasEarliest bool
}

// Plan runs the latest-departure search and handles UC01 extensions 7a and
// 7b. With a mode off and nothing on time, it searches once more with all
// modes on. Routing failures return ErrRoutingUnavailable (7c).
func (pl Planner) Plan(ctx context.Context, from, to LatLng, arriveBy time.Time, p Prefs) (PlanResult, error) {
	res, err := pl.LatestDeparture(ctx, from, to, arriveBy, p)
	if err != nil {
		return PlanResult{}, err
	}
	if len(res.Routes) > 0 {
		return PlanResult{Kind: PlanFound, Search: res}, nil
	}

	pools := [][]Itinerary{res.Pool}
	if !p.AllModesOn() {
		all, err := pl.LatestDeparture(ctx, from, to, arriveBy, p.WithAllModes())
		if err != nil {
			return PlanResult{}, err
		}
		if len(all.Routes) > 0 {
			return PlanResult{Kind: PlanFiltersExclude, Search: all}, nil
		}
		pools = append(pools, all.Pool)
	}

	out := PlanResult{Kind: PlanNoRoute, Search: res}
	out.Earliest, out.HasEarliest = earliestArrival(dedupe(pools...))
	return out, nil
}
