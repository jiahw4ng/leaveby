package core

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/samber/lo"
)

// fetchResult is the outcome of the routing request(s) for one departure
// time.
type fetchResult struct {
	departAt    time.Time
	itineraries []Itinerary // only those passing filters 2-4
	err         error
}

// fetch requests itineraries departing at departAt and keeps those passing
// filters 2-4.
//
// When chooseMode set a bus fallback (bus plus one of MRT and LRT), and the
// transit request returned nothing on an allowed mode, bus is requested too.
// A failed fallback request is ignored: the primary result still stands.
func (pl Planner) fetch(ctx context.Context, t trip, departAt time.Time) fetchResult {
	its, err := pl.Router.Plan(ctx, t.from, t.to, departAt, t.modes.primary)
	if err != nil {
		return fetchResult{departAt: departAt, err: err}
	}
	if t.modes.hasFallback && !anyPassesModeFilter(its, t.prefs) {
		more, _ := pl.Router.Plan(ctx, t.from, t.to, departAt, t.modes.fallback)
		its = append(its, more...)
	}
	usable := lo.Filter(its, func(it Itinerary, _ int) bool { return PassesFilters(it, t.prefs) })
	return fetchResult{departAt: departAt, itineraries: usable}
}

// fetchAll runs fetch for every time in parallel. Results keep the order of
// times. Failures are reported per time, not as a whole: one failed request
// should not sink a search the others can still answer.
func (pl Planner) fetchAll(ctx context.Context, t trip, times []time.Time) []fetchResult {
	results := make([]fetchResult, len(times))
	var wg sync.WaitGroup
	for i, at := range times {
		wg.Go(func() { results[i] = pl.fetch(ctx, t, at) })
	}
	wg.Wait()
	return results
}

// allFailed returns ErrRoutingUnavailable, wrapping every request's error,
// when no request of a search succeeded; otherwise nil.
func allFailed(results []fetchResult) error {
	failed := func(r fetchResult) bool { return r.err != nil }
	if !lo.EveryBy(results, failed) {
		return nil
	}
	errs := lo.Map(results, func(r fetchResult, _ int) error { return r.err })
	return fmt.Errorf("%w: %w", ErrRoutingUnavailable, errors.Join(errs...))
}

// itinerariesOf flattens the usable itineraries of every result.
func itinerariesOf(results []fetchResult) []Itinerary {
	return lo.FlatMap(results, func(r fetchResult, _ int) []Itinerary { return r.itineraries })
}

func anyPassesModeFilter(its []Itinerary, p Prefs) bool {
	return lo.SomeBy(its, func(it Itinerary) bool { return PassesModeFilter(it, p) })
}
