package core

import (
	"time"

	"github.com/samber/lo"
)

// Leg modes as OneMap reports them. MRT is SUBWAY and LRT is TRAM on every
// line, so the mode filters key on these.
const (
	LegWalk   = "WALK"
	LegBus    = "BUS"
	LegSubway = "SUBWAY" // MRT
	LegTram   = "TRAM"   // LRT
)

// Stop is a boarding, alighting or intermediate stop.
//
// Code is OneMap's stopCode: a 5-digit bus stop code, or the station code of
// the line being ridden. Paya Lebar is CC9 on a CC leg and EW8 on an EW leg,
// so never infer a line from a stop code; read Leg.RouteShortName.
type Stop struct {
	Code string `json:"code,omitempty"`
	Name string `json:"name,omitempty"`
}

// Leg is one leg of an itinerary: a walk, or a ride on one bus, MRT or LRT
// service.
type Leg struct {
	Mode    string `json:"mode"`    // LegWalk, LegBus, LegSubway or LegTram
	Transit bool   `json:"transit"` // OneMap's transitLeg; false for walks
	// RouteShortName is the bus service or rail line ("158", "34A", "NE",
	// "PE"). It is a string because some services contain letters. Empty on
	// walk legs.
	RouteShortName string `json:"route_short_name,omitempty"`
	From           Stop   `json:"from"`
	To             Stop   `json:"to"`
	// Intermediate lists the stops passed without alighting. The train
	// disruption check matches affected stations against them.
	Intermediate []Stop    `json:"intermediate,omitempty"`
	Start        time.Time `json:"start"`
	End          time.Time `json:"end"`
	Distance     float64   `json:"distance"` // metres
}

// Itinerary is one way to make the trip, as OneMap returns it.
//
// Start is when the user leaves home, including the walk to the first stop:
// OneMap times that walk so the user reaches the stop just as the bus or train
// is due. That makes Start directly comparable between itineraries.
type Itinerary struct {
	Start        time.Time     `json:"start"`
	End          time.Time     `json:"end"`
	Duration     time.Duration `json:"duration"`
	WalkDistance float64       `json:"walk_distance"` // metres, all walk legs
	Transfers    int           `json:"transfers"`
	// OneMapFare is OneMap's own fare string, e.g. "1.86" or "info
	// unavailable". It is kept only to check computed fares against.
	OneMapFare string `json:"onemap_fare,omitempty"`
	Legs       []Leg  `json:"legs"`
}

// TransitLegs returns the bus, MRT and LRT legs, in travel order.
func (it Itinerary) TransitLegs() []Leg {
	return lo.Filter(it.Legs, func(l Leg, _ int) bool { return l.Transit })
}

// ArrivesBy reports whether the itinerary arrives at or before t.
func (it Itinerary) ArrivesBy(t time.Time) bool { return !it.End.After(t) }
