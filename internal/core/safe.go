package core

import (
	"context"
	"errors"
	"time"
)

// SafeDeparture returns the chosen route's latest run that arrives by the
// arrival time minus the user's buffer. Public transport runs at fixed times,
// so the buffer is applied to the arrival, never subtracted from the latest
// departure.
//
// The search pool usually holds that run already. If not, it searches again
// for the earlier arrival and takes the chosen route's run, or the
// leave-latest route if the chosen one is absent. ok is false when no safe
// departure exists, e.g. the earlier arrival has already passed.
func (pl Planner) SafeDeparture(ctx context.Context, res SearchResult, routeKey string, from, to LatLng, p Prefs) (it Itinerary, ok bool, err error) {
	safeBy := res.ArriveBy.Add(-p.Buffer())
	if it, ok := latestRunOf(res.Pool, routeKey, safeBy); ok {
		return it, true, nil
	}

	again, err := pl.LatestDeparture(ctx, from, to, safeBy, p)
	if errors.Is(err, ErrArrivalPassed) {
		return Itinerary{}, false, nil
	}
	if err != nil {
		return Itinerary{}, false, err
	}
	for _, r := range again.Routes {
		if RouteKey(r) == routeKey {
			return r, true, nil
		}
	}
	if len(again.Routes) > 0 {
		return again.Routes[0], true, nil // leave latest
	}
	return Itinerary{}, false, nil
}

// latestRunOf returns the latest run of routeKey in pool arriving by arriveBy.
func latestRunOf(pool []Itinerary, routeKey string, arriveBy time.Time) (Itinerary, bool) {
	var best Itinerary
	found := false
	for _, it := range pool {
		if it.End.After(arriveBy) || RouteKey(it) != routeKey {
			continue
		}
		if !found || it.Start.After(best.Start) {
			best, found = it, true
		}
	}
	return best, found
}
