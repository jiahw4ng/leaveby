package core

import (
	"context"
	"time"
)

// This file declares everything core needs from the outside world. Adapters
// (internal/google, internal/lta) implement these; coretest fakes them.

// Modes are the vehicle types a routing request allows.
type Modes struct {
	Bus, MRT, LRT bool
}

// All reports whether every mode is allowed.
func (m Modes) All() bool { return m.Bus && m.MRT && m.LRT }

// Query is one routing request. Exactly one of ArriveBy and DepartAt is set.
type Query struct {
	From, To LatLng
	// ArriveBy asks for runs arriving by then. The answer holds the latest
	// such run of each route the router prefers, and often earlier runs too.
	ArriveBy time.Time
	// DepartAt asks for runs leaving at or after then.
	DepartAt time.Time
	Modes    Modes
}

// At returns the query's time: ArriveBy, or DepartAt if ArriveBy is unset.
func (q Query) At() time.Time {
	if !q.ArriveBy.IsZero() {
		return q.ArriveBy
	}
	return q.DepartAt
}

// Router plans public transport itineraries (Google Routes API).
//
// Google returns up to 6 itineraries per request, mixing different routes
// and runs of the same route at different times, in no particular order. It
// may use modes the query does not allow and walk any distance, so core
// filters every answer itself. Its arrive-by answers can include runs that
// have already left; core drops those too.
type Router interface {
	Plan(ctx context.Context, q Query) ([]Itinerary, error)
}

// BusETA is one upcoming bus at a stop.
type BusETA struct {
	At   time.Time
	Live bool // LTA's Monitored == 1; false means the ETA is from the schedule
}

// BusArrivals reports upcoming buses at a stop (LTA Bus Arrival v3).
type BusArrivals interface {
	// Next returns up to 3 ETAs. An empty slice means no live data (LTA sends
	// nothing at all when a service is not running), not an error.
	Next(ctx context.Context, stopCode, service string) ([]BusETA, error)
}

// TrainDisruption is one affected line in a major train disruption.
type TrainDisruption struct {
	Line     string   // Train Service Alerts line code, e.g. NEL
	Stations []string // affected station codes, e.g. NE1, NE3
}

// TrainStatus is the current state of train services.
type TrainStatus struct {
	Disruptions []TrainDisruption // Status 2 only, one per affected line
	Messages    []string          // free-text advisories, shown as notes only
}

// TrainAlerts reports train service status (LTA Train Service Alerts).
type TrainAlerts interface {
	Status(ctx context.Context) (TrainStatus, error)
}

// Clock reports the current time. internal/clock provides real and fake ones.
type Clock interface {
	Now() time.Time
}
