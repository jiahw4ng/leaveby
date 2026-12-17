package core

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAffectedBy(t *testing.T) {
	disrupted := func(line string, stations ...string) TrainStatus {
		return TrainStatus{Disruptions: []TrainDisruption{{Line: line, Stations: stations}}}
	}
	tests := []struct {
		name   string
		plan   TripPlan
		status TrainStatus
		want   bool
	}{
		{
			"a station passed",
			TripPlan{RouteKey: "MRT:NE:NE12>NE17", RailStations: []string{"NE12", "NE13", "NE14", "NE15", "NE16", "NE17"}},
			disrupted("NEL", "NE14"), true,
		},
		{
			"the alighting station",
			TripPlan{RouteKey: "MRT:NE:NE12>NE17", RailStations: []string{"NE12", "NE13", "NE14", "NE15", "NE16", "NE17"}},
			disrupted("NEL", "NE17", "NE18"), true,
		},
		{
			"beyond the ride",
			TripPlan{RouteKey: "MRT:NE:NE12>NE17", RailStations: []string{"NE12", "NE13", "NE14", "NE15", "NE16", "NE17"}},
			disrupted("NEL", "NE1", "NE3"), false,
		},
		{
			"an old Circle Line code in the alert",
			TripPlan{RouteKey: "MRT:CC:CC33>CC34", RailStations: []string{"CC33", "CC34"}},
			disrupted("CCL", "CE1"), true,
		},
		{
			"stations passed unknown on a loop: any station on the line counts",
			TripPlan{RouteKey: "MRT:CC:CC34>CC4", RailStations: []string{"CC34", "CC4"}},
			disrupted("CCL", "CC1"), true,
		},
		{
			"a one-stop ride passes nothing",
			TripPlan{RouteKey: "MRT:NE:NE12>NE13", RailStations: []string{"NE12", "NE13"}},
			disrupted("NEL", "NE1"), false,
		},
		{
			"an unmatched station: any station on the line counts",
			TripPlan{RouteKey: "LRT:PG:PTC>1.4050,103.9020", RailStations: []string{"PTC"}},
			disrupted("PTL", "PE7"), true,
		},
		{
			"the Changi branch is on the EWL",
			TripPlan{RouteKey: "MRT:CG:EW4>CG2", RailStations: []string{"EW4", "CG1", "CG2"}},
			disrupted("EWL", "CG1"), true,
		},
		{
			"minor delays never count",
			TripPlan{RouteKey: "MRT:NE:NE12>NE17", RailStations: []string{"NE12", "NE17"}},
			TrainStatus{Messages: []string{"NEL: minor delay"}},
			false,
		},
		{
			"buses only",
			TripPlan{RouteKey: "BUS:158:62071>62139"},
			disrupted("NEL", "NE14"), false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, got := affectedBy(tc.status, planRailLegs(tc.plan))
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestItineraryRailLegs(t *testing.T) {
	st := func(code string) Stop { return Stop{Code: code} }
	known := Itinerary{Legs: []Leg{{Mode: LegMRT, Transit: true, RouteShortName: "NE", From: st("NE12"), To: st("NE14"), Intermediate: []Stop{st("NE13")}, StopCount: 2}}}
	unknown := Itinerary{Legs: []Leg{{Mode: LegMRT, Transit: true, RouteShortName: "CC", From: st("CC34"), To: st("CC4"), StopCount: 4}}}
	off := TrainStatus{Disruptions: []TrainDisruption{{Line: "NEL", Stations: []string{"NE1"}}}}
	_, hit := affectedBy(off, itineraryRailLegs(known))
	assert.False(t, hit)
	_, hit = affectedBy(TrainStatus{Disruptions: []TrainDisruption{{Line: "CCL", Stations: []string{"CC1"}}}}, itineraryRailLegs(unknown))
	assert.True(t, hit, "the stops passed disagree with the stop count, so any CCL station counts")
}

func TestParseRouteKey(t *testing.T) {
	assert.Equal(t, []KeyLeg{
		{Mode: LegBus, Line: "158", From: "62071", To: "62139"},
		{Mode: LegMRT, Line: "NE", From: "NE12", To: ""},
	}, ParseRouteKey("BUS:158:62071>62139|MRT:NE:NE12>1.4024,103.9126|junk"))
	assert.Empty(t, ParseRouteKey(WalkOnlyKey))
}
