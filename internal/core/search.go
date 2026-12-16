package core

import (
	"context"
	"time"
)

// SearchResult is the outcome of a latest-departure search.
type SearchResult struct {
	ArriveBy time.Time
	// Routes holds the latest on-time run of each route, latest departure
	// first. Empty means no route arrives on time.
	Routes []Itinerary
	// Pool holds every distinct itinerary the search saw that passed filters
	// 2-4, on time or not, in no particular order. Safe departure looks for
	// earlier runs in it, and the no-route message (7a) its earliest arrival.
	Pool []Itinerary
	// OverWalk holds every distinct itinerary that rode only modes the user
	// has on but walked further than their maximum. Plan offers its on-time
	// runs, with a warning, when Routes is empty (PlanWalkExceeds).
	OverWalk []Itinerary
}

// LatestDeparture finds the latest on-time run of each route from `from` to
// `to` arriving by arriveBy (design: Latest departure).
//
// OneMap ignores arrive-by and returns, per call, a run of up to 3 routes
// departing after the requested time. So the search:
//
//  1. probes at the arrival time minus 60 minutes, to learn D, the shortest
//     usable trip duration;
//  2. picks 4 departure times spanning the window in which the last on-time
//     runs leave (see requestTimes);
//  3. requests them in parallel and pools everything with the probe;
//  4. asks again just after the latest on-time departure, until no later
//     one turns up (see refine);
//  5. keeps the latest on-time run of each route.
//
// That is 5 routing requests plus usually 1 for refining (at most 3), and
// one more per time slot when chooseMode asks for a bus fallback. The search is conservative: it can miss a run OneMap
// left out, which only makes a departure earlier than possible, never later.
//
// Errors: ErrArrivalPassed or ErrBeyondHorizon before any request;
// ErrRoutingUnavailable if every request fails. Plan handles an empty
// result (UC01 7a and 7b).
func (pl Planner) LatestDeparture(ctx context.Context, from, to LatLng, arriveBy time.Time, p Prefs) (SearchResult, error) {
	now := pl.Clock.Now()
	if err := CheckHorizon(now, arriveBy); err != nil {
		return SearchResult{}, err
	}
	t := newTrip(from, to, p)

	probe := pl.fetch(ctx, t, notBefore(now, arriveBy.Add(-probeLead)))
	times := requestTimes(now, arriveBy, tripDuration(probe), probe.departAt)
	batches := append([]fetchResult{probe}, pl.fetchAll(ctx, t, times)...)

	if err := ctx.Err(); err != nil {
		return SearchResult{}, err
	}
	if err := allFailed(batches); err != nil {
		return SearchResult{}, err
	}
	f := pl.refine(ctx, t, arriveBy, foundIn(batches))
	if err := ctx.Err(); err != nil {
		return SearchResult{}, err
	}
	return SearchResult{
		ArriveBy: arriveBy,
		Routes:   latestPerRoute(f.usable, arriveBy),
		Pool:     f.usable,
		OverWalk: f.overWalk,
	}, nil
}
