// Package coretest provides fakes for testing core: a router built from small
// hand-made timetables that behaves like OneMap (first run of each route after
// the requested time, at most 3 per call, routes sometimes left out).
package coretest

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// ErrFake is returned by calls scripted to fail.
var ErrFake = errors.New("fake router failure")

// Leg is one transit leg of a fake route.
type Leg struct {
	Mode    string // core.LegBus, core.LegSubway or core.LegTram
	Service string // routeShortName
	From    string // boarding stopCode
	To      string // alighting stopCode
	Via     []string
	Ride    time.Duration
	Dist    float64 // metres
}

// Route is a fake route with a regular timetable on its first transit leg.
// Later legs follow with a fixed Transfer gap (walk plus wait).
//
// A route with no Legs is walk-only: it can start at any requested time and
// takes WalkTo.
type Route struct {
	Legs     []Leg
	First    time.Time     // first boarding time at the first stop
	Last     time.Time     // last boarding time; zero means no last run
	Every    time.Duration // headway
	WalkTo   time.Duration // home to first stop
	WalkFrom time.Duration // last stop to destination
	Transfer time.Duration // gap between consecutive transit legs
	Walk     float64       // total walking distance, metres
	Fare     string        // OneMap fare string, optional
}

// Call records one Plan request.
type Call struct {
	DepartAt time.Time
	Mode     core.Mode
}

// Router is a fake core.Router. It is safe for concurrent use.
type Router struct {
	Routes []Route
	// MaxPerCall caps itineraries per call; 0 means 3, like OneMap.
	MaxPerCall int

	mu      sync.Mutex
	calls   []Call
	failAll bool
	failAt  map[int64]bool
	hideAt  map[int64]map[string]bool
}

// NewRouter returns a fake router serving routes.
func NewRouter(routes ...Route) *Router { return &Router{Routes: routes} }

// FailAll makes every call fail.
func (r *Router) FailAll() { r.mu.Lock(); r.failAll = true; r.mu.Unlock() }

// FailAt makes calls departing at t fail.
func (r *Router) FailAt(t time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failAt == nil {
		r.failAt = map[int64]bool{}
	}
	r.failAt[t.UnixMilli()] = true
}

// HideAt leaves the route with routeKey out of calls departing at t, as
// OneMap sometimes does.
func (r *Router) HideAt(routeKey string, t time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.hideAt == nil {
		r.hideAt = map[int64]map[string]bool{}
	}
	ms := t.UnixMilli()
	if r.hideAt[ms] == nil {
		r.hideAt[ms] = map[string]bool{}
	}
	r.hideAt[ms][routeKey] = true
}

// Calls returns the requests made so far, sorted by departure time.
func (r *Router) Calls() []Call {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := append([]Call(nil), r.calls...)
	sort.Slice(out, func(i, j int) bool {
		if !out[i].DepartAt.Equal(out[j].DepartAt) {
			return out[i].DepartAt.Before(out[j].DepartAt)
		}
		return out[i].Mode < out[j].Mode
	})
	return out
}

// Reset forgets recorded calls.
func (r *Router) Reset() { r.mu.Lock(); r.calls = nil; r.mu.Unlock() }

func (r *Router) Plan(ctx context.Context, from, to core.LatLng, departAt time.Time, mode core.Mode) ([]core.Itinerary, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.calls = append(r.calls, Call{DepartAt: departAt, Mode: mode})
	fail := r.failAll || r.failAt[departAt.UnixMilli()]
	hidden := r.hideAt[departAt.UnixMilli()]
	r.mu.Unlock()
	if fail {
		return nil, ErrFake
	}

	var out []core.Itinerary
	for _, rt := range r.Routes {
		if !rt.servedBy(mode) {
			continue
		}
		it, ok := rt.NextRun(departAt)
		if !ok || hidden[core.RouteKey(it)] {
			continue
		}
		out = append(out, it)
	}
	// OneMap returns its best few: order by arrival, then by departure.
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].End.Equal(out[j].End) {
			return out[i].End.Before(out[j].End)
		}
		return out[i].Start.After(out[j].Start)
	})
	max := r.MaxPerCall
	if max == 0 {
		max = 3
	}
	if len(out) > max {
		out = out[:max]
	}
	return out, nil
}

// servedBy reports whether a OneMap mode would return this route.
func (rt Route) servedBy(mode core.Mode) bool {
	for _, l := range rt.Legs {
		switch mode {
		case core.ModeBus:
			if l.Mode != core.LegBus {
				return false
			}
		case core.ModeRail:
			if l.Mode != core.LegSubway && l.Mode != core.LegTram {
				return false
			}
		}
	}
	return true
}

// NextRun builds the first run whose start (leaving home) is at or after t.
func (rt Route) NextRun(t time.Time) (core.Itinerary, bool) {
	if len(rt.Legs) == 0 {
		return rt.build(t, t.Add(rt.WalkTo)), true
	}
	board := rt.First
	if earliest := t.Add(rt.WalkTo); board.Before(earliest) {
		if rt.Every <= 0 {
			return core.Itinerary{}, false
		}
		n := (earliest.Sub(board) + rt.Every - 1) / rt.Every
		board = board.Add(n * rt.Every)
	}
	if !rt.Last.IsZero() && board.After(rt.Last) {
		return core.Itinerary{}, false
	}
	return rt.build(board.Add(-rt.WalkTo), board), true
}

// build assembles an itinerary leaving at start and boarding the first transit
// leg at board (equal to the end of the walk for walk-only routes).
func (rt Route) build(start, board time.Time) core.Itinerary {
	it := core.Itinerary{Start: start, WalkDistance: rt.Walk, OneMapFare: rt.Fare}
	if len(rt.Legs) == 0 {
		it.Legs = []core.Leg{{Mode: core.LegWalk, Start: start, End: board, Distance: rt.Walk}}
		it.End = board
		it.Duration = it.End.Sub(it.Start)
		return it
	}
	if rt.WalkTo > 0 {
		it.Legs = append(it.Legs, core.Leg{Mode: core.LegWalk, Start: start, End: board, To: core.Stop{Code: rt.Legs[0].From}})
	}
	t := board
	for i, l := range rt.Legs {
		if i > 0 {
			prev := rt.Legs[i-1]
			next := t.Add(rt.Transfer)
			if prev.To != l.From {
				it.Legs = append(it.Legs, core.Leg{Mode: core.LegWalk, From: core.Stop{Code: prev.To}, To: core.Stop{Code: l.From}, Start: t, End: next})
			}
			t = next
		}
		leg := core.Leg{
			Mode: l.Mode, Transit: true, RouteShortName: l.Service,
			From: core.Stop{Code: l.From, Name: l.From}, To: core.Stop{Code: l.To, Name: l.To},
			Start: t, End: t.Add(l.Ride), Distance: l.Dist,
		}
		for _, v := range l.Via {
			leg.Intermediate = append(leg.Intermediate, core.Stop{Code: v, Name: v})
		}
		it.Legs = append(it.Legs, leg)
		t = leg.End
	}
	end := t.Add(rt.WalkFrom)
	if rt.WalkFrom > 0 {
		last := rt.Legs[len(rt.Legs)-1]
		it.Legs = append(it.Legs, core.Leg{Mode: core.LegWalk, From: core.Stop{Code: last.To}, Start: t, End: end})
	}
	it.End = end
	it.Duration = end.Sub(start)
	it.Transfers = len(rt.Legs) - 1
	return it
}

// Key returns the route key of rt's itineraries.
func (rt Route) Key() string {
	it, _ := rt.NextRun(rt.First.Add(-rt.WalkTo))
	return core.RouteKey(it)
}
