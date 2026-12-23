package core_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/core"
)

func pl(name string, lat, lng float64) core.Place {
	return core.Place{Name: name, LatLng: core.LatLng{Lat: lat, Lng: lng}}
}

func names(ps []core.Place) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.Name
	}
	return out
}

// OneMap's matches for "punggol mrt" on 15 Dec 2026, in its order.
var punggolMRT = []core.Place{
	pl("PUNGGOL COAST MRT STATION (NE18)", 1.4149273, 103.910166),
	pl("PUNGGOL COAST MRT STATION EXIT 1", 1.4147757, 103.909172),
	pl("PUNGGOL COAST MRT STATION EXIT 2", 1.4150887, 103.911079),
	pl("PUNGGOL MRT STATION (NE17)", 1.4045465, 103.902072),
	pl("PUNGGOL MRT STATION EXIT A", 1.4053567, 103.902277),
	pl("PUNGGOL MRT STATION EXIT B", 1.4051565, 103.902636),
	pl("PUNGGOL MRT STATION EXIT C", 1.4043063, 103.902137),
	pl("PUNGGOL MRT STATION EXIT D", 1.4044475, 103.901779),
}

// OneMap's matches for "serangoon mrt" on 15 Dec 2026, in its order.
var serangoonMRT = []core.Place{
	pl("SERANGOON MRT STATION", 1.3510482, 103.871070),
	pl("SERANGOON MRT STATION (CC13)", 1.3506336, 103.872771),
	pl("SERANGOON MRT STATION (NE12)", 1.3497078, 103.873574),
	pl("SERANGOON MRT STATION EXIT A", 1.3494828, 103.873953),
	pl("SERANGOON MRT STATION EXIT B", 1.3498346, 103.873640),
	pl("SERANGOON MRT STATION EXIT C", 1.3505966, 103.873700),
	pl("SERANGOON MRT STATION EXIT D", 1.3499100, 103.874316),
	pl("SERANGOON MRT STATION EXIT E", 1.3508247, 103.872900),
	pl("SERANGOON MRT STATION EXIT F", 1.3509571, 103.871431),
	pl("SERANGOON MRT STATION EXIT G", 1.3507901, 103.872866),
}

func TestNarrowPlaces_ExactStationFirst(t *testing.T) {
	got, exact := core.NarrowPlaces("Punggol MRT", punggolMRT)
	require.True(t, exact)
	require.Equal(t, []string{"PUNGGOL MRT STATION (NE17)", "PUNGGOL COAST MRT STATION (NE18)"}, names(got))
	require.InDelta(t, 1.4045465, got[0].LatLng.Lat, 1e-9)

	got, exact = core.NarrowPlaces("punggol coast mrt station", punggolMRT)
	require.True(t, exact)
	require.Equal(t, "PUNGGOL COAST MRT STATION (NE18)", got[0].Name)
}

func TestNarrowPlaces_NoExactMatch(t *testing.T) {
	got, exact := core.NarrowPlaces("Punggol", punggolMRT)
	require.False(t, exact)
	require.Equal(t, []string{"PUNGGOL MRT STATION (NE17)", "PUNGGOL COAST MRT STATION (NE18)"}, names(got), "the station named comes first")
}

func TestNarrowPlaces_MergesStationLines(t *testing.T) {
	got, exact := core.NarrowPlaces("serangoon mrt", serangoonMRT)
	require.True(t, exact)
	require.Equal(t, []string{"SERANGOON MRT STATION (CC13 / NE12)"}, names(got))
	// Placed between the CC13 and NE12 entries, not at the plain entry (the
	// building's address point at NEX, 315 m from NE12).
	require.InDelta(t, (1.3506336+1.3497078)/2, got[0].LatLng.Lat, 1e-9)
	require.InDelta(t, (103.872771+103.873574)/2, got[0].LatLng.Lng, 1e-9)
}

func TestNarrowPlaces_StationWithoutLineEntryKeepsItsPoint(t *testing.T) {
	got, _ := core.NarrowPlaces("serangoon mrt", serangoonMRT[:1])
	require.InDelta(t, 1.3510482, got[0].LatLng.Lat, 1e-9)
}

func TestNarrowPlaces_ExitKeptWithoutItsStation(t *testing.T) {
	got, _ := core.NarrowPlaces("exit a", []core.Place{pl("PUNGGOL MRT STATION EXIT A", 1.4053567, 103.902277)})
	require.Equal(t, []string{"PUNGGOL MRT STATION EXIT A"}, names(got))
}

func TestNarrowPlaces_DuplicatesWithin20m(t *testing.T) {
	got, _ := core.NarrowPlaces("216b bidadari", []core.Place{
		pl("216B BIDADARI PARK DRIVE", 1.3350000, 103.8700000),
		pl("BIDADARI PARK DRIVE 216B", 1.3350900, 103.8700000), // ~10 m away
		pl("216B BIDADARI CARPARK", 1.3360000, 103.8700000),    // ~110 m away
	})
	require.Equal(t, []string{"216B BIDADARI PARK DRIVE", "216B BIDADARI CARPARK"}, names(got))
}

// OneMap's matches for "woodlands checkpoint" on 18 Dec 2026, in its order.
var woodlandsCheckpoint = []core.Place{
	pl("BLK A (WOODLANDS CHECKPOINT)", 1.446418, 103.769922),
	pl("BLK B (WOODLANDS CHECKPOINT)", 1.443976, 103.768821),
	pl("BLK C (WOODLANDS CHECKPOINT)", 1.445779, 103.768551),
	pl("BLK D (WOODLANDS CHECKPOINT)", 1.446112, 103.767836),
	pl("OLD WOODLANDS CHECKPOINT", 1.444057, 103.770485),
	pl("WOODLANDS CHECKPOINT", 1.445647, 103.768596), // 15 m from BLK C
	pl("WOODLANDS CHECKPOINT PUMP SUMP", 1.442928, 103.769336),
	pl("WOODLANDS CHECKPOINT VIADUCT", 1.437077, 103.769045),
	pl("WOODLANDS CHECKPOINT VIADUCT", 1.440055, 103.768200),
	pl("WOODLANDS TRAIN CHECKPOINT", 1.444729, 103.769608),
	pl("BLK E (WOODLANDS CHECKPOINT)", 1.446637, 103.768013),
	pl("WOODLANDS CHECKPOINT (EXTENSION)", 1.442610, 103.770629),
}

func TestNarrowPlaces_ExactMatchSurvivesNearbyEarlierMatch(t *testing.T) {
	got, exact := core.NarrowPlaces("woodlands checkpoint", woodlandsCheckpoint)
	require.True(t, exact)
	require.Equal(t, woodlandsCheckpoint[5], got[0])
	require.NotContains(t, names(got), "BLK C (WOODLANDS CHECKPOINT)", "the same place as the exact match")
}

func TestSamePlace(t *testing.T) {
	a := core.Place{Name: "A", LatLng: core.LatLng{Lat: 1.3, Lng: 103.8}}
	near, far := a, a
	near.LatLng.Lat += 0.0001 // 11 m
	far.LatLng.Lat += 0.0003  // 33 m
	for name, tc := range map[string]struct {
		a, b core.Place
		want bool
	}{
		"within 20 m":            {a, near, true},
		"further":                {a, far, false},
		"one saved place":        {core.Place{SavedID: 1, LatLng: a.LatLng}, core.Place{SavedID: 1, LatLng: far.LatLng}, true},
		"two saved places":       {core.Place{SavedID: 1, LatLng: a.LatLng}, core.Place{SavedID: 2, LatLng: far.LatLng}, false},
		"neither saved, far off": {core.Place{LatLng: a.LatLng}, core.Place{LatLng: far.LatLng}, false},
	} {
		if got := core.SamePlace(tc.a, tc.b); got != tc.want {
			t.Errorf("%s: SamePlace = %t, want %t", name, got, tc.want)
		}
	}
}
