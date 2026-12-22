package core

import (
	"time"

	"github.com/samber/lo"
)

// Leg modes. The router adapter maps its own vehicle types to these; a
// transit leg of any other mode (a ferry, say) keeps the adapter's name for
// it and never passes the mode filter.
const (
	LegWalk = "WALK"
	LegBus  = "BUS"
	LegMRT  = "MRT"
	LegLRT  = "LRT"
)

// Stop is a boarding, alighting or intermediate stop.
//
// Code is LTA's: a 5-digit bus stop code, or the station code of the line
// being ridden. Paya Lebar is CC9 on a CC leg and EW8 on an EW leg, so never
// infer a line from a stop code; read Leg.RouteShortName. Code is empty when
// the stop could not be matched to LTA's data; LatLng is always set.
type Stop struct {
	Code   string `json:"code,omitempty"`
	Name   string `json:"name,omitempty"`
	LatLng LatLng `json:"lat_lng"`
}

// Leg is one leg of an itinerary: a walk, or a ride on one bus, MRT or LRT
// service.
type Leg struct {
	Mode    string `json:"mode"`    // LegWalk, LegBus, LegMRT or LegLRT
	Transit bool   `json:"transit"` // false for walks
	// RouteShortName is the bus service or rail line ("158", "34A", "NE",
	// "PE"). It is a string because some services contain letters. Empty on
	// walk legs.
	RouteShortName string `json:"route_short_name,omitempty"`
	From           Stop   `json:"from"`
	To             Stop   `json:"to"`
	// Intermediate lists the stops passed without alighting. The train
	// disruption check matches affected stations against them.
	Intermediate []Stop `json:"intermediate,omitempty"`
	// StopCount is how many stops the ride calls at after boarding, the
	// alighting stop included, as the router reports it; 0 if unknown. It
	// checks Intermediate, which must hold StopCount-1 stops.
	StopCount int       `json:"stop_count,omitempty"`
	Start     time.Time `json:"start"`
	End       time.Time `json:"end"`
	// Distance is in metres, as the router measured it, except on a bus
	// leg matched to LTA's stops: then it is LTA's route distance between
	// them (BusRoutes), the distance fares are charged on.
	Distance float64 `json:"distance"`
	// Path is the leg's line for the route map: Google encoded polylines,
	// in travel order. A walk merged from several of Google's steps has one
	// per step. Empty unless the router was asked for polylines (see
	// google.Client.Polylines). Google's terms allow drawing it on a Google
	// map only.
	Path []string `json:"path,omitempty"`
}

// Itinerary is one way to make the trip.
//
// Start is when the user leaves home, including the walk to the first stop:
// the walk is timed so the user reaches the stop just as the bus or train is
// due. That makes Start directly comparable between itineraries.
type Itinerary struct {
	Start        time.Time     `json:"start"`
	End          time.Time     `json:"end"`
	Duration     time.Duration `json:"duration"`
	WalkDistance float64       `json:"walk_distance"` // metres, all walk legs
	Transfers    int           `json:"transfers"`
	Legs         []Leg         `json:"legs"`
}

// TransitLegs returns the bus, MRT and LRT legs, in travel order.
func (it Itinerary) TransitLegs() []Leg {
	return lo.Filter(it.Legs, func(l Leg, _ int) bool { return l.Transit })
}

// ArrivesBy reports whether the itinerary arrives at or before t.
func (it Itinerary) ArrivesBy(t time.Time) bool { return !it.End.After(t) }
