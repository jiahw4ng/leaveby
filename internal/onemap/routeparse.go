package onemap

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// routeResponse is the part of OneMap's routing response LeaveBy reads (an
// OpenTripPlanner 2 plan). Paging fields (metadata, page cursors) are left
// out on purpose: OneMap does not support paging and their values are
// inconsistent.
type routeResponse struct {
	Error string `json:"error"`
	Plan  *struct {
		Itineraries []itineraryJSON `json:"itineraries"`
	} `json:"plan"`
}

type itineraryJSON struct {
	Duration     int64     `json:"duration"`  // seconds: walkTime + transitTime + waitingTime
	StartTime    int64     `json:"startTime"` // Unix milliseconds
	EndTime      int64     `json:"endTime"`
	WalkDistance float64   `json:"walkDistance"` // metres
	Transfers    int       `json:"transfers"`
	Fare         string    `json:"fare"` // "1.86", or "info unavailable"
	Legs         []legJSON `json:"legs"`
}

type legJSON struct {
	Mode       string `json:"mode"` // WALK, BUS, SUBWAY (MRT) or TRAM (LRT)
	TransitLeg bool   `json:"transitLeg"`
	// RouteShortName is consistent ("158", "NE", "PE"); "route" varies
	// ("SMRT BUS 67", "PUNGGOL LRT SYSTEM"), so it is not read.
	RouteShortName    string     `json:"routeShortName"`
	StartTime         int64      `json:"startTime"`
	EndTime           int64      `json:"endTime"`
	Distance          float64    `json:"distance"`
	From              stopJSON   `json:"from"`
	To                stopJSON   `json:"to"`
	IntermediateStops []stopJSON `json:"intermediateStops"`
}

// stopJSON is a stop. stopCode is used, never stopId: every stopId carries
// the same meaningless "FERRY:" prefix.
type stopJSON struct {
	Name     string `json:"name"`
	StopCode string `json:"stopCode"`
}

// ParseRoute converts a OneMap routing response into core itineraries. An
// empty list means OneMap found no route.
func ParseRoute(body []byte) ([]core.Itinerary, error) {
	var r routeResponse
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, fmt.Errorf("onemap: parse route: %w", err)
	}
	if r.Error != "" {
		return nil, fmt.Errorf("onemap: route: %s", r.Error)
	}
	if r.Plan == nil {
		return nil, errors.New("onemap: route: response has no plan")
	}
	return lo.Map(r.Plan.Itineraries, func(it itineraryJSON, _ int) core.Itinerary { return it.toCore() }), nil
}

func (it itineraryJSON) toCore() core.Itinerary {
	return core.Itinerary{
		Start:        fromUnixMs(it.StartTime),
		End:          fromUnixMs(it.EndTime),
		Duration:     time.Duration(it.Duration) * time.Second,
		WalkDistance: it.WalkDistance,
		Transfers:    it.Transfers,
		OneMapFare:   it.Fare,
		Legs:         lo.Map(it.Legs, func(l legJSON, _ int) core.Leg { return l.toCore() }),
	}
}

// toCore converts a leg. Walk legs keep only their ends: OneMap's walks carry
// a route name and intermediate stops that mean nothing for them.
func (l legJSON) toCore() core.Leg {
	leg := core.Leg{
		Mode:     l.Mode,
		Transit:  l.TransitLeg,
		From:     l.From.toCore(),
		To:       l.To.toCore(),
		Start:    fromUnixMs(l.StartTime),
		End:      fromUnixMs(l.EndTime),
		Distance: l.Distance,
	}
	if l.TransitLeg {
		leg.RouteShortName = l.RouteShortName
		leg.Intermediate = stopsToCore(l.IntermediateStops)
	}
	return leg
}

func (s stopJSON) toCore() core.Stop { return core.Stop{Code: s.StopCode, Name: s.Name} }

// stopsToCore converts stops, leaving none as nil so it is omitted from the
// stored itinerary JSON.
func stopsToCore(stops []stopJSON) []core.Stop {
	if len(stops) == 0 {
		return nil
	}
	return lo.Map(stops, func(s stopJSON, _ int) core.Stop { return s.toCore() })
}
