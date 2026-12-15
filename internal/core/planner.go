package core

import (
	"errors"
	"time"
)

// ErrRoutingUnavailable means every routing request of a search failed, so
// the user should try again later (UC01 7c).
var ErrRoutingUnavailable = errors.New("routing service unavailable")

// Planner runs the planning algorithms. It holds no state of its own, so one
// Planner can serve every user concurrently.
type Planner struct {
	Router Router
	Clock  Clock
}

// trip is what every routing request of one search shares: the two ends,
// the user's preferences and the OneMap modes chosen from them.
type trip struct {
	from, to LatLng
	prefs    Prefs
	modes    modePlan
}

func newTrip(from, to LatLng, p Prefs) trip {
	return trip{from: from, to: to, prefs: p, modes: chooseMode(p)}
}

// notBefore returns t, or now if t is in the past. Requests for past
// departures would return runs the user can no longer catch.
func notBefore(now, t time.Time) time.Time {
	if t.Before(now) {
		return now
	}
	return t
}
