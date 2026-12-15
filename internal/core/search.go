package core

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// ErrRoutingUnavailable means every routing request of a search failed (UC01 7c).
var ErrRoutingUnavailable = errors.New("routing service unavailable")

const (
	probeLead      = 60 * time.Minute // probe departs this long before the arrival
	defaultD       = 60 * time.Minute // D when the probe finds nothing usable
	requestMargin  = 20 * time.Minute // first request time is arrival - D - this
	requestStep    = 7 * time.Minute
	requestsPerRun = 4
)

// Planner runs the planning algorithms against a router and a clock.
type Planner struct {
	Router Router
	Clock  Clock
}

// SearchResult is the outcome of a latest-departure search.
type SearchResult struct {
	ArriveBy time.Time
	// Routes holds the latest on-time run of each route, latest departure first.
	Routes []Itinerary
	// Pool holds every distinct itinerary that passed filters 2-4, on time or
	// not, in no particular order. Safe departure and the no-route message
	// read from it.
	Pool []Itinerary
}

// LatestDeparture finds the latest on-time run of each route from `from` to
// `to` arriving by arriveBy.
//
// OneMap ignores arriveBy and returns the first run of up to 3 routes after a
// departure time, so the search probes once, then requests 4 departure times
// in parallel and pools the results (5 requests). It is conservative: it may
// miss a run OneMap left out, which only makes a departure earlier than
// strictly possible, never later.
//
// An empty Routes with a nil error means no on-time route; see Plan for the
// UC01 7a and 7b handling.
func (pl Planner) LatestDeparture(ctx context.Context, from, to LatLng, arriveBy time.Time, p Prefs) (SearchResult, error) {
	now := pl.Clock.Now()
	if err := CheckHorizon(now, arriveBy); err != nil {
		return SearchResult{}, err
	}
	mp := chooseMode(p)
	clamp := func(t time.Time) time.Time {
		if t.Before(now) {
			return now
		}
		return t
	}

	// 1. Probe.
	probeAt := clamp(arriveBy.Add(-probeLead))
	probe, probeErr := pl.fetch(ctx, from, to, probeAt, p, mp)
	if ctx.Err() != nil {
		return SearchResult{}, ctx.Err()
	}
	d := defaultD
	for i, it := range probe {
		if i == 0 || it.Duration < d {
			d = it.Duration
		}
	}

	// 2. Pick request times.
	seen := map[int64]bool{probeAt.UnixMilli(): true}
	var times []time.Time
	base := arriveBy.Add(-d - requestMargin)
	for i := range requestsPerRun {
		t := clamp(base.Add(time.Duration(i) * requestStep))
		if !t.Before(arriveBy) || seen[t.UnixMilli()] {
			continue
		}
		seen[t.UnixMilli()] = true
		times = append(times, t)
	}

	// 3. Request in parallel.
	results := make([][]Itinerary, len(times))
	errs := make([]error, len(times))
	var wg sync.WaitGroup
	for i, t := range times {
		wg.Go(func() {
			results[i], errs[i] = pl.fetch(ctx, from, to, t, p, mp)
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return SearchResult{}, ctx.Err()
	}

	failed := 0
	if probeErr != nil {
		failed++
	}
	for _, err := range errs {
		if err != nil {
			failed++
		}
	}
	if failed == len(times)+1 {
		return SearchResult{}, fmt.Errorf("%w: %w", ErrRoutingUnavailable, errors.Join(append([]error{probeErr}, errs...)...))
	}

	// 4. Pool and remove duplicates by route key and departure time.
	pool := dedupe(append([][]Itinerary{probe}, results...)...)

	// 5. Keep the latest on-time run per route.
	return SearchResult{ArriveBy: arriveBy, Routes: latestPerRoute(pool, arriveBy), Pool: pool}, nil
}

// fetch requests itineraries for one departure time and returns those that
// pass filters 2-4. For bus plus one rail mode it also requests bus when the
// transit result leaves nothing after mode filtering.
func (pl Planner) fetch(ctx context.Context, from, to LatLng, at time.Time, p Prefs, mp modePlan) ([]Itinerary, error) {
	its, err := pl.Router.Plan(ctx, from, to, at, mp.Primary)
	if err != nil {
		return nil, err
	}
	if mp.HasFallback && !anyPassesModeFilter(its, p) {
		more, err := pl.Router.Plan(ctx, from, to, at, mp.Fallback)
		if err == nil {
			its = append(its, more...)
		}
	}
	var out []Itinerary
	for _, it := range its {
		if PassesFilters(it, p) {
			out = append(out, it)
		}
	}
	return out, nil
}

func anyPassesModeFilter(its []Itinerary, p Prefs) bool {
	for _, it := range its {
		if PassesModeFilter(it, p) {
			return true
		}
	}
	return false
}

// dedupe merges itinerary lists, keeping one itinerary per route key and
// departure time.
func dedupe(lists ...[]Itinerary) []Itinerary {
	type id struct {
		key   string
		start int64
	}
	seen := map[id]bool{}
	var out []Itinerary
	for _, list := range lists {
		for _, it := range list {
			k := id{RouteKey(it), it.Start.UnixMilli()}
			if seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, it)
		}
	}
	return out
}

// latestPerRoute keeps the latest run of each route that arrives by
// arriveBy, sorted latest departure first (ties by route key, for stable
// output).
func latestPerRoute(pool []Itinerary, arriveBy time.Time) []Itinerary {
	best := map[string]Itinerary{}
	for _, it := range pool {
		if it.End.After(arriveBy) {
			continue
		}
		k := RouteKey(it)
		if cur, ok := best[k]; !ok || it.Start.After(cur.Start) {
			best[k] = it
		}
	}
	out := make([]Itinerary, 0, len(best))
	for _, it := range best {
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].Start.Equal(out[j].Start) {
			return out[i].Start.After(out[j].Start)
		}
		return RouteKey(out[i]) < RouteKey(out[j])
	})
	return out
}

// earliestArrival returns the itinerary in pool that arrives first.
func earliestArrival(pool []Itinerary) (Itinerary, bool) {
	var best Itinerary
	found := false
	for _, it := range pool {
		if !found || it.End.Before(best.End) || (it.End.Equal(best.End) && it.Start.After(best.Start)) {
			best, found = it, true
		}
	}
	return best, found
}
