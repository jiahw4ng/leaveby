package transitdata

import (
	"cmp"
	"slices"
	"strings"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// linePrefixes maps a router's line name to the station code prefixes the
// line's stations can have. Google names MRT lines by their codes; the
// Changi Airport branch (CG) is ridden as part of the EW line, and the
// Circle Line extension (CE) as part of the CC line. The LRT systems are
// named BP (Bukit Panjang), SK (Sengkang) and PG (Punggol), each covering
// its loops (checked on live answers, 16 Dec 2026).
var linePrefixes = map[string][]string{
	"NS": {"NS"}, "EW": {"EW", "CG"}, "CG": {"CG", "EW"}, "NE": {"NE"},
	"CC": {"CC", "CE"}, "CE": {"CE", "CC"}, "DT": {"DT"}, "TE": {"TE"},
	"BP": {"BP"}, "PG": {"PTC", "PE", "PW"}, "SK": {"STC", "SE", "SW"},
}

// lrtPrefixes and mrtPrefixes are used when the line name is unknown.
var (
	lrtPrefixes = []string{"BP", "PTC", "PE", "PW", "STC", "SE", "SW"}
	mrtPrefixes = []string{"NS", "EW", "CG", "NE", "CC", "CE", "DT", "TE"}
)

// matchStations fills in the station codes of an MRT or LRT leg, matched by
// name among the stations of the leg's line. Paya Lebar is CC9 on a CC leg
// and EW8 on an EW leg.
//
// The stations passed are the ones numbered in between, within one line
// prefix: NE12 to NE17 passes NE13-NE16. Code order is not travel order
// everywhere: the Circle Line loop runs Bayfront (CC34) to Promenade (CC4),
// and the LRT lines are loops. So the result is kept only when it agrees
// with the router's stop count; otherwise the stations passed stay unknown.
//
// ok is false when either station is unknown or ambiguous; the leg is then
// left as it was.
func (d *Data) matchStations(l core.Leg) (core.Leg, bool) {
	find := d.stationOnLine
	prefixes, known := linePrefixes[l.RouteShortName]
	if !known {
		find, prefixes = d.uniqueStation, lo.Ternary(l.Mode == core.LegLRT, lrtPrefixes, mrtPrefixes)
	}
	from, ok1 := find(l.From.Name, prefixes)
	to, ok2 := find(l.To.Name, prefixes)
	if !ok1 || !ok2 {
		return l, false
	}
	l.From.Code, l.To.Code = from.code, to.code
	if via := d.between(from, to); l.StopCount > 0 && len(via) == l.StopCount-1 {
		l.Intermediate = via
	}
	return l, true
}

// uniqueStation finds the one station named name with any of prefixes, for
// a line the router named in a way linePrefixes does not know.
func (d *Data) uniqueStation(name string, prefixes []string) (station, bool) {
	cands := lo.Filter(d.stations[normaliseStation(name)], func(s station, _ int) bool {
		return slices.Contains(prefixes, s.prefix)
	})
	if len(cands) != 1 {
		return station{}, false
	}
	return cands[0], true
}

// stationOnLine finds the station named name with the first of a known
// line's prefixes that has one: on a CC leg, Bayfront is CC34 rather than
// CE1, its old code. Two such stations with the same prefix are ambiguous.
func (d *Data) stationOnLine(name string, prefixes []string) (station, bool) {
	named := d.stations[normaliseStation(name)]
	for _, p := range prefixes {
		cands := lo.Filter(named, func(s station, _ int) bool { return s.prefix == p })
		if len(cands) > 0 {
			return cands[0], len(cands) == 1
		}
	}
	return station{}, false
}

// between returns the stations strictly between from and to on their line,
// in travel order, or nil when there are none or they are on different
// prefixes.
func (d *Data) between(from, to station) []core.Stop {
	if from.prefix != to.prefix || from.number == 0 || to.number == 0 {
		return nil
	}
	low, high := min(from.number, to.number), max(from.number, to.number)
	via := lo.Filter(d.byPrefix[from.prefix], func(s station, _ int) bool { return s.number > low && s.number < high })
	if len(via) == 0 {
		return nil
	}
	slices.SortFunc(via, func(a, b station) int { return cmp.Compare(a.number, b.number) })
	if from.number > to.number {
		slices.Reverse(via)
	}
	return lo.Map(via, func(s station, _ int) core.Stop { return core.Stop{Code: s.code, Name: s.name} })
}

// StationNamed returns the full name of the station a place search names,
// "Jurong East MRT" for "jurong east"; ok is false if it names none. A name
// that is both an MRT and an LRT station, such as Punggol, gives the MRT. It
// is a core.StationLookup.
func (d *Data) StationNamed(query string) (fullName string, ok bool) {
	named := d.stations[normaliseStation(query)]
	if len(named) == 0 {
		return "", false
	}
	for _, s := range named {
		if slices.Contains(mrtPrefixes, s.prefix) {
			return s.name + " MRT", true
		}
	}
	return named[0].name + " LRT", true
}

// normaliseStation lowercases a station name and drops what routers add to
// it: "Serangoon", "SERANGOON MRT STATION" and "Serangoon Station" are the
// same.
func normaliseStation(name string) string {
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
	words = lo.Reject(words, func(w string, _ int) bool { return w == "station" || w == "mrt" || w == "lrt" })
	return strings.Join(words, " ")
}
