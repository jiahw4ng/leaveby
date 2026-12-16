package core

import (
	"context"
	"time"
)

// MissedDepartAt is when UC04 looks for the next option: 1 minute after the
// latest departure. A recheck that finds nothing on time (UC03 *d) searches
// from now instead.
func MissedDepartAt(latest time.Time) time.Time { return latest.Add(time.Minute) }

// FallbackResult is the next option after a missed departure (UC04).
type FallbackResult struct {
	// Found is false when no public transport is left, e.g. services have
	// ended for the night: only ride-hailing remains (UC04 2a).
	Found     bool
	Itinerary Itinerary
	// Late is how long after the arrival time the option arrives. It can be
	// zero or negative: the search is conservative, so a run after the
	// reported latest departure may still be on time.
	Late time.Duration
}

// Fallback finds the earliest-arriving itinerary departing at departAt that
// passes the user's filters, and how late it arrives (design: Fallback).
//
// s is the search the latest departure came from, or a zero SearchResult if
// there is none (a recheck). If s already asked this question, its answer is
// reused and no request is made: the search's refine asks it for the
// leave-latest route. Otherwise Fallback costs one routing request.
func (pl Planner) Fallback(ctx context.Context, s SearchResult, from, to LatLng, departAt, arriveBy time.Time, p Prefs) (FallbackResult, error) {
	t := newTrip(from, to, p)
	res := pl.reuseOrFetch(ctx, t, t.departAt(departAt), s.Answers)
	if res.err != nil {
		return FallbackResult{}, routingUnavailable(res.err)
	}
	it, ok := earliestArrival(res.itineraries)
	if !ok {
		return FallbackResult{}, nil
	}
	return FallbackResult{Found: true, Itinerary: it, Late: it.End.Sub(arriveBy)}, nil
}
