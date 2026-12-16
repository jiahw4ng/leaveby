package transitdata_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/core/coretest"
	"github.com/jiahw4ng/leaveby/internal/transitdata"
)

func load(t *testing.T) *transitdata.Data {
	t.Helper()
	d, err := transitdata.Load()
	require.NoError(t, err)
	return d
}

func stop(name string, lat, lng float64) core.Stop {
	return core.Stop{Name: name, LatLng: core.LatLng{Lat: lat, Lng: lng}}
}

func enrichLeg(d *transitdata.Data, l core.Leg) core.Leg {
	l.Transit = true
	return d.Enrich(core.Itinerary{Legs: []core.Leg{l}}).Legs[0]
}

// Train legs from the same answers, with Google's stop counts: the stations
// passed come from code order, so a station missing from the table shows up
// here (DT4 Hume was missing from an older copy of LTA's file).
func TestEnrich_StationsPassedMatchGoogle(t *testing.T) {
	d := load(t)
	cases := []struct {
		line, from, to string
		stopCount      int
	}{
		{"NE", "Serangoon", "Punggol", 5},
		{"DT", "Bukit Panjang", "Bugis", 13},
		{"EW", "Bugis", "Tanah Merah", 8},
		{"EW", "Jurong East", "Tanah Merah", 20},
		{"EW", "Buona Vista", "Tanah Merah", 17},
		{"EW", "Clementi", "Tanah Merah", 19},
		{"EW", "Raffles Place", "Tanah Merah", 10},
		{"EW", "Buona Vista", "Bedok", 16},
		{"NS", "Choa Chu Kang", "Jurong East", 3},
		{"CC", "Bartley", "Serangoon", 1},
	}
	for _, c := range cases {
		got := enrichLeg(d, core.Leg{Mode: core.LegMRT, RouteShortName: c.line, From: core.Stop{Name: c.from}, To: core.Stop{Name: c.to}, StopCount: c.stopCount})
		require.Len(t, got.Intermediate, c.stopCount-1, "%s %s > %s", c.line, c.from, c.to)
	}
}

// Code order is not travel order on loops: Bayfront (CC34) to Promenade
// (CC4) is one stop. A list that disagrees with the stop count is dropped
// rather than reporting 29 stations passed.
func TestEnrich_StationsPassedDroppedWhenCountDisagrees(t *testing.T) {
	d := load(t)
	got := enrichLeg(d, core.Leg{Mode: core.LegMRT, RouteShortName: "CC", From: core.Stop{Name: "Bayfront"}, To: core.Stop{Name: "Promenade"}, StopCount: 1})
	require.Equal(t, "CC34", got.From.Code, "not CE1, its old code")
	require.Equal(t, "CC4", got.To.Code)
	require.Empty(t, got.Intermediate)

	got = enrichLeg(d, core.Leg{Mode: core.LegMRT, RouteShortName: "NE", From: core.Stop{Name: "Serangoon"}, To: core.Stop{Name: "Punggol"}})
	require.Empty(t, got.Intermediate, "no stop count, nothing to check against")
}

// Bus legs from Google answers on 16 Dec 2026, with the stop counts Google
// reported (the alighting stop included, the boarding stop not).
func TestEnrich_Bus(t *testing.T) {
	d := load(t)
	cases := []struct {
		service   string
		from, to  core.Stop
		wantFrom  string
		wantTo    string
		stopCount int
		why       string
	}{
		{"975", stop("Aft Sg Gedong Camp", 1.416819, 103.701088), stop("Bt Panjang Stn/Blk 604", 1.380301, 103.762314), "32089", "44251", 29, ""},
		{"975", stop("Aft Sg Gedong Camp", 1.416819, 103.701088), stop("Lot 1/Choa Chu Kang Stn", 1.384615, 103.744999), "32089", "44539", 23, ""},
		{"35", stop("Tanah Merah Stn Exit 2", 1.32703, 103.94495), stop("Opp Changi Naval Base", 1.318287, 104.015266), "85091", "96431", 6, "Google's location is 167 m from LTA's"},
		{"30", stop("Heng Mui Keng Terr", 1.29067, 103.77369), stop("Bedok Int", 1.324923, 103.929066), "16069", "84009", 42, "not 16061 across the road"},
		{"183", stop("Opp Heng Mui Keng Terr", 1.29066, 103.773041), stop("Clementi Stn Exit A/Mall", 1.314974, 103.76503), "16061", "17171", 9, "not 16069 across the road"},
		{"43", stop("S'goon Stn Exit E", 1.350498, 103.873245), stop("Punggol Interchange", 1.404248, 103.902284), "66351", "65009", 22, "LTA calls it Punggol Int"},
		{"95", stop("Aft Architecture Dr", 1.29639, 103.77073), stop("Buona Vista Stn Exit C", 1.306495, 103.790545), "16199", "11361", 10, ""},
	}
	for _, c := range cases {
		t.Run(c.service+" "+c.from.Name, func(t *testing.T) {
			got := enrichLeg(d, core.Leg{Mode: core.LegBus, RouteShortName: c.service, From: c.from, To: c.to})
			require.Equal(t, c.wantFrom, got.From.Code, c.why)
			require.Equal(t, c.wantTo, got.To.Code, c.why)
			require.Len(t, got.Intermediate, c.stopCount-1, "stops passed, by LTA's route")
			require.Equal(t, c.from.Name, got.From.Name, "Google's names are kept")
		})
	}
}

// Fares are charged on LTA's route distance. Google's runs longer: 16,605 m
// and 10,649 m for these legs, which for 35 is a fare band higher.
func TestEnrich_BusDistanceIsLTAs(t *testing.T) {
	d := load(t)
	for _, c := range []struct {
		service  string
		from, to core.Stop
		wantM    float64
	}{
		{"975", stop("Aft Sg Gedong Camp", 1.416819, 103.701088), stop("Bt Panjang Stn/Blk 604", 1.380301, 103.762314), 16400},
		{"35", stop("Tanah Merah Stn Exit 2", 1.32703, 103.94495), stop("Opp Changi Naval Base", 1.318287, 104.015266), 9700},
	} {
		got := enrichLeg(d, core.Leg{Mode: core.LegBus, RouteShortName: c.service, From: c.from, To: c.to, Distance: 99999})
		require.InDelta(t, c.wantM, got.Distance, 0.001, c.service)
	}
}

func TestEnrich_BusUnknown(t *testing.T) {
	d := load(t)
	l := core.Leg{Mode: core.LegBus, RouteShortName: "999X", From: stop("A", 1.3, 103.8), To: stop("B", 1.31, 103.81), Distance: 1234}
	got := enrichLeg(d, l)
	require.Empty(t, got.From.Code)
	require.Empty(t, got.To.Code)
	require.InDelta(t, 1234.0, got.Distance, 0.001, "the router's distance is kept")

	far := core.Leg{Mode: core.LegBus, RouteShortName: "975", From: stop("Somewhere", 1.3, 103.9), To: stop("Else", 1.31, 103.91)}
	require.Empty(t, enrichLeg(d, far).From.Code, "no stop of 975 within 250 m")
}

func TestEnrich_Stations(t *testing.T) {
	d := load(t)
	cases := []struct {
		mode, line, from, to string
		wantFrom, wantTo     string
		wantVia              []string
	}{
		{core.LegMRT, "NE", "Serangoon", "Punggol", "NE12", "NE17", []string{"NE13", "NE14", "NE15", "NE16"}},
		{core.LegMRT, "CC", "Bartley", "Serangoon", "CC12", "CC13", nil},
		{core.LegMRT, "EW", "Tanah Merah", "Bugis", "EW4", "EW12", []string{"EW5", "EW6", "EW7", "EW8", "EW9", "EW10", "EW11"}},
		{core.LegMRT, "CC", "Paya Lebar", "Bartley", "CC9", "CC12", []string{"CC10", "CC11"}},
		{core.LegMRT, "EW", "Paya Lebar", "Tanah Merah", "EW8", "EW4", []string{"EW7", "EW6", "EW5"}},
		{core.LegMRT, "EW", "Tanah Merah", "Expo", "EW4", "CG1", nil},
		{core.LegMRT, "DT", "Bukit Panjang", "Bugis", "DT1", "DT14", nil},
		{core.LegMRT, "NE", "Punggol", "Punggol Coast", "NE17", "NE18", nil},
		{core.LegMRT, "TE", "Gardens by the Bay", "Bayshore", "TE22", "TE29", []string{"TE23", "TE24", "TE25", "TE26", "TE27", "TE28"}},
		{core.LegLRT, "PG", "Punggol", "Teck Lee", "PTC", "PW2", nil},
		// Circle Line stage 6 (2026): Google's HarbourFront to Bayfront, 5 stops.
		{core.LegMRT, "CC", "HarbourFront", "Bayfront", "CC29", "CC34", []string{"CC30", "CC31", "CC32", "CC33"}},
		{core.LegMRT, "CC", "Marina Bay", "Promenade", "CC33", "CC4", nil},
		{core.LegLRT, "PG", "Punggol", "Oasis", "PTC", "PE6", nil},
	}
	for _, c := range cases {
		t.Run(c.line+" "+c.from+">"+c.to, func(t *testing.T) {
			l := core.Leg{Mode: c.mode, RouteShortName: c.line, From: core.Stop{Name: c.from}, To: core.Stop{Name: c.to}}
			if c.wantVia != nil {
				l.StopCount = len(c.wantVia) + 1
			}
			got := enrichLeg(d, l)
			require.Equal(t, c.wantFrom, got.From.Code)
			require.Equal(t, c.wantTo, got.To.Code)
			if c.wantVia != nil {
				require.Equal(t, c.wantVia, codes(got.Intermediate))
			}
		})
	}
}

func TestEnrich_StationUnknownLine(t *testing.T) {
	d := load(t)
	got := enrichLeg(d, core.Leg{Mode: core.LegMRT, RouteShortName: "North East Line", From: core.Stop{Name: "Kovan"}, To: core.Stop{Name: "Hougang"}})
	require.Equal(t, "NE13", got.From.Code, "a name on one line only matches without the line")

	got = enrichLeg(d, core.Leg{Mode: core.LegMRT, RouteShortName: "?", From: core.Stop{Name: "Serangoon"}, To: core.Stop{Name: "Kovan"}})
	require.Empty(t, got.From.Code, "Serangoon is CC13 and NE12: ambiguous without the line")
}

func TestRouter_PassesThrough(t *testing.T) {
	d := load(t)
	bus := coretest.Route{
		Legs:  []coretest.Leg{{Mode: core.LegBus, Service: "975", From: "x", To: "y"}},
		First: mustSGT(t), Every: 0,
	}
	r := transitdata.Router(coretest.NewRouter(bus), d)
	its, err := r.Plan(context.Background(), core.Query{DepartAt: mustSGT(t).Add(-1), Modes: core.Modes{Bus: true}})
	require.NoError(t, err)
	require.Len(t, its, 1, "itineraries pass through")
}

func codes(stops []core.Stop) []string {
	out := make([]string, len(stops))
	for i, s := range stops {
		out[i] = s.Code
	}
	return out
}
