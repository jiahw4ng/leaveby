package core

import (
	"context"
	"time"

	"github.com/samber/lo"
)

// fetchResult is the outcome of one routing request.
type fetchResult struct {
	answer      Answer      // the request and the runs still catchable
	itineraries []Itinerary // passing filters 2-4
	overWalk    []Itinerary // failing only on walking distance; see overWalkLimit
	err         error
}

// Answer is one routing request and the router's answer to it, less runs
// that had already left. A search keeps its answers so a later step asking
// the same question can reuse one instead of asking the router again.
type Answer struct {
	Query       Query       `json:"query"`
	Itineraries []Itinerary `json:"itineraries"`
}

// fetch makes one routing request and sorts the answer (see sortAnswer).
func (pl Planner) fetch(ctx context.Context, t trip, q Query) fetchResult {
	its, err := pl.Router.Plan(ctx, q)
	if err != nil {
		return fetchResult{answer: Answer{Query: q}, err: err}
	}
	return pl.sortAnswer(t, Answer{Query: q, Itineraries: its})
}

// sortAnswer sorts an answer into itineraries passing filters 2-4 and those
// failing only on walking distance. The rest are dropped, as are runs that
// left before now: an arrive-by answer can hold runs the user can no longer
// catch, and a reused answer runs that left since.
func (pl Planner) sortAnswer(t trip, a Answer) fetchResult {
	a.Itineraries = lo.Filter(a.Itineraries, catchableFrom(pl.Clock.Now()))
	return fetchResult{
		answer:      a,
		itineraries: lo.Filter(a.Itineraries, func(it Itinerary, _ int) bool { return PassesFilters(it, t.prefs) }),
		overWalk:    lo.Filter(a.Itineraries, func(it Itinerary, _ int) bool { return overWalkLimit(it, t.prefs) }),
	}
}

// reuseOrFetch answers q from answers if one asked it, and from the router
// otherwise.
func (pl Planner) reuseOrFetch(ctx context.Context, t trip, q Query, answers []Answer) fetchResult {
	if a, ok := lo.Find(answers, func(a Answer) bool { return sameQuery(a.Query, q) }); ok {
		return pl.sortAnswer(t, a)
	}
	return pl.fetch(ctx, t, q)
}

// sameQuery reports whether a and b ask the router the same question.
func sameQuery(a, b Query) bool {
	return a.From == b.From && a.To == b.To && a.Modes == b.Modes &&
		a.ArriveBy.Equal(b.ArriveBy) && a.DepartAt.Equal(b.DepartAt)
}

func catchableFrom(now time.Time) func(Itinerary, int) bool {
	return func(it Itinerary, _ int) bool { return !it.Start.Before(now) }
}
