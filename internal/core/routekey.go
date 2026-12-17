package core

import (
	"fmt"
	"strings"

	"github.com/samber/lo"
)

// WalkOnlyKey is the route key of an itinerary with no transit leg.
const WalkOnlyKey = "WALK"

// RouteKey identifies an itinerary's route independently of its times, so
// that runs of the same route at different times can be grouped:
//
//	BUS:158:62071>62139|MRT:NE:NE12>NE17|LRT:PG:PTC>PE6
//
// It is the ordered list of transit legs, each as mode, line or service,
// boarding stop and alighting stop. That captures the services and lines,
// every interchange and the direction of travel (bus stops differ on
// opposite sides of a road; stop order gives a train's direction).
//
// A stop is written as its LTA code, or, when it has none, as its location
// rounded to 4 decimal places (about 11 m). Google gives a stop the same
// location in every answer, so either form is stable between runs.
//
// Left out on purpose: walk legs (they only join points already in the key)
// and times (they change between runs of one route).
func RouteKey(it Itinerary) string {
	legs := it.TransitLegs()
	if len(legs) == 0 {
		return WalkOnlyKey
	}
	return strings.Join(lo.Map(legs, func(l Leg, _ int) string { return legKey(l) }), "|")
}

// legKey writes one transit leg of a route key, e.g. "MRT:NE:NE12>NE17".
func legKey(l Leg) string {
	return l.Mode + ":" + l.RouteShortName + ":" + stopKey(l.From) + ">" + stopKey(l.To)
}

func stopKey(s Stop) string {
	if s.Code != "" {
		return s.Code
	}
	return fmt.Sprintf("%.4f,%.4f", s.LatLng.Lat, s.LatLng.Lng)
}

// KeyLeg is one transit leg read back from a route key.
type KeyLeg struct {
	Mode string // LegBus, LegMRT or LegLRT
	Line string // the bus service or rail line, e.g. "158", "NE"
	// From and To are the LTA codes of the boarding and alighting stops,
	// empty for a stop the key holds as a location.
	From, To string
}

// ParseRouteKey reads the transit legs back from a route key (RouteKey). A
// walk-only key has none; malformed parts are skipped.
func ParseRouteKey(key string) []KeyLeg {
	if key == WalkOnlyKey || key == "" {
		return nil
	}
	return lo.FilterMap(strings.Split(key, "|"), func(part string, _ int) (KeyLeg, bool) {
		fields := strings.SplitN(part, ":", 3)
		if len(fields) != 3 || fields[1] == "" {
			return KeyLeg{}, false
		}
		from, to, ok := strings.Cut(fields[2], ">")
		return KeyLeg{Mode: fields[0], Line: fields[1], From: keyCode(from), To: keyCode(to)}, ok
	})
}

// keyCode is a stop of a route key as an LTA code, or empty if the key holds
// its location ("1.3428,103.8797").
func keyCode(s string) string {
	if strings.Contains(s, ",") {
		return ""
	}
	return s
}
