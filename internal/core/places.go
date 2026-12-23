package core

import "github.com/samber/lo"

// Place is a resolved place: a name for display and the coordinates to route
// from (UC07).
type Place struct {
	Name       string `json:"name"`
	Address    string `json:"address,omitempty"`
	PostalCode string `json:"postal_code,omitempty"`
	LatLng     LatLng `json:"lat_lng"`
	// SavedID is the SavedPlace this is, or 0.
	SavedID int64 `json:"saved_id,omitempty"`
}

// SavedPlace is a place the user saved under a label, such as "Work" (UC10).
// Its Place's SavedID is ID.
type SavedPlace struct {
	ID    int64
	Label string
	Place Place
}

// SamePlace reports whether a and b are one place: the same saved place, or
// points within 20 m, too close for a trip between them.
func SamePlace(a, b Place) bool {
	return a.SavedID != 0 && a.SavedID == b.SavedID || DistanceM(a.LatLng, b.LatLng) < samePlaceM
}

const (
	// samePlaceM: places closer than this are one place, listed or picked
	// twice.
	samePlaceM = 20
	// sameStationM: a station's per-line entries can be this far apart
	// (Serangoon's CC13 and NE12 are about 120 m apart, and its general
	// entry 300 m from NE12).
	sameStationM = 600
	// maxSameName is how many candidates with one name stay near the top.
	maxSameName = 2
)

// NarrowPlaces turns OneMap's raw, fuzzy search matches into the candidates
// UC07 offers, best first.
//
// OneMap lists each station several times over: once per MRT line, plus once per
// station exit. Left alone, "Punggol MRT" gives 8 matches with Punggol Coast first, and
// UC07 would ask for more detail on almost every station name. So:
//
//  1. Exits are dropped when their station is also a match.
//  2. Matches are ranked (rankPlace): first those whose name equals the
//     query, ignoring case, "STATION" and line codes; then MRT and LRT
//     stations; then names whose initials are the query, or that start with
//     it; and last, places people
//     rarely travel to. Equals keep OneMap's order.
//  3. A station's per-line entries merge into one, named with all its codes.
//     For example, "Serangoon MRT" becomes "SERANGOON MRT STATION (CC13 / NE12)".
//  4. Matches within 20 m of an earlier one are dropped. Step 2 comes first so
//     that this never drops the place the user named: WOODLANDS CHECKPOINT is
//     15 m from its BLK C, which OneMap lists earlier.
//  5. From the third on, candidates sharing a name move to the end. A name can
//     belong to a whole estate: "East Coast Park" is first of all a dozen
//     houses in Siglap, which would hide the park.
//
// exact is true when exactly one candidate equals the query that way, e.g.
// "Punggol MRT" for PUNGGOL MRT STATION (NE17), so UC07 can confirm it alone.
// It is false if the query also names a station: "Jalan Besar" is a road, but
// more likely means JALAN BESAR MRT STATION.
func NarrowPlaces(query string, matches []Place) (cands []Place, exact bool) {
	matches = dropExitsOfListedStations(matches)
	matches = sortByRank(query, matches)
	cands = lo.Map(mergeSamePlaces(matches), func(c *candidate, _ int) Place { return c.place() })
	ranks := lo.CountValuesBy(cands, func(p Place) int { return rankPlace(query, p) })
	return repeatedNamesLast(cands), ranks[rankExact] == 1 && ranks[rankNamedStation] == 0
}

// candidate is a match being merged with the matches that denote the same
// place.
type candidate struct {
	match   Place
	station stationName // zero unless the match is a station
	codes   []string    // every line code seen for the station
	// platforms holds the coordinates of the station's entries that carry
	// line codes ("SERANGOON MRT STATION (NE12)"): points at its lines,
	// unlike its plain entry, which is the building's address point.
	platforms []LatLng
}

func newCandidate(m Place) *candidate {
	st, codes := parseStation(m.Name)
	c := &candidate{match: m, station: st, codes: codes}
	if len(codes) > 0 {
		c.platforms = []LatLng{m.LatLng}
	}
	return c
}

// sameStation reports whether c and o are entries of one station.
func (c *candidate) sameStation(o *candidate) bool {
	return c.station != "" && c.station == o.station && DistanceM(c.match.LatLng, o.match.LatLng) <= sameStationM
}

// samePlace reports whether o duplicates c: the same station, or any match
// within samePlaceM.
func (c *candidate) samePlace(o *candidate) bool {
	return c.sameStation(o) || DistanceM(c.match.LatLng, o.match.LatLng) < samePlaceM
}

// absorb merges a duplicate into c: for the same station, its line codes and
// platform coordinates; otherwise nothing, as it is the same place twice.
func (c *candidate) absorb(o *candidate) {
	if c.sameStation(o) {
		c.codes = lo.Uniq(append(c.codes, o.codes...))
		c.platforms = append(c.platforms, o.platforms...)
	}
}

// place returns the merged candidate. A station is named "X STATION (A1 /
// B2)" and placed at the midpoint of its line entries, which is close to
// every platform whichever line the user takes.
//
// Its plain entry is not used when line entries exist: it is the building's
// address point, which can sit hundreds of metres from the platforms.
// Serangoon's is at NEX, 315 m from NE12, and routing from it made OneMap
// suggest a one-stop bus ride to the NE line instead of walking to it.
func (c *candidate) place() Place {
	p := c.match
	if c.station == "" {
		return p
	}
	p.Name = c.station.withCodes(c.codes)
	if len(c.platforms) > 0 {
		p.LatLng = midpoint(c.platforms)
	}
	return p
}

// dropExitsOfListedStations is step 1. An exit is kept when its station is
// not a match, since it is then the only way to find that station.
func dropExitsOfListedStations(matches []Place) []Place {
	listed := lo.Keyify(lo.FilterMap(matches, func(m Place, _ int) (stationName, bool) {
		st, _ := parseStation(m.Name)
		return st, st != ""
	}))
	return lo.Reject(matches, func(m Place, _ int) bool {
		st, isExit := exitOf(m.Name)
		_, stationListed := listed[st]
		return isExit && stationListed
	})
}

// mergeSamePlaces is steps 3 and 4: each match either merges into the first
// earlier candidate for the same place, or starts a new candidate.
func mergeSamePlaces(matches []Place) []*candidate {
	var cands []*candidate
	for _, m := range matches {
		c := newCandidate(m)
		if prev, found := lo.Find(cands, c.samePlace); found {
			prev.absorb(c)
			continue
		}
		cands = append(cands, c)
	}
	return cands
}

// repeatedNamesLast is step 5.
func repeatedNamesLast(cands []Place) []Place {
	seen := map[string]int{}
	first, repeats := lo.FilterReject(cands, func(p Place, _ int) bool {
		seen[p.Name]++
		return seen[p.Name] <= maxSameName
	})
	return append(first, repeats...)
}
