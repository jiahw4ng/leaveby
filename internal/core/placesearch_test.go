package core_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// fakeSearch answers from a table and records the queries it got.
type fakeSearch struct {
	places  map[string][]core.Place
	found   int // total found, when more than returned
	err     error
	queries []string
}

func (f *fakeSearch) Search(_ context.Context, query string) ([]core.Place, int, error) {
	f.queries = append(f.queries, query)
	ps := f.places[query]
	return ps, max(f.found, len(ps)), f.err
}

func TestFindPlaces_RespellsAQueryThatFindsNothing(t *testing.T) {
	for query, respelled := range map[string]string{
		"blk 123 ang mo kio ave 3":   "123 ang mo kio ave 3",
		"Block 123 ang mo kio ave 3": "123 ang mo kio ave 3",
		"BLK123 ang mo kio ave 3":    "123 ang mo kio ave 3",
		"ang mo kio ave 3 blk. 123":  "ang mo kio ave 3 123",
		"NUS business":               "national university of singapore business",
	} {
		s := &fakeSearch{places: map[string][]core.Place{respelled: {pl("FOUND", 1.3, 103.8)}}}
		got, err := core.FindPlaces(context.Background(), s, nil, query)
		require.NoError(t, err)
		require.Equal(t, []string{query, respelled}, s.queries)
		require.Equal(t, []string{"FOUND"}, names(got.Candidates))
	}
}

func TestFindPlaces_SearchesOnceWhenNothingToRespell(t *testing.T) {
	for _, query := range []string{"nowhere", "sinus clinic", "blk a woodlands"} {
		s := &fakeSearch{}
		got, err := core.FindPlaces(context.Background(), s, nil, query)
		require.NoError(t, err)
		require.Empty(t, got.Candidates)
		require.Equal(t, []string{query}, s.queries)
	}
}

func TestFindPlaces_KeepsAQueryThatFindsSomething(t *testing.T) {
	s := &fakeSearch{places: map[string][]core.Place{"nus computing": {pl("NUS SCH OF COMPUTING", 1.294811, 103.774012)}}, found: 30}
	got, err := core.FindPlaces(context.Background(), s, nil, "nus computing")
	require.NoError(t, err)
	require.Equal(t, []string{"nus computing"}, s.queries)
	require.True(t, got.More)
}

func TestFindPlaces_Error(t *testing.T) {
	s := &fakeSearch{err: errors.New("onemap down")}
	_, err := core.FindPlaces(context.Background(), s, nil, "blk 1")
	require.Error(t, err)
	require.Len(t, s.queries, 1)
}

// Some of OneMap's matches for "changi airport" on 18 Dec 2026, in its order.
var changiAirport = []core.Place{
	pl("CHANGI AIRPORT AIRCRAFT FLYOVER", 1.345806, 103.982914),
	pl("CHANGI AIRPORT BUS TERMINAL 1", 1.361291, 103.990606),
	pl("CHANGI AIRPORT MRT STATION (CG2)", 1.357479, 103.987884),
	pl("CHANGI AIRPORT TERMINAL 1 BUILDING", 1.361709, 103.990349),
	pl("CHANGI AIRPORT TERMINAL 4", 1.338145, 103.983636),
	pl("JEWEL CHANGI AIRPORT", 1.360341, 103.989078),
}

func TestNarrowPlaces_Ranks(t *testing.T) {
	got, exact := core.NarrowPlaces("changi airport", changiAirport)
	require.False(t, exact)
	require.Equal(t, []string{
		"CHANGI AIRPORT MRT STATION (CG2)",
		"CHANGI AIRPORT TERMINAL 1 BUILDING",
		"CHANGI AIRPORT TERMINAL 4",
		"JEWEL CHANGI AIRPORT",
		"CHANGI AIRPORT AIRCRAFT FLYOVER",
		"CHANGI AIRPORT BUS TERMINAL 1",
	}, names(got))
}

func TestNarrowPlaces_MinorPlaceAskedFor(t *testing.T) {
	got, _ := core.NarrowPlaces("changi airport bus terminal", changiAirport[:3])
	require.Equal(t, "CHANGI AIRPORT MRT STATION (CG2)", got[0].Name)
	require.Equal(t, "CHANGI AIRPORT BUS TERMINAL 1", got[1].Name, "ahead of the flyover")
}

func TestNarrowPlaces_OtherKindsOfStationAreNotRailStations(t *testing.T) {
	got, _ := core.NarrowPlaces("bedok", []core.Place{
		pl("BEDOK POLICE STATION", 1.33, 103.93),
		pl("BEDOK MRT STATION (EW5)", 1.324, 103.93),
	})
	require.Equal(t, "BEDOK MRT STATION (EW5)", got[0].Name)
}

// A road and a station share a name, so neither can be assumed.
func TestNarrowPlaces_NotExactWhenAStationHasTheName(t *testing.T) {
	got, exact := core.NarrowPlaces("jalan besar", []core.Place{
		pl("JALAN BESAR MRT STATION (DT22)", 1.305171, 103.855296),
		pl("JALAN BESAR", 1.308, 103.858),
	})
	require.False(t, exact)
	require.Equal(t, []string{"JALAN BESAR", "JALAN BESAR MRT STATION (DT22)"}, names(got))
}

func TestNarrowPlaces_InitialsBeforeLongerNames(t *testing.T) {
	got, _ := core.NarrowPlaces("ntu", []core.Place{
		pl("NTUC HEALTH (TAMPINES)", 1.349650, 103.951417),
		pl("NANYANG TECHNOLOGICAL UNIVERSITY", 1.352949, 103.689224),
	})
	require.Equal(t, "NANYANG TECHNOLOGICAL UNIVERSITY", got[0].Name)
}

// jurongEast is a StationLookup that knows one station.
func jurongEast(query string) (string, bool) { return "Jurong East MRT", query == "jurong east" }

func TestFindPlaces_AddsTheStationNamed(t *testing.T) {
	mall := pl("JURONG EAST MALL", 1.34, 103.73)
	station := pl("JURONG EAST MRT STATION (JE5)", 1.333752, 103.741639)

	s := &fakeSearch{places: map[string][]core.Place{"jurong east": {mall}, "Jurong East MRT": {station}}}
	got, err := core.FindPlaces(context.Background(), s, jurongEast, "jurong east")
	require.NoError(t, err)
	require.Equal(t, []string{station.Name, mall.Name}, names(got.Candidates))
	require.False(t, got.More)

	// Already a match: no second search.
	s = &fakeSearch{places: map[string][]core.Place{"jurong east": {mall, station}}}
	got, err = core.FindPlaces(context.Background(), s, jurongEast, "jurong east")
	require.NoError(t, err)
	require.Equal(t, []string{"jurong east"}, s.queries)
	require.Equal(t, []string{station.Name, mall.Name}, names(got.Candidates))

	// Not a station's name: no second search.
	s = &fakeSearch{places: map[string][]core.Place{"jurong east mall": {mall}}}
	_, err = core.FindPlaces(context.Background(), s, jurongEast, "jurong east mall")
	require.NoError(t, err)
	require.Equal(t, []string{"jurong east mall"}, s.queries)
}

func TestNarrowPlaces_ManyPlacesWithOneName(t *testing.T) {
	got, exact := core.NarrowPlaces("holland village", []core.Place{
		pl("HOLLAND VILLAGE", 1.310213, 103.795010),
		pl("HOLLAND VILLAGE", 1.311466, 103.795523),
		pl("HOLLAND VILLAGE", 1.311568, 103.794965),
		pl("HOLLAND VILLAGE MRT STATION (CC21)", 1.312240, 103.796399),
	})
	require.False(t, exact)
	require.Equal(t, []string{"HOLLAND VILLAGE", "HOLLAND VILLAGE", "HOLLAND VILLAGE MRT STATION (CC21)", "HOLLAND VILLAGE"}, names(got))
}
