package transitdata

import (
	"slices"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// The checkpoint stops' descriptions in LTA's data. Cross-border services
// cross the Causeway between them.
const (
	jbCheckpoint        = "Johor Bahru Checkpt"
	woodlandsCheckpoint = "W'lands Checkpt"
)

// markMalaysia finds LTA's bus stops in Malaysia. LTA lists the Johor
// stops of its cross-border services (160, 170, 170X and 950: Johor Bahru
// Checkpt, JB Sentral, Larkin), and their latitudes overlap Singapore's
// north coast, so they are found by route order instead: in each direction,
// the Johor Bahru checkpoint stops and the stops on the far side of them.
// 160 and 950 go across and come back, so a ride on them can start and end
// in Singapore and pass through Johor Bahru on the way.
func (d *Data) markMalaysia() {
	for service, dirs := range d.services {
		for _, dir := range dirs {
			inMalaysia := startsInMalaysia(dir)
			for _, s := range dir {
				atCheckpoint := s.description == jbCheckpoint
				if inMalaysia || atCheckpoint {
					d.malaysian[s.code] = true
					d.crossBorder[service] = true
				}
				if atCheckpoint {
					inMalaysia = !inMalaysia
				}
			}
		}
	}
}

// startsInMalaysia reports whether a direction reaches a Johor Bahru
// checkpoint before a Woodlands one: then it starts in Johor (170 from
// Larkin, 170X from JB Sentral).
func startsInMalaysia(dir direction) bool {
	for _, s := range dir {
		switch s.description {
		case jbCheckpoint:
			return true
		case woodlandsCheckpoint:
			return false
		}
	}
	return false
}

// InSingapore reports whether every ride of an enriched itinerary stays in
// Singapore:
//
//   - a bus ride is on an LTA service (not, say, Causeway Link's CW6) and
//     neither boards, alights nor passes a stop in Malaysia. A cross-border
//     ride whose stops could not be matched counts as leaving.
//   - a train ride boards and alights at LTA stations, which rules out the
//     RTS Link to Bukit Chagar.
//   - no other kind of ride is known to stay in Singapore.
func (d *Data) InSingapore(it core.Itinerary) bool {
	for _, l := range it.TransitLegs() {
		if !d.rideInSingapore(l) {
			return false
		}
	}
	return true
}

func (d *Data) rideInSingapore(l core.Leg) bool {
	switch l.Mode {
	case core.LegBus:
		if _, lta := d.services[l.RouteShortName]; !lta {
			return false
		}
		if l.From.Code == "" || l.To.Code == "" {
			return !d.crossBorder[l.RouteShortName]
		}
		return !slices.ContainsFunc(append([]core.Stop{l.From, l.To}, l.Intermediate...), func(s core.Stop) bool { return d.malaysian[s.Code] })
	case core.LegMRT, core.LegLRT:
		return l.From.Code != "" && l.To.Code != ""
	}
	return false
}
