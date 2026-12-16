package core

import (
	"context"
	"time"

	"github.com/samber/lo"
)

// fetchResult is the outcome of one routing request.
type fetchResult struct {
	itineraries []Itinerary // passing filters 2-4
	overWalk    []Itinerary // failing only on walking distance; see overWalkLimit
	err         error
}

// fetch makes one routing request and sorts the answer into itineraries
// passing filters 2-4 and those failing only on walking distance. The rest
// are dropped, as are runs that left before now: an arrive-by answer can
// hold runs the user can no longer catch.
func (pl Planner) fetch(ctx context.Context, t trip, q Query) fetchResult {
	its, err := pl.Router.Plan(ctx, q)
	if err != nil {
		return fetchResult{err: err}
	}
	its = lo.Filter(its, catchableFrom(pl.Clock.Now()))
	return fetchResult{
		itineraries: lo.Filter(its, func(it Itinerary, _ int) bool { return PassesFilters(it, t.prefs) }),
		overWalk:    lo.Filter(its, func(it Itinerary, _ int) bool { return overWalkLimit(it, t.prefs) }),
	}
}

func catchableFrom(now time.Time) func(Itinerary, int) bool {
	return func(it Itinerary, _ int) bool { return !it.Start.Before(now) }
}
