package coretest

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// ErrFake is returned by calls scripted to fail.
var ErrFake = errors.New("fake router failure")

// googleMaxItineraries is the most itineraries Google returned per call in
// live tests.
const googleMaxItineraries = 6

// Router is a fake core.Router serving Routes, shaped like Google's answers:
// the best run of each route first, then further runs of the same routes, up
// to MaxPerCall. It records every call and is safe for concurrent use.
type Router struct {
	Routes []Route
	// MaxPerCall caps itineraries per call; 0 means 6, like Google. 1 keeps
	// only the best run of the first route, leaving the pool minimal.
	MaxPerCall int
	// IgnoreModes makes the router return routes on modes the query does not
	// allow, as Google may.
	IgnoreModes bool

	mu      sync.Mutex
	calls   []core.Query
	failAll bool
	failAt  map[int64]bool            // query time (ms) -> fail
	hideAt  map[int64]map[string]bool // query time (ms) -> route keys to leave out
}

// NewRouter returns a fake router serving routes.
func NewRouter(routes ...Route) *Router { return &Router{Routes: routes} }

// FailAll makes every call fail, as when the routing service is down.
func (r *Router) FailAll() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failAll = true
}

// FailAt makes calls whose query time (Query.At) is t fail.
func (r *Router) FailAt(t time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failAt = setDefault(r.failAt)
	r.failAt[t.UnixMilli()] = true
}

// HideAt leaves the route with routeKey out of calls whose query time is t,
// as a router answering with only its preferred routes would.
func (r *Router) HideAt(routeKey string, t time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hideAt = setDefault(r.hideAt)
	r.hideAt[t.UnixMilli()] = setDefault(r.hideAt[t.UnixMilli()])
	r.hideAt[t.UnixMilli()][routeKey] = true
}

// Calls returns the queries made so far, in the order they were made.
func (r *Router) Calls() []core.Query {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.calls)
}

// Reset forgets recorded calls.
func (r *Router) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = nil
}

// Plan implements core.Router.
//
// For an arrive-by query each route offers its runs arriving by then, latest
// first; for a depart-at query its runs leaving at or after then, earliest
// first. The answer takes every route's first run, then every route's second
// run, and so on, up to MaxPerCall: like Google's mix of routes and runs.
func (r *Router) Plan(ctx context.Context, q core.Query) ([]core.Itinerary, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	hidden, fail := r.record(q)
	if fail {
		return nil, ErrFake
	}
	limit := r.maxPerCall()
	perRoute := lo.FilterMap(r.Routes, func(rt Route, _ int) ([]core.Itinerary, bool) {
		if !r.IgnoreModes && !rt.servedBy(q.Modes) || hidden[rt.Key()] {
			return nil, false
		}
		runs := lo.Ternary(q.ArriveBy.IsZero(), rt.runsFrom(q.DepartAt, limit), rt.runsBy(q.ArriveBy, limit))
		return runs, len(runs) > 0
	})
	var out []core.Itinerary
	for rank := 0; len(out) < limit; rank++ {
		round := lo.FilterMap(perRoute, func(runs []core.Itinerary, _ int) (core.Itinerary, bool) {
			if rank >= len(runs) {
				return core.Itinerary{}, false
			}
			return runs[rank], true
		})
		if len(round) == 0 {
			break
		}
		slices.SortStableFunc(round, arrivesSooner)
		out = append(out, round[:min(len(round), limit-len(out))]...)
	}
	return out, nil
}

// record logs a call and returns how it is scripted to behave.
func (r *Router) record(q core.Query) (hidden map[string]bool, fail bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, q)
	ms := q.At().UnixMilli()
	return r.hideAt[ms], r.failAll || r.failAt[ms]
}

func (r *Router) maxPerCall() int {
	return lo.Ternary(r.MaxPerCall > 0, r.MaxPerCall, googleMaxItineraries)
}

// arrivesSooner orders runs within a round: earlier arrival first, then
// later departure.
func arrivesSooner(a, b core.Itinerary) int {
	return cmp.Or(a.End.Compare(b.End), b.Start.Compare(a.Start))
}

func setDefault[K comparable, V any](m map[K]V) map[K]V {
	if m == nil {
		return map[K]V{}
	}
	return m
}
