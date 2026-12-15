package core

import (
	"context"
	"fmt"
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
// passes the user's filters, and how late it arrives (design: Fallback). It
// costs one routing request, two with a bus fallback.
func (pl Planner) Fallback(ctx context.Context, from, to LatLng, departAt, arriveBy time.Time, p Prefs) (FallbackResult, error) {
	res := pl.fetch(ctx, newTrip(from, to, p), departAt)
	if res.err != nil {
		return FallbackResult{}, fmt.Errorf("%w: %w", ErrRoutingUnavailable, res.err)
	}
	it, ok := earliestArrival(res.itineraries)
	if !ok {
		return FallbackResult{}, nil
	}
	return FallbackResult{Found: true, Itinerary: it, Late: it.End.Sub(arriveBy)}, nil
}
