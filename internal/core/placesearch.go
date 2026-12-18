package core

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"
)

// PlaceSearcher looks up places by name, postal code or address (OneMap).
type PlaceSearcher interface {
	// Search returns the best raw matches and how many were found in all,
	// which can be more than it returns.
	Search(ctx context.Context, query string) (places []Place, found int, err error)
}

// PlaceMatches are the places found for a query (UC07 2).
type PlaceMatches struct {
	Candidates []Place // best first
	// Exact is true when the first candidate alone is what the query names:
	// see NarrowPlaces.
	Exact bool
	// More is true when the search found matches it did not return, so the
	// candidates are incomplete.
	More bool
}

// StationLookup returns the full name of the MRT or LRT station a query names,
// "Jurong East MRT" for "jurong east"; ok is false if it names none.
// transitdata.Data.StationNamed is one.
type StationLookup func(query string) (fullName string, ok bool)

// FindPlaces searches for a place and narrows the matches. It searches again
// in two cases:
//
//   - A query that finds nothing is respelled the way OneMap lists places.
//   - A query that names a station, when the station is not among the
//     matches, is also searched by the station's full name: "jurong east"
//     has 83 matches, and the station is not on the pages read.
//
// A nil stations skips the second.
func FindPlaces(ctx context.Context, s PlaceSearcher, stations StationLookup, query string) (PlaceMatches, error) {
	matches, found, err := s.Search(ctx, query)
	if err != nil {
		return PlaceMatches{}, err
	}
	if respelled := respellQuery(query); len(matches) == 0 && respelled != query {
		query = respelled
		if matches, found, err = s.Search(ctx, query); err != nil {
			return PlaceMatches{}, err
		}
	}
	more := found > len(matches)
	matches = append(matches, missingStation(ctx, s, stations, query, matches)...)
	cands, exact := NarrowPlaces(query, matches)
	return PlaceMatches{Candidates: cands, Exact: exact, More: more}, nil
}

// missingStation searches for the station the query names, unless it is
// already a match. The station is a bonus: if its search fails, the matches
// there are still answer the query.
func missingStation(ctx context.Context, s PlaceSearcher, stations StationLookup, query string, matches []Place) []Place {
	if stations == nil {
		return nil
	}
	fullName, ok := stations(query)
	if !ok || slices.ContainsFunc(matches, func(p Place) bool { return isStationNamed(query, p) }) {
		return nil
	}
	found, _, err := s.Search(ctx, fullName)
	if err != nil {
		return nil
	}
	return found
}

// isStationNamed reports whether p is a station the query names, with or
// without "MRT" or "LRT".
func isStationNamed(query string, p Place) bool {
	rank := rankPlace(query, p)
	return isRailStation(p.Name) && (rank == rankExact || rank == rankNamedStation)
}

var (
	// blockRe matches "blk 216B" and "block 216B", capturing the number's
	// first digit. "BLK A" is left alone: OneMap has names like that.
	blockRe = regexp.MustCompile(`(?i)\bbl(?:oc)?k\.?\s*(\d)`)
	nusRe   = regexp.MustCompile(`(?i)\bnus\b`)
)

// respellQuery rewrites what OneMap is known not to understand: "blk" before
// a block number finds nothing, and neither does "nus" for the many
// buildings listed under the university's full name.
//
// It is for queries that found nothing. Others are better as typed: "nus
// computing" finds one place, its full spelling 8.
func respellQuery(query string) string {
	query = blockRe.ReplaceAllString(query, "$1")
	return nusRe.ReplaceAllString(query, "national university of singapore")
}

// Ranks of a candidate, best first.
const (
	rankExact        = iota // its name equals the query
	rankNamedStation        // the station the query names: PUNGGOL MRT STATION for "punggol"
	rankStation             // another MRT or LRT station
	rankInitials            // its initials are the query: SINGAPORE GENERAL HOSPITAL for "sgh"
	rankPrefix              // its name starts with the query
	rankOther
	rankMinor // somewhere people rarely travel to
)

// minorWords mark places people rarely travel to, or that sit beside a place
// they more likely mean.
var minorWords = []string{
	"PUMP SUMP", "PUMPING STATION", "VIADUCT", "FLYOVER", "TAXI STAND",
	"CAR PARK", "CARPARK", "NURSERY", "FIRE POST", "BUS TERMINAL",
}

// rankPlace ranks p as an answer to query. OneMap gives no popularity or
// score, and sorts each page by name, so this goes by the name alone.
func rankPlace(query string, p Place) int {
	q, name := normaliseName(query), normaliseName(p.Name)
	switch {
	case q == "":
		return rankOther
	case name == q:
		return rankExact
	case isMinor(q, name):
		return rankMinor
	case isRailStation(p.Name) && (name == q+" MRT" || name == q+" LRT"):
		return rankNamedStation
	case isRailStation(p.Name):
		return rankStation
	case initials(name) == q:
		return rankInitials
	case strings.HasPrefix(name, q):
		return rankPrefix
	default:
		return rankOther
	}
}

// initials returns the first letter of each word of name: "SGH" for
// "SINGAPORE GENERAL HOSPITAL".
func initials(name string) string {
	var b strings.Builder
	for _, word := range strings.Fields(name) {
		b.WriteByte(word[0])
	}
	return b.String()
}

// isMinor reports whether name has a minor word that the query does not ask
// for. Both are normalised.
func isMinor(q, name string) bool {
	return slices.ContainsFunc(minorWords, func(w string) bool {
		return strings.Contains(name, w) && !strings.Contains(q, w)
	})
}

// sortByRank sorts places best first, keeping the order of equals.
func sortByRank(query string, places []Place) []Place {
	return slices.SortedStableFunc(slices.Values(places), func(a, b Place) int {
		return cmp.Compare(rankPlace(query, a), rankPlace(query, b))
	})
}
