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

const metresPerKm = 1000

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
// A service can call at two stops of the same name: 160 calls at W'lands
// Checkpt 46101 on its way to Johor Bahru and at 46109, 53 m away, on its way
// back. Between stops that tie on name, the alighting stop the router's stop
// count points at wins over the nearer one.
//
// ok is false when the service is unknown or no direction fits; the leg is
// then left as it was.
func (d *Data) matchBus(l core.Leg) (core.Leg, bool) {
	var best *busMatch
	for _, dir := range d.services[l.RouteShortName] {
		if m, ok := matchDirection(dir, l); ok && m.better(best) {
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
		l.Distance = math.Round(km * metresPerKm)
	}
	return l, true
}

// busMatch is a boarding and an alighting stop in one direction.
type busMatch struct {
	dir           direction
	board, alight int
	score
}

// score ranks a candidate stop, or a pair of them: more name matches first,
// then agreement with the router's stop count, then the shorter total
// distance from the router's locations.
type score struct {
	names, counts int
	offM          float64
}

func (s score) beats(o score) bool {
	if s.names != o.names {
		return s.names > o.names
	}
	if s.counts != o.counts {
		return s.counts > o.counts
	}
	return s.offM < o.offM
}

func (s score) plus(o score) score {
	return score{s.names + o.names, s.counts + o.counts, s.offM + o.offM}
}

// better reports whether m beats other.
func (m busMatch) better(other *busMatch) bool { return other == nil || m.beats(other.score) }

func matchDirection(dir direction, l core.Leg) (busMatch, bool) {
	board, sb, ok := closestStop(dir, 0, l.From, -1)
	if !ok {
		return busMatch{}, false
	}
	want := -1 // the alighting index the stop count gives
	if l.StopCount > 0 {
		want = board + l.StopCount
	}
	alight, sa, ok := closestStop(dir, board+1, l.To, want)
	if !ok {
		return busMatch{}, false
	}
	return busMatch{dir: dir, board: board, alight: alight, score: sb.plus(sa)}, true
}

// closestStop finds s among dir's stops from index start, within maxStopM:
// the best by score, where index want (if not -1) counts as agreeing with
// the stop count. Ties keep the earlier stop, so a loop service boards at
// the start of the loop.
func closestStop(dir direction, start int, s core.Stop, want int) (i int, best score, ok bool) {
	i = -1
	for j := start; j < len(dir); j++ {
		off := core.DistanceM(dir[j].latLng, s.LatLng)
		if off > maxStopM {
			continue
		}
		sc := score{names: boolInt(sameStopName(dir[j].description, s.Name)), counts: boolInt(j == want), offM: off}
		if i < 0 || sc.beats(best) {
			i, best = j, sc
		}
	}
	return i, best, i >= 0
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
