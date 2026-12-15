package core

import (
	"strings"

	"github.com/samber/lo"
)

// WalkOnlyKey is the route key of an itinerary with no transit leg.
const WalkOnlyKey = "WALK"

// RouteKey identifies an itinerary's route independently of its times, so
// that runs of the same route at different times can be grouped:
//
//	BUS:158:62071>62139|SUBWAY:NE:NE12>NE17|TRAM:PE:PTC>PE6
//
// It is the ordered list of transit legs, each as mode, routeShortName,
// boarding stopCode and alighting stopCode. That captures the services and
// lines, every interchange and the direction of travel (bus stops differ on
// opposite sides of a road; stop order gives a train's direction).
//
// Left out on purpose: walk legs (they only join points already in the key),
// and tripId, stopIndex and times (they change between runs of one route).
func RouteKey(it Itinerary) string {
	legs := it.TransitLegs()
	if len(legs) == 0 {
		return WalkOnlyKey
	}
	return strings.Join(lo.Map(legs, func(l Leg, _ int) string { return legKey(l) }), "|")
}

// legKey writes one transit leg of a route key, e.g. "SUBWAY:NE:NE12>NE17".
func legKey(l Leg) string {
	return l.Mode + ":" + l.RouteShortName + ":" + l.From.Code + ">" + l.To.Code
}
