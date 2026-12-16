package core

import (
	"regexp"
	"strings"

	"github.com/samber/lo"
)

// Parsing of OneMap's place names, as search returns them in upper case.

// stationName is a station's name without line codes, upper case, e.g.
// "SERANGOON MRT STATION". Empty means "not a station".
type stationName string

// withCodes appends line codes: "SERANGOON MRT STATION (CC13 / NE12)".
func (s stationName) withCodes(codes []string) string {
	if len(codes) == 0 {
		return string(s)
	}
	return string(s) + " (" + strings.Join(codes, " / ") + ")"
}

var (
	// exitRe matches an exit entry, capturing its station:
	// "PUNGGOL MRT STATION EXIT A", "PUNGGOL COAST MRT STATION EXIT 1".
	exitRe = regexp.MustCompile(`^(.*\bSTATION)\s+EXIT\s+\w+$`)
	// codesRe matches a station listed with line codes, capturing the name
	// and the codes: "SERANGOON MRT STATION (NE12)",
	// "DHOBY GHAUT MRT STATION (NS24 / NE6 / CC1)".
	codesRe = regexp.MustCompile(`^(.*\bSTATION)\s*\(([^)]*)\)$`)
	parenRe = regexp.MustCompile(`\([^)]*\)`)
	spaceRe = regexp.MustCompile(`\s+`)
)

// parseStation splits a station entry into its name and line codes. A name
// with no "STATION" suffix, or an exit, is not a station: st is empty.
func parseStation(name string) (st stationName, codes []string) {
	name = upper(name)
	if sm := codesRe.FindStringSubmatch(name); sm != nil {
		return stationName(strings.TrimSpace(sm[1])), splitCodes(sm[2])
	}
	if strings.HasSuffix(name, " STATION") && !exitRe.MatchString(name) {
		return stationName(name), nil
	}
	return "", nil
}

// exitOf returns the station of an exit entry; ok is false for anything else.
func exitOf(name string) (st stationName, ok bool) {
	sm := exitRe.FindStringSubmatch(upper(name))
	if sm == nil {
		return "", false
	}
	return stationName(sm[1]), true
}

// splitCodes splits "NS24 / NE6 / CC1" into its codes.
func splitCodes(s string) []string {
	return lo.Compact(lo.Map(strings.Split(s, "/"), func(c string, _ int) string { return strings.TrimSpace(c) }))
}

// normaliseName makes a query and a place name comparable: upper case, line
// codes and the word STATION removed, spaces collapsed. "Punggol MRT" and
// "PUNGGOL MRT STATION (NE17)" both become "PUNGGOL MRT".
func normaliseName(s string) string {
	s = parenRe.ReplaceAllString(upper(s), " ")
	s = strings.ReplaceAll(s+" ", " STATION ", " ")
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
}

func upper(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }
