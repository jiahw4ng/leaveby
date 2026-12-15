// Package core holds LeaveBy's planning logic. It does no I/O: routing, live
// transport data and the clock all come in through interfaces, so every
// algorithm can be tested against fakes.
package core

import (
	"context"
	"time"
)

// LatLng is a WGS84 coordinate.
type LatLng struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// Mode is the OneMap routing mode sent with a request.
type Mode string

const (
	ModeTransit Mode = "transit" // TRANSIT,WALK
	ModeBus     Mode = "bus"     // BUS,WALK
	ModeRail    Mode = "rail"    // TRAM,RAIL,SUBWAY,... (includes LRT)
)

// Leg modes as OneMap reports them.
const (
	LegWalk   = "WALK"
	LegBus    = "BUS"
	LegSubway = "SUBWAY" // MRT
	LegTram   = "TRAM"   // LRT
)

// Prefs are the user's routing preferences (users table, UC05).
type Prefs struct {
	BusOn     bool   `json:"bus_on"`
	MRTOn     bool   `json:"mrt_on"`
	LRTOn     bool   `json:"lrt_on"`
	MaxWalkM  int    `json:"max_walk_m"`
	BufferMin int    `json:"buffer_min"`
	FareType  string `json:"fare_type"`
}

// DefaultPrefs are the preferences of a new user.
func DefaultPrefs() Prefs {
	return Prefs{BusOn: true, MRTOn: true, LRTOn: true, MaxWalkM: 1000, BufferMin: 10, FareType: "adult"}
}

// AllModesOn reports whether bus, MRT and LRT are all on.
func (p Prefs) AllModesOn() bool { return p.BusOn && p.MRTOn && p.LRTOn }

// WithAllModes returns p with every mode turned on.
func (p Prefs) WithAllModes() Prefs {
	p.BusOn, p.MRTOn, p.LRTOn = true, true, true
	return p
}

// Buffer returns the user's buffer as a duration.
func (p Prefs) Buffer() time.Duration { return time.Duration(p.BufferMin) * time.Minute }

// Stop is a boarding, alighting or intermediate stop. Code is OneMap's
// stopCode: a bus stop code or the station code of the line being ridden.
type Stop struct {
	Code string `json:"code,omitempty"`
	Name string `json:"name,omitempty"`
}

// Leg is one leg of an itinerary.
type Leg struct {
	Mode           string    `json:"mode"`    // WALK, BUS, SUBWAY or TRAM
	Transit        bool      `json:"transit"` // OneMap's transitLeg
	RouteShortName string    `json:"route_short_name,omitempty"`
	From           Stop      `json:"from"`
	To             Stop      `json:"to"`
	Intermediate   []Stop    `json:"intermediate,omitempty"`
	Start          time.Time `json:"start"`
	End            time.Time `json:"end"`
	Distance       float64   `json:"distance"` // metres
}

// Itinerary is one OneMap itinerary. Start is when the user leaves, including
// the walk to the first stop.
type Itinerary struct {
	Start        time.Time     `json:"start"`
	End          time.Time     `json:"end"`
	Duration     time.Duration `json:"duration"`
	WalkDistance float64       `json:"walk_distance"` // metres
	Transfers    int           `json:"transfers"`
	OneMapFare   string        `json:"onemap_fare,omitempty"` // as given, e.g. "1.86" or "info unavailable"; kept for comparison only
	Legs         []Leg         `json:"legs"`
}

// TransitLegs returns the itinerary's bus, MRT and LRT legs, in order.
func (it Itinerary) TransitLegs() []Leg {
	var out []Leg
	for _, l := range it.Legs {
		if l.Transit {
			out = append(out, l)
		}
	}
	return out
}

// Router plans public transport itineraries (OneMap routing).
type Router interface {
	// Plan returns at most 3 itineraries departing at or after departAt.
	Plan(ctx context.Context, from, to LatLng, departAt time.Time, mode Mode) ([]Itinerary, error)
}

// BusETA is one live or scheduled bus arrival.
type BusETA struct {
	At   time.Time
	Live bool // Monitored == 1; false means the ETA comes from the schedule
}

// BusArrivals reports upcoming buses at a stop (LTA Bus Arrival v3).
type BusArrivals interface {
	// Next returns up to 3 ETAs. An empty slice means no live data, not an error.
	Next(ctx context.Context, stopCode, service string) ([]BusETA, error)
}

// Disruption is one affected line in a major train disruption.
type Disruption struct {
	Line     string   // Train Service Alerts line code, e.g. NEL
	Stations []string // affected station codes, e.g. NE1, NE3
}

// TrainStatus is the current state of train services.
type TrainStatus struct {
	Disruptions []Disruption // Status 2 only, one per affected line
	Messages    []string     // free-text advisories, shown as notes only
}

// TrainAlerts reports train service status (LTA Train Service Alerts).
type TrainAlerts interface {
	Status(ctx context.Context) (TrainStatus, error)
}

// Clock reports the current time.
type Clock interface {
	Now() time.Time
}
