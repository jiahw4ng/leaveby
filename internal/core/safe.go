package core

import (
	"context"
	"fmt"
	"slices"

	"github.com/samber/lo"
)

// SafeDeparture returns the run to take to arrive with the user's buffer to
// spare: the chosen route's latest run arriving by the arrival time minus the
// buffer (design: Safe departure).
//
// The buffer is applied to the arrival, never subtracted from the latest
// departure: public transport runs at fixed times, so "10 minutes earlier"
// usually means waiting for the same bus.
//
// The search's pool holds that run when the buffer is small: Google's
// arrive-by answer includes a few earlier runs (10 min on Bugis to Senja,
// not 30). Otherwise it makes one arrive-by request for the earlier arrival
// and takes the chosen route's run there, or the leave-latest route if the
// chosen one did not come back. One request is enough: an arrive-by answer
// holds the latest runs arriving by then, and a run the router leaves out
// only makes the safe departure earlier, which is the safe side. The search's
// other requests (from now, refine) serve the latest departure and the
// no-route message, not this.
//
// ok is false when there is no safe departure, e.g. the buffered arrival
// time has passed. err is ErrRoutingUnavailable if the request fails.
func (pl Planner) SafeDeparture(ctx context.Context, res SearchResult, routeKey string, from, to LatLng, p Prefs) (it Itinerary, ok bool, err error) {
	safeBy := res.ArriveBy.Add(-p.Buffer())
	if it, ok := latestRunOf(res.Pool, routeKey, safeBy); ok {
		return it, true, nil
	}
	if !safeBy.After(pl.Clock.Now()) {
		return Itinerary{}, false, nil
	}

	t := newTrip(from, to, p)
	again := pl.fetch(ctx, t, t.arriveBy(safeBy))
	if again.err != nil {
		return Itinerary{}, false, fmt.Errorf("%w: %w", ErrRoutingUnavailable, again.err)
	}
	it, ok = chosenOrLatest(latestPerRoute(dedupe(slices.Concat(res.Pool, again.itineraries)), safeBy), routeKey)
	return it, ok, nil
}

// chosenOrLatest picks routeKey's run from routes (latest first), falling
// back to the route that leaves latest.
func chosenOrLatest(routes []Itinerary, routeKey string) (Itinerary, bool) {
	if chosen, ok := lo.Find(routes, func(r Itinerary) bool { return RouteKey(r) == routeKey }); ok {
		return chosen, true
	}
	return lo.First(routes)
}
