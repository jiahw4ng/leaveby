package core

import (
	"time"

	"github.com/samber/lo"
)

// TripPlan is what a saved trip keeps of its chosen run (design: Storing
// trips): the route key, LTA station codes and times worked out from the run,
// but none of the router's itinerary, whose terms forbid storing it.
type TripPlan struct {
	RouteKey        string    `json:"route_key"`
	LatestDeparture time.Time `json:"latest_departure"`
	// SafeDeparture is zero when no run arrives with the buffer to spare, or
	// it could not be checked.
	SafeDeparture time.Time `json:"safe_departure"`
	// FirstBoardAt is the planned boarding of the first bus or train; for a
	// walk-only route, the departure. The walk to the first stop is
	// FirstBoardAt minus LatestDeparture.
	FirstBoardAt time.Time `json:"first_board_at"`
	// BoardDeadline is the latest the first bus can be boarded and keep the
	// plan (design: Rechecks). Zero unless the first ride is a bus.
	BoardDeadline time.Time `json:"board_deadline"`
	// RailStations are the LTA codes of the stations the MRT and LRT rides
	// board at, pass and alight at, in order, for the disruption check.
	RailStations []string `json:"rail_stations"`
}

// NewTripPlan works out what a trip keeps of run it, the chosen route's latest
// on-time run, for arrival by arriveBy. safe is the safe departure, or zero.
func NewTripPlan(it Itinerary, routeKey string, arriveBy, safe time.Time) TripPlan {
	p := TripPlan{
		RouteKey:        routeKey,
		LatestDeparture: it.Start,
		SafeDeparture:   safe,
		FirstBoardAt:    it.Start,
		RailStations:    railStations(it),
	}
	first, ok := lo.Find(it.Legs, func(l Leg) bool { return l.Transit })
	if ok {
		p.FirstBoardAt = first.Start
	}
	p.BoardDeadline = boardDeadline(it, arriveBy)
	return p
}

// boardDeadline is the planned boarding of the first bus plus the slack after
// it: the wait at the next boarding (its start, less the bus's arrival and
// any walk between), or, if the bus is the last ride, the time to spare
// before arriveBy. Zero if the first ride is not a bus.
func boardDeadline(it Itinerary, arriveBy time.Time) time.Time {
	_, i, ok := lo.FindIndexOf(it.Legs, func(l Leg) bool { return l.Transit })
	if !ok || it.Legs[i].Mode != LegBus {
		return time.Time{}
	}
	bus := it.Legs[i]
	var walks time.Duration
	for _, l := range it.Legs[i+1:] {
		if l.Transit {
			return bus.Start.Add(max(l.Start.Sub(bus.End)-walks, 0))
		}
		walks += l.End.Sub(l.Start)
	}
	return bus.Start.Add(max(arriveBy.Sub(it.End), 0))
}

// railStations lists the station codes of it's MRT and LRT rides, without
// repeats: a station where two rides meet appears once.
func railStations(it Itinerary) []string {
	var codes []string
	for _, l := range it.Legs {
		if l.Mode != LegMRT && l.Mode != LegLRT {
			continue
		}
		for _, st := range append(append([]Stop{l.From}, l.Intermediate...), l.To) {
			if st.Code != "" {
				codes = append(codes, st.Code)
			}
		}
	}
	return lo.Uniq(codes)
}
