package core

import (
	"context"
	"slices"
	"time"
)

const (
	// maxRefines caps the extra requests refine may make. In live tests one
	// was always enough; the cap keeps a misbehaving router from looping.
	maxRefines = 3
	// refineStep is how long after the latest departure found refine asks.
	refineStep = time.Minute
)

// refine checks for a departure later than the latest on-time one found,
// by asking about departures just after it.
//
// Google's arrive-by answer held the latest on-time run on every trip tested
// (16 Dec 2026), so this usually costs one request that finds nothing later.
// It stays because the answer is not guaranteed: it holds only the runs of
// the few routes Google prefers, and with OneMap a later on-time run was
// regularly missing (Serangoon to Punggol: a 14:35:49 walk to the NE train
// beat the 14:34:32 bus-then-NE run the search had found).
//
// So, until the cap: ask about departures refineStep after the latest
// on-time departure; if the answer holds a later on-time run, it becomes the
// latest and refine asks again; otherwise it stops. A failed request also
// stops it, keeping what the search already found.
//
// The last refine request asks about departures a minute after the latest
// departure that stands, which is UC04's question for the leave-latest
// route, so Fallback reuses its answer (see SearchResult.Answers).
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
		res := pl.fetch(ctx, t, t.departAt(latest.Start.Add(refineStep)))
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
	answers  []Answer    // every successful request, in order
}

func foundIn(r fetchResult) found {
	return found{}.add(r)
}

// add merges one more request's itineraries. A failed request adds nothing.
func (f found) add(r fetchResult) found {
	if r.err != nil {
		return f
	}
	return found{
		usable:   dedupe(slices.Concat(f.usable, r.itineraries)),
		overWalk: dedupe(slices.Concat(f.overWalk, r.overWalk)),
		answers:  append(slices.Clip(f.answers), r.answer),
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
