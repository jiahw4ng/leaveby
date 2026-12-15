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

// oneMapMaxItineraries is OneMap's cap on itineraries per call.
const oneMapMaxItineraries = 3

// Call records one Plan request.
type Call struct {
	DepartAt time.Time
	Mode     core.Mode
}

// Router is a fake core.Router serving Routes. It records every call and is
// safe for concurrent use, as the search calls it in parallel.
type Router struct {
	Routes []Route
	// MaxPerCall caps itineraries per call; 0 means 3, like OneMap. Set it to
	// 1 to mimic OneMap answering a transit request with its single
	// preferred route.
	MaxPerCall int

	mu      sync.Mutex
	calls   []Call
	failAll bool
	failAt  map[int64]bool            // departure time (ms) -> fail
	hideAt  map[int64]map[string]bool // departure time (ms) -> route keys to leave out
}

// NewRouter returns a fake router serving routes.
func NewRouter(routes ...Route) *Router { return &Router{Routes: routes} }

// FailAll makes every call fail, as when OneMap is down.
func (r *Router) FailAll() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failAll = true
}

// FailAt makes calls departing at t fail.
func (r *Router) FailAt(t time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failAt = setDefault(r.failAt)
	r.failAt[t.UnixMilli()] = true
}

// HideAt leaves the route with routeKey out of calls departing at t, as
// OneMap sometimes does (bus 158 vanished at 12:16 and was back at 12:25).
func (r *Router) HideAt(routeKey string, t time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hideAt = setDefault(r.hideAt)
	r.hideAt[t.UnixMilli()] = setDefault(r.hideAt[t.UnixMilli()])
	r.hideAt[t.UnixMilli()][routeKey] = true
}

// Calls returns the requests made so far, by departure time then mode.
// Parallel requests arrive in any order, so tests compare this sorted list.
func (r *Router) Calls() []Call {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := slices.Clone(r.calls)
	slices.SortFunc(out, func(a, b Call) int {
		return cmp.Or(a.DepartAt.Compare(b.DepartAt), cmp.Compare(a.Mode, b.Mode))
	})
	return out
}

// Reset forgets recorded calls.
func (r *Router) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = nil
}

// Plan implements core.Router: the next run of each route this mode serves,
// minus hidden ones, earliest arrival first, capped like OneMap.
func (r *Router) Plan(ctx context.Context, _, _ core.LatLng, departAt time.Time, mode core.Mode) ([]core.Itinerary, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	hidden, fail := r.record(departAt, mode)
	if fail {
		return nil, ErrFake
	}
	runs := lo.FilterMap(r.Routes, func(rt Route, _ int) (core.Itinerary, bool) {
		if !rt.servedBy(mode) {
			return core.Itinerary{}, false
		}
		it, ok := rt.NextRun(departAt)
		return it, ok && !hidden[core.RouteKey(it)]
	})
	slices.SortStableFunc(runs, arrivesSooner)
	return runs[:min(len(runs), r.maxPerCall())], nil
}

// record logs a call and returns how it is scripted to behave.
func (r *Router) record(departAt time.Time, mode core.Mode) (hidden map[string]bool, fail bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, Call{DepartAt: departAt, Mode: mode})
	ms := departAt.UnixMilli()
	return r.hideAt[ms], r.failAll || r.failAt[ms]
}

func (r *Router) maxPerCall() int {
	return lo.Ternary(r.MaxPerCall > 0, r.MaxPerCall, oneMapMaxItineraries)
}

// arrivesSooner orders runs as OneMap ranks them: earlier arrival first,
// then later departure.
func arrivesSooner(a, b core.Itinerary) int {
	return cmp.Or(a.End.Compare(b.End), b.Start.Compare(a.Start))
}

func setDefault[K comparable, V any](m map[K]V) map[K]V {
	if m == nil {
		return map[K]V{}
	}
	return m
}
