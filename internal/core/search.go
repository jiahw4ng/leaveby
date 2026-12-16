package core

import (
	"context"
	"fmt"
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
	// Answers holds each routing request the search made and its answer, in
	// order. Fallback reuses one that asked its question. Like the options,
	// they are Google results: keep them only while the user is choosing.
	Answers []Answer
}

// LatestDeparture finds the latest on-time run of each route from `from` to
// `to` arriving by arriveBy (design: Latest departure). The search:
//
//  1. asks the router for runs arriving by arriveBy. Google's answer holds
//     the latest run of each route it prefers, and often earlier runs too;
//  2. if none of them is on time and still catchable, asks for runs leaving
//     from now, which gives the earliest arrival for the no-route message
//     (7a), and catches runs the first answer had only gone ones of;
//  3. asks again just after the latest on-time departure, to check nothing
//     later is on time (see refine);
//  4. keeps the latest on-time run of each route.
//
// That is usually 2 routing requests. The search is conservative: a run the
// router leaves out only makes a departure earlier than possible, never
// later.
//
// Errors: ErrArrivalPassed or ErrBeyondHorizon before any request;
// ErrRoutingUnavailable if the first request fails. Later requests may fail
// without failing the search. Plan handles an empty result (UC01 7a and 7b).
func (pl Planner) LatestDeparture(ctx context.Context, from, to LatLng, arriveBy time.Time, p Prefs) (SearchResult, error) {
	now := pl.Clock.Now()
	if err := CheckHorizon(now, arriveBy); err != nil {
		return SearchResult{}, err
	}
	t := newTrip(from, to, p)

	first := pl.fetch(ctx, t, t.arriveBy(arriveBy))
	if err := ctx.Err(); err != nil {
		return SearchResult{}, err
	}
	if first.err != nil {
		return SearchResult{}, fmt.Errorf("%w: %w", ErrRoutingUnavailable, first.err)
	}
	f := foundIn(first)
	if _, ok := f.latestOnTime(arriveBy); !ok {
		f = f.add(pl.fetch(ctx, t, t.departAt(now)))
	}
	f = pl.refine(ctx, t, arriveBy, f)
	if err := ctx.Err(); err != nil {
		return SearchResult{}, err
	}
	return SearchResult{
		ArriveBy: arriveBy,
		Routes:   latestPerRoute(f.usable, arriveBy),
		Pool:     f.usable,
		OverWalk: f.overWalk,
		Answers:  f.answers,
	}, nil
}
