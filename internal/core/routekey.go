package core

import "strings"

// WalkOnlyKey is the route key of an itinerary with no transit leg.
const WalkOnlyKey = "WALK"

// RouteKey identifies an itinerary's route independently of its times. It is
// the ordered list of transit legs, each written as mode, routeShortName,
// boarding stopCode and alighting stopCode:
//
//	BUS:158:62071>62139|SUBWAY:NE:NE12>NE17|TRAM:PE:PTC>PE6
//
// Walk legs, tripId, stopIndex and times are left out: they either sit between
// points already in the key or change between runs of the same route.
func RouteKey(it Itinerary) string {
	var b strings.Builder
	for _, l := range it.Legs {
		if !l.Transit {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('|')
		}
		b.WriteString(l.Mode)
		b.WriteByte(':')
		b.WriteString(l.RouteShortName)
		b.WriteByte(':')
		b.WriteString(l.From.Code)
		b.WriteByte('>')
		b.WriteString(l.To.Code)
	}
	if b.Len() == 0 {
		return WalkOnlyKey
	}
	return b.String()
}
