package core

import "github.com/samber/lo"

// OneMap enforces none of the user's limits reliably (it ignores
// maxWalkDistance, and after the last train returns multi-kilometre walks), so
// core checks every itinerary itself after each call. Filter 1, the planning
// horizon, runs before any call; see CheckHorizon.

// PassesFilters applies itinerary filters 2-4:
//
//  2. A walk-only itinerary counts only if its walk is within the maximum
//     (after the last bus OneMap offers e.g. a 6.9 km walk).
//  3. The total walk must be within the user's maximum.
//  4. Every transit leg must be on a mode the user has on.
func PassesFilters(it Itinerary, p Prefs) bool {
	return withinWalkLimit(it, p) && PassesModeFilter(it, p)
}

// PassesModeFilter applies filter 4 alone. The search also uses it to decide
// whether a transit request left anything usable (see fetch).
func PassesModeFilter(it Itinerary, p Prefs) bool {
	return lo.EveryBy(it.TransitLegs(), func(l Leg) bool { return p.allowsLegMode(l.Mode) })
}

// withinWalkLimit covers filters 2 and 3. They reduce to one test, since a
// walk-only itinerary's walk is its whole walking distance.
func withinWalkLimit(it Itinerary, p Prefs) bool {
	return it.WalkDistance <= float64(p.MaxWalkM)
}

// overWalkLimit reports whether an itinerary fails only on walking: it rides
// bus, MRT or LRT on modes the user has on, but walks further than their
// maximum. Such routes are not offered by default, but when nothing else is
// on time the user is told and may take one (see PlanWalkExceeds).
//
// Walk-only itineraries never qualify: a 6.9 km walk is not a public
// transport route, however late it is.
func overWalkLimit(it Itinerary, p Prefs) bool {
	return len(it.TransitLegs()) > 0 && PassesModeFilter(it, p) && !withinWalkLimit(it, p)
}
