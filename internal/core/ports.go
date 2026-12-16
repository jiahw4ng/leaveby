package core

import (
	"context"
	"time"
)

// This file declares everything core needs from the outside world. Adapters
// (internal/onemap, internal/lta) implement these; coretest fakes them.

// Mode is the OneMap routing mode sent with a request. OneMap expands each
// into a set of leg modes, so the choice decides which routes can come back
// (see chooseMode).
type Mode string

const (
	ModeTransit Mode = "transit" // TRANSIT,WALK: bus, MRT and LRT
	ModeBus     Mode = "bus"     // BUS,WALK
	ModeRail    Mode = "rail"    // TRAM,RAIL,SUBWAY,...: MRT and LRT
)

// Router plans public transport itineraries (OneMap routing).
//
// OneMap doesn't support arrive-by requests, so the router only searches forwards. It
// returns, for each of up to 3 routes it prefers, a run departing at or after
// departAt; it may leave routes or runs out from one call to the next.
type Router interface {
	Plan(ctx context.Context, from, to LatLng, departAt time.Time, mode Mode) ([]Itinerary, error)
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
