package core

import (
	"context"
	"fmt"
	"time"
)

// MissedDepartAt is when UC04 looks for the next option: 1 minute after the
// latest departure. A recheck that finds no on-time option (UC03 *d) searches
// from now instead.
func MissedDepartAt(latest time.Time) time.Time { return latest.Add(time.Minute) }

// FallbackResult is the next option after a missed departure (UC04).
type FallbackResult struct {
	// Found is false when no public transport is left, e.g. services have
	// ended for the night: only ride-hailing remains.
	Found     bool
	Itinerary Itinerary
	// Late is how long after the arrival time the option arrives. It can be
	// zero or negative, because the search is conservative and a later run
	// may still be on time.
	Late time.Duration
}

// Fallback requests itineraries departing at departAt and takes the
// earliest-arriving one that passes filters 2-4.
func (pl Planner) Fallback(ctx context.Context, from, to LatLng, departAt, arriveBy time.Time, p Prefs) (FallbackResult, error) {
	its, err := pl.fetch(ctx, from, to, departAt, p, chooseMode(p))
	if err != nil {
		return FallbackResult{}, fmt.Errorf("%w: %w", ErrRoutingUnavailable, err)
	}
	it, ok := earliestArrival(its)
	if !ok {
		return FallbackResult{}, nil
	}
	return FallbackResult{Found: true, Itinerary: it, Late: it.End.Sub(arriveBy)}, nil
}
