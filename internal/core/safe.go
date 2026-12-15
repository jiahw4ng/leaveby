package core

import (
	"context"
	"errors"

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
// The search pool usually holds that earlier run already. If not, it searches
// again for the earlier arrival and takes the chosen route's run there, or the
// leave-latest route if the chosen one did not come back. ok is false when
// there is no safe departure, e.g. the buffered arrival time has passed.
func (pl Planner) SafeDeparture(ctx context.Context, res SearchResult, routeKey string, from, to LatLng, p Prefs) (it Itinerary, ok bool, err error) {
	safeBy := res.ArriveBy.Add(-p.Buffer())
	if it, ok := latestRunOf(res.Pool, routeKey, safeBy); ok {
		return it, true, nil
	}

	again, err := pl.LatestDeparture(ctx, from, to, safeBy, p)
	switch {
	case errors.Is(err, ErrArrivalPassed):
		return Itinerary{}, false, nil
	case err != nil:
		return Itinerary{}, false, err
	}
	it, ok = chosenOrLatest(again.Routes, routeKey)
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
