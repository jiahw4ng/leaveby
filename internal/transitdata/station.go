package transitdata

import (
	"slices"
	"strings"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// linePrefixes maps a router's line name to the station code prefixes the
// line's stations can have. Google names MRT lines by their codes; the
// Changi Airport branch (CG) is ridden as part of the EW line, and the
// Circle Line extension (CE) as part of the CC line. The LRT lines are
// named PG (Punggol), SK (Sengkang) and BP (Bukit Panjang).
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
// For MRT legs within one line prefix, the stations passed are the ones
// numbered in between: NE12 to NE17 passes NE13-NE16. That is left out for
// LRT legs, whose loops make the order ambiguous, and across prefixes (EW4
// to CG1).
//
// ok is false when either station is unknown or ambiguous; the leg is then
// left as it was.
func (d *Data) matchStations(l core.Leg) (core.Leg, bool) {
	prefixes, known := linePrefixes[l.RouteShortName]
	if !known {
		prefixes = lo.Ternary(l.Mode == core.LegLRT, lrtPrefixes, mrtPrefixes)
	}
	from, ok1 := d.station(l.From.Name, prefixes)
	to, ok2 := d.station(l.To.Name, prefixes)
	if !ok1 || !ok2 {
		return l, false
	}
	l.From.Code, l.To.Code = from.code, to.code
	if l.Mode == core.LegMRT {
		l.Intermediate = d.between(from, to)
	}
	return l, true
}

// station finds the one station named name whose code has one of prefixes.
func (d *Data) station(name string, prefixes []string) (station, bool) {
	cands := lo.Filter(d.stations[normaliseStation(name)], func(s station, _ int) bool {
		return slices.Contains(prefixes, s.prefix)
	})
	if len(cands) != 1 {
		return station{}, false
	}
	return cands[0], true
}

// between returns the stations strictly between from and to on their line,
// in travel order, or nil when they are on different prefixes.
func (d *Data) between(from, to station) []core.Stop {
	if from.prefix != to.prefix || from.number == 0 || to.number == 0 {
		return nil
	}
	lo, hi := min(from.number, to.number), max(from.number, to.number)
	var out []core.Stop
	for _, s := range d.byPrefix[from.prefix] {
		if s.number > lo && s.number < hi {
			out = append(out, core.Stop{Code: s.code, Name: s.name})
		}
	}
	slices.SortFunc(out, func(a, b core.Stop) int { return newStation(a.Code, "").number - newStation(b.Code, "").number })
	if from.number > to.number {
		slices.Reverse(out)
	}
	if len(out) == 0 {
		return nil
	}
	return out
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
