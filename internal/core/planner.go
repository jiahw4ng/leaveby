package core

import (
	"errors"
	"fmt"
	"time"
)

// ErrRoutingUnavailable means the routing request a search depends on
// failed, so the user should try again later (UC01 7c).
var ErrRoutingUnavailable = errors.New("routing service unavailable")

// routingUnavailable wraps a failed request's error in ErrRoutingUnavailable.
func routingUnavailable(err error) error { return fmt.Errorf("%w: %w", ErrRoutingUnavailable, err) }

// Planner runs the planning algorithms. It holds no state of its own, so one
// Planner can serve every user concurrently.
type Planner struct {
	Router Router
	Clock  Clock
}

// trip is what every routing request of one search shares: the two ends and
// the user's preferences.
type trip struct {
	from, to LatLng
	prefs    Prefs
}

func newTrip(from, to LatLng, p Prefs) trip { return trip{from: from, to: to, prefs: p} }

// arriveBy is the query for runs of t arriving by at.
func (t trip) arriveBy(at time.Time) Query {
	return Query{From: t.from, To: t.to, ArriveBy: at, Modes: t.prefs.Modes()}
}

// departAt is the query for runs of t leaving at or after at.
func (t trip) departAt(at time.Time) Query {
	return Query{From: t.from, To: t.to, DepartAt: at, Modes: t.prefs.Modes()}
}
