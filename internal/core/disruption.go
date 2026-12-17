package core

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/samber/lo"
)

// The train disruption check (design: Train disruption check). A trip is
// affected by a major disruption (Status 2) on a line it rides, at a station
// it boards, passes or alights at. Where the stations passed are unknown, any
// affected station on the line counts: that can re-route needlessly, but
// never misses a disruption. Direction is ignored, for the same reason.

// alertLines maps a rail leg's line (Google's short name) to Train Service
// Alerts' line code.
var alertLines = map[string]string{
	"EW": "EWL", "CG": "EWL",
	"NS": "NSL",
	"NE": "NEL",
	"CC": "CCL", "CE": "CCL",
	"DT": "DTL",
	"TE": "TEL",
	"BP": "BPL",
	"SK": "STL",
	"PG": "PTL",
}

// renamedStations maps codes Train Service Alerts may still use to the
// codes legs carry: LTA's station file lists Bayfront and Marina Bay under
// the old Circle Line Extension codes.
var renamedStations = map[string]string{"CE1": "CC34", "CE2": "CC33"}

// railLeg is a rail leg as the check sees it: its line, and the stations it
// boards, passes and alights at, if they are known.
type railLeg struct {
	line     string // Train Service Alerts' code, e.g. NEL
	stations []string
	known    bool
}

// affectedBy returns the first disruption in s that affects one of legs.
func affectedBy(s TrainStatus, legs []railLeg) (TrainDisruption, bool) {
	for _, d := range s.Disruptions {
		hit := lo.Map(d.Stations, func(code string, _ int) string { return lo.CoalesceOrEmpty(renamedStations[code], code) })
		for _, l := range legs {
			if l.line == d.Line && (!l.known || lo.Some(l.stations, hit)) {
				return d, true
			}
		}
	}
	return TrainDisruption{}, false
}

// planRailLegs reads a saved trip's rail legs from its route key and its
// stored stations. A leg's stations are those of plan.RailStations from its
// boarding to its alighting station. Nothing stored between the two means
// the stations passed were unknown (transitdata drops them on loops), unless
// the codes say the ride is one stop.
func planRailLegs(p TripPlan) []railLeg {
	var legs []railLeg
	for _, k := range ParseRouteKey(p.RouteKey) {
		if k.Mode != LegMRT && k.Mode != LegLRT {
			continue
		}
		l := railLeg{line: alertLines[k.Line]}
		i, j := slices.Index(p.RailStations, k.From), slices.Index(p.RailStations, k.To)
		if k.From != "" && k.To != "" && i >= 0 && j > i {
			l.stations = p.RailStations[i : j+1]
			l.known = j > i+1 || adjacent(k.From, k.To)
		}
		legs = append(legs, l)
	}
	return legs
}

// itineraryRailLegs reads an itinerary's rail legs. Their stations are known
// when every stop has a code and the stops passed agree with the stop count.
func itineraryRailLegs(it Itinerary) []railLeg {
	var legs []railLeg
	for _, leg := range it.Legs {
		if leg.Mode != LegMRT && leg.Mode != LegLRT {
			continue
		}
		stops := slices.Concat([]Stop{leg.From}, leg.Intermediate, []Stop{leg.To})
		codes := lo.Map(stops, func(s Stop, _ int) string { return s.Code })
		known := !slices.Contains(codes, "") && leg.StopCount > 0 && len(leg.Intermediate) == leg.StopCount-1
		legs = append(legs, railLeg{line: alertLines[leg.RouteShortName], stations: codes, known: known})
	}
	return legs
}

// adjacent reports whether two station codes are consecutive on one line,
// "NE12" and "NE13", so a ride between them passes no station.
func adjacent(a, b string) bool {
	pa, na, okA := splitCode(a)
	pb, nb, okB := splitCode(b)
	return okA && okB && pa == pb && (na-nb == 1 || nb-na == 1)
}

// splitCode splits "NE12" into "NE" and 12.
func splitCode(code string) (prefix string, n int, ok bool) {
	i := strings.IndexFunc(code, unicode.IsDigit)
	if i <= 0 {
		return "", 0, false
	}
	n, err := strconv.Atoi(code[i:])
	return code[:i], n, err == nil
}

// lineNotes are the advisories in s that name a line the legs ride, such as
// a minor delay on the NEL: shown with the alert, never a reason to
// re-route.
func lineNotes(s TrainStatus, legs []railLeg) []string {
	lines := lo.Uniq(lo.FilterMap(legs, func(l railLeg, _ int) (string, bool) { return l.line, l.line != "" }))
	return lo.Filter(s.Messages, func(m string, _ int) bool {
		return lo.SomeBy(lines, func(line string) bool { return strings.Contains(m, line) })
	})
}
