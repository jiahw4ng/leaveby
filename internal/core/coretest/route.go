package coretest

import (
	"time"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// Leg is one transit leg of a fake route.
type Leg struct {
	Mode    string        // core.LegBus, core.LegSubway or core.LegTram
	Service string        // routeShortName, e.g. "158" or "NE"
	From    string        // boarding stopCode
	To      string        // alighting stopCode
	Via     []string      // intermediate stopCodes
	Ride    time.Duration // time on board
	Dist    float64       // metres
}

// Route is a fake route with a regular timetable: its first transit leg
// departs at First, First+Every, ... up to Last. Later legs follow with a
// fixed Transfer gap (walk plus wait), so every run takes the same time.
//
// A route with no Legs is walk-only: it can start at any requested time and
// takes WalkTo, like OneMap's late-night walking routes.
type Route struct {
	Legs     []Leg
	First    time.Time     // first boarding time at the first stop
	Last     time.Time     // last boarding time; zero means no last run
	Every    time.Duration // headway
	WalkTo   time.Duration // home to the first stop
	WalkFrom time.Duration // last stop to the destination
	Transfer time.Duration // gap between consecutive transit legs
	Walk     float64       // total walking distance, metres
	Fare     string        // OneMap fare string, optional
}

// Key returns the core route key of every run of rt.
func (rt Route) Key() string {
	it, _ := rt.NextRun(rt.First.Add(-rt.WalkTo))
	return core.RouteKey(it)
}

// NextRun returns the first run that leaves home at or after t. ok is false
// once the last run has gone.
func (rt Route) NextRun(t time.Time) (it core.Itinerary, ok bool) {
	if len(rt.Legs) == 0 {
		return rt.walkOnly(t), true
	}
	board, ok := rt.nextBoarding(t.Add(rt.WalkTo))
	if !ok {
		return core.Itinerary{}, false
	}
	return rt.run(board), true
}

// servedBy reports whether a request in this OneMap mode can return rt: bus
// requests return bus-only routes, rail requests MRT/LRT-only routes.
func (rt Route) servedBy(mode core.Mode) bool {
	return lo.EveryBy(rt.Legs, func(l Leg) bool {
		switch mode {
		case core.ModeBus:
			return l.Mode == core.LegBus
		case core.ModeRail:
			return l.Mode == core.LegSubway || l.Mode == core.LegTram
		default:
			return true
		}
	})
}

// nextBoarding returns the first timetabled boarding at or after earliest.
func (rt Route) nextBoarding(earliest time.Time) (time.Time, bool) {
	board := rt.First
	if board.Before(earliest) {
		if rt.Every <= 0 {
			return time.Time{}, false // a single run, already gone
		}
		headways := (earliest.Sub(board) + rt.Every - 1) / rt.Every // round up
		board = board.Add(headways * rt.Every)
	}
	if !rt.Last.IsZero() && board.After(rt.Last) {
		return time.Time{}, false
	}
	return board, true
}

// walkOnly builds the walk-only itinerary leaving at start.
func (rt Route) walkOnly(start time.Time) core.Itinerary {
	end := start.Add(rt.WalkTo)
	return core.Itinerary{
		Start: start, End: end, Duration: end.Sub(start),
		WalkDistance: rt.Walk, OneMapFare: rt.Fare,
		Legs: []core.Leg{{Mode: core.LegWalk, Start: start, End: end, Distance: rt.Walk}},
	}
}

// run builds the itinerary that boards the first transit leg at board,
// shaped like OneMap's: walk, ride, [walk], ride, ..., walk.
func (rt Route) run(board time.Time) core.Itinerary {
	start := board.Add(-rt.WalkTo)
	legs, alight := rt.transitLegs(board)
	end := alight.Add(rt.WalkFrom)

	if rt.WalkTo > 0 {
		legs = append([]core.Leg{walk("", rt.Legs[0].From, start, board)}, legs...)
	}
	if rt.WalkFrom > 0 {
		legs = append(legs, walk(rt.Legs[len(rt.Legs)-1].To, "", alight, end))
	}
	return core.Itinerary{
		Start: start, End: end, Duration: end.Sub(start),
		WalkDistance: rt.Walk, Transfers: len(rt.Legs) - 1, OneMapFare: rt.Fare,
		Legs: legs,
	}
}

// transitLegs lays the transit legs out from board, with a transfer gap
// between each, and returns them with the time of the last alighting. As in
// OneMap, a transfer gets a walk leg only when the stop code changes.
func (rt Route) transitLegs(board time.Time) ([]core.Leg, time.Time) {
	var legs []core.Leg
	t := board
	for i, l := range rt.Legs {
		if i > 0 {
			prev, next := rt.Legs[i-1], t.Add(rt.Transfer)
			if prev.To != l.From {
				legs = append(legs, walk(prev.To, l.From, t, next))
			}
			t = next
		}
		legs = append(legs, l.ride(t))
		t = t.Add(l.Ride)
	}
	return legs, t
}

// ride builds the core leg for l boarding at t.
func (l Leg) ride(t time.Time) core.Leg {
	return core.Leg{
		Mode: l.Mode, Transit: true, RouteShortName: l.Service,
		From: stop(l.From), To: stop(l.To),
		Intermediate: stops(l.Via),
		Start:        t, End: t.Add(l.Ride), Distance: l.Dist,
	}
}

func walk(from, to string, start, end time.Time) core.Leg {
	return core.Leg{Mode: core.LegWalk, From: core.Stop{Code: from}, To: core.Stop{Code: to}, Start: start, End: end}
}

func stop(code string) core.Stop { return core.Stop{Code: code, Name: code} }

// stops converts stop codes, leaving none as nil like the OneMap parser does.
func stops(codes []string) []core.Stop {
	if len(codes) == 0 {
		return nil
	}
	return lo.Map(codes, func(code string, _ int) core.Stop { return stop(code) })
}
