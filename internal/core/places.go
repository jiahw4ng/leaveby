package core

import (
	"math"
	"regexp"
	"slices"
	"strings"
)

// Place is a place search match: a name for display and the coordinates to
// route from.
type Place struct {
	Name       string `json:"name"`
	Address    string `json:"address,omitempty"`
	PostalCode string `json:"postal_code,omitempty"`
	LatLng     LatLng `json:"lat_lng"`
}

const (
	samePlaceM   = 20  // matches closer than this are the same place
	sameStationM = 600 // a station's per-line entries can be this far apart
)

var (
	// "PUNGGOL MRT STATION EXIT A", "BUANGKOK MRT STATION EXIT 1"
	exitRe = regexp.MustCompile(`^(.*\bSTATION)\s+EXIT\s+\w+$`)
	// "SERANGOON MRT STATION (NE12)", "DHOBY GHAUT MRT STATION (NS24 / NE6 / CC1)"
	codesRe = regexp.MustCompile(`^(.*\bSTATION)\s*\(([^)]*)\)$`)
	spaceRe = regexp.MustCompile(`\s+`)
	parenRe = regexp.MustCompile(`\([^)]*\)`)
)

// NarrowPlaces turns OneMap's raw, fuzzy search matches into the candidates
// UC07 offers, best first:
//
//  1. Station exits are dropped when their station is also a match.
//  2. A station's entries ("SERANGOON MRT STATION", "... (CC13)", "... (NE12)")
//     merge into one, named with all its codes.
//  3. Matches within 20 m of an earlier one are dropped.
//  4. Matches whose name equals the query, ignoring case, "STATION" and line
//     codes, come first; otherwise OneMap's order is kept.
//
// exact is true when exactly one candidate matches the query that way, e.g.
// "Punggol MRT" for PUNGGOL MRT STATION (NE17) and not PUNGGOL COAST.
func NarrowPlaces(query string, matches []Place) (cands []Place, exact bool) {
	// Stations present, by base name ("PUNGGOL MRT STATION").
	stations := map[string]bool{}
	for _, m := range matches {
		if base, _, ok := stationName(m.Name); ok {
			stations[base] = true
		}
	}

	type group struct {
		place Place
		base  string
		codes []string
	}
	var groups []*group
	for _, m := range matches {
		name := strings.ToUpper(strings.TrimSpace(m.Name))
		if sm := exitRe.FindStringSubmatch(name); sm != nil && stations[sm[1]] {
			continue // 1
		}
		base, codes, isStation := stationName(name)
		merged := false
		for _, g := range groups {
			d := distanceM(g.place.LatLng, m.LatLng)
			if isStation && g.base == base && d <= sameStationM { // 2
				g.codes = appendNew(g.codes, codes...)
				merged = true
				break
			}
			if d < samePlaceM { // 3
				merged = true
				break
			}
		}
		if merged {
			continue
		}
		g := &group{place: m}
		if isStation {
			g.base, g.codes = base, codes
		}
		groups = append(groups, g)
	}

	q := normalise(query)
	var exactOnes, rest []Place
	for _, g := range groups {
		p := g.place
		if g.base != "" {
			p.Name = g.base
			if len(g.codes) > 0 {
				p.Name += " (" + strings.Join(g.codes, " / ") + ")"
			}
		}
		if q != "" && normalise(p.Name) == q {
			exactOnes = append(exactOnes, p)
		} else {
			rest = append(rest, p)
		}
	}
	return append(exactOnes, rest...), len(exactOnes) == 1
}

// stationName splits "X STATION (A1 / B2)" into "X STATION" and its codes.
func stationName(name string) (base string, codes []string, ok bool) {
	name = strings.ToUpper(strings.TrimSpace(name))
	if sm := codesRe.FindStringSubmatch(name); sm != nil {
		for c := range strings.SplitSeq(sm[2], "/") {
			if c = strings.TrimSpace(c); c != "" {
				codes = append(codes, c)
			}
		}
		return strings.TrimSpace(sm[1]), codes, true
	}
	if strings.HasSuffix(name, " STATION") && !exitRe.MatchString(name) {
		return name, nil, true
	}
	return "", nil, false
}

// normalise upper-cases s and removes line codes and the word STATION, so
// "Punggol MRT" matches "PUNGGOL MRT STATION (NE17)".
func normalise(s string) string {
	s = strings.ToUpper(s)
	s = parenRe.ReplaceAllString(s, " ")
	s = strings.ReplaceAll(s, " STATION", " ")
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
}

func appendNew(dst []string, vals ...string) []string {
	for _, v := range vals {
		if !slices.Contains(dst, v) {
			dst = append(dst, v)
		}
	}
	return dst
}

// distanceM is the great-circle distance in metres.
func distanceM(a, b LatLng) float64 {
	const r = 6371000.0
	rad := math.Pi / 180
	dLat := (b.Lat - a.Lat) * rad
	dLng := (b.Lng - a.Lng) * rad
	h := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(a.Lat*rad)*math.Cos(b.Lat*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * r * math.Asin(math.Sqrt(h))
}
