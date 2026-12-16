package transitdata

import (
	"math"
	"strings"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// maxStopM is how far a router's stop may be from LTA's location for the
// same stop. Google's is usually within 5 m, but Tanah Merah Stn Exit 2 was
// 167 m off.
const maxStopM = 250

// matchBus fills in the LTA codes of a bus leg's stops and the stops it
// passes on the way, and replaces the router's distance with LTA's.
//
// Matching by distance alone fails: the stop across the road is often only
// 27-75 m away, and Google's location can be 167 m off. So only the stops
// the service calls at are considered, in each of its directions: the
// boarding stop is the one with Google's name, else the nearest; the
// alighting stop likewise, after it in the same direction. That also settles
// the direction. Google uses LTA's stop names exactly (18 of 19 in tests;
// the exception was "Punggol Interchange" for LTA's "Punggol Int", which the
// nearest-stop rule still matched).
//
// ok is false when the service is unknown or no direction fits; the leg is
// then left as it was.
func (d *Data) matchBus(l core.Leg) (core.Leg, bool) {
	var best *busMatch
	for _, dir := range d.services[l.RouteShortName] {
		if m, ok := matchDirection(dir, l.From, l.To); ok && m.better(best) {
			best = &m
		}
	}
	if best == nil {
		return l, false
	}
	board, alight := best.dir[best.board], best.dir[best.alight]
	l.From.Code, l.To.Code = board.code, alight.code
	l.Intermediate = toStops(best.dir[best.board+1 : best.alight])
	if km := alight.km - board.km; km >= 0 { // false when either is NaN
		l.Distance = math.Round(km * 1000)
	}
	return l, true
}

// busMatch is a boarding and an alighting stop in one direction.
type busMatch struct {
	dir           direction
	board, alight int
	names         int     // how many of the two matched by name
	offM          float64 // total distance from the router's locations
}

// better reports whether m beats other: more name matches, then closer.
func (m busMatch) better(other *busMatch) bool {
	if other == nil {
		return true
	}
	if m.names != other.names {
		return m.names > other.names
	}
	return m.offM < other.offM
}

func matchDirection(dir direction, from, to core.Stop) (busMatch, bool) {
	board, nameB, offB, ok := closestStop(dir, 0, from)
	if !ok {
		return busMatch{}, false
	}
	alight, nameA, offA, ok := closestStop(dir, board+1, to)
	if !ok {
		return busMatch{}, false
	}
	return busMatch{dir: dir, board: board, alight: alight, names: nameB + nameA, offM: offB + offA}, true
}

// closestStop finds s among dir's stops from index start: a stop with s's
// name within maxStopM, else the nearest within maxStopM. Ties keep the
// earlier stop, so a loop service boards at the start of the loop.
func closestStop(dir direction, start int, s core.Stop) (i, nameMatch int, offM float64, ok bool) {
	i = -1
	for j := start; j < len(dir); j++ {
		off := core.DistanceM(dir[j].latLng, s.LatLng)
		if off > maxStopM {
			continue
		}
		named := boolInt(sameStopName(dir[j].description, s.Name))
		if i < 0 || named > nameMatch || (named == nameMatch && off < offM) {
			i, nameMatch, offM = j, named, off
		}
	}
	return i, nameMatch, offM, i >= 0
}

func sameStopName(lta, router string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(lta), " "), strings.Join(strings.Fields(router), " "))
}

func toStops(stops []routeStop) []core.Stop {
	if len(stops) == 0 {
		return nil
	}
	out := make([]core.Stop, len(stops))
	for i, s := range stops {
		out[i] = core.Stop{Code: s.code, Name: s.description, LatLng: s.latLng}
	}
	return out
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
