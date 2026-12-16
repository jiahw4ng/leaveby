package core

import (
	"context"
	"time"
)

const (
	// maxRefines caps the extra requests refine may make. In live tests one
	// was always enough; the cap keeps a misbehaving answer from looping.
	maxRefines = 3
	// refineStep is how long after the latest departure found refine asks.
	refineStep = time.Minute
)

// refine looks for a departure later than the latest on-time one the search
// found, by asking OneMap about departures just after it
//
// It is needed because each OneMap answer holds only its few preferred
// routes, not every run, so a later run that still arrives on time can be
// missing from every answer of the search. Live examples: Serangoon to
// Punggol, where the search found a bus-then-NE run leaving 14:34:32 but a
// walk to the same NE train leaving 14:35:49 also works; and Bartley to
// Oasis, where asking for runs after 12:22:58 skipped the CC run leaving
// 12:27:02 and arriving on time. In both, one question "what leaves 1 minute
// after the latest departure?" returned the later run.
//
// So, until the cap: ask about departures `refineStep` after the latest
// on-time departure; if the answer holds a later on-time run, it becomes the
// latest and refine asks again; otherwise it stops. A failed request also
// stops it, keeping what the search already found.
//
// The overall latest departure is refined: the "leave latest" option. When
// nothing within the walking limit is on time, the latest over-walk run is
// refined instead, since Plan will offer those (PlanWalkExceeds).
func (pl Planner) refine(ctx context.Context, t trip, arriveBy time.Time, f found) found {
	for range maxRefines {
		latest, ok := f.latestOnTime(arriveBy)
		if !ok {
			return f // nothing on time: nothing to improve on
		}
		res := pl.fetch(ctx, t, latest.Start.Add(refineStep))
		if res.err != nil {
			return f
		}
		f = f.add(res)
		if next, _ := f.latestOnTime(arriveBy); !next.Start.After(latest.Start) {
			return f // no later on-time run: the latest departure stands
		}
	}
	return f
}

// found is a search's deduplicated pools of itineraries.
type found struct {
	usable   []Itinerary // passing filters 2-4
	overWalk []Itinerary // failing only on walking distance
}

func foundIn(results []fetchResult) found {
	return found{usable: dedupe(itinerariesOf(results)), overWalk: dedupe(overWalkOf(results))}
}

// add merges one more request's itineraries.
func (f found) add(r fetchResult) found {
	return found{
		usable:   dedupe(append(f.usable, r.itineraries...)),
		overWalk: dedupe(append(f.overWalk, r.overWalk...)),
	}
}

// latestOnTime is the latest on-time departure among the usable itineraries,
// or among the over-walk ones if no usable one is on time.
func (f found) latestOnTime(arriveBy time.Time) (Itinerary, bool) {
	if it, ok := latestDeparture(f.usable, arriveBy); ok {
		return it, true
	}
	return latestDeparture(f.overWalk, arriveBy)
}
