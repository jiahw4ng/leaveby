package fares_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/fares"
)

// Wednesday 16 Dec 2026, a working day.
const workday = "2026-12-16"

func load(t *testing.T) *fares.Calculator {
	t.Helper()
	c, err := fares.Load()
	require.NoError(t, err)
	return c
}

func at(t *testing.T, date, hhmm string) time.Time {
	t.Helper()
	ts, err := time.ParseInLocation("2006-01-02 15:04", date+" "+hhmm, clock.SGT)
	require.NoError(t, err)
	return ts
}

func ride(mode, line, from, to string, km float64, start time.Time) core.Leg {
	return core.Leg{
		Mode: mode, Transit: true, RouteShortName: line,
		From: core.Stop{Code: from}, To: core.Stop{Code: to},
		Start: start, End: start.Add(10 * time.Minute), Distance: km * 1000,
	}
}

func walk(start time.Time) core.Leg {
	return core.Leg{Mode: core.LegWalk, Start: start, End: start.Add(3 * time.Minute), Distance: 250}
}

func journey(legs ...core.Leg) core.Itinerary { return core.Itinerary{Legs: legs} }

func cents(t *testing.T, c *fares.Calculator, it core.Itinerary, fareType string) int {
	t.Helper()
	f, ok := c.Fare(it, fareType)
	require.True(t, ok)
	require.False(t, f.Approx)
	return f.Cents
}

// PTC's morning pre-peak examples (ptc.gov.sg, Morning pre-peak fares),
// read 16 Dec 2026.
func TestFare_PTCExamples(t *testing.T) {
	c := load(t)
	type want struct{ adult, senior, student int }
	cases := []struct {
		name          string
		trip          func(start time.Time) core.Itinerary
		regular, peak want // tapping in at 8.00am, and at 7.40am
	}{
		{
			"1: Jurong East to Bishan, 16.6 km",
			func(s time.Time) core.Itinerary { return journey(ride(core.LegMRT, "NS", "NS1", "NS17", 16.6, s)) },
			want{215, 107, 78},
			want{165, 57, 28},
		},
		{
			"2: Jalan Besar to Chinatown, 2.9 km",
			func(s time.Time) core.Itinerary { return journey(ride(core.LegMRT, "DT", "DT22", "DT19", 2.9, s)) },
			want{128, 69, 52},
			want{78, 19, 2},
		},
		{
			"3: Compassvale LRT to Hougang, 3.2 km, then bus 325, 1.9 km; the bus keeps its 21 cents",
			func(s time.Time) core.Itinerary {
				return journey(
					ride(core.LegLRT, "SK", "SE1", "STC", 0.9, s), walk(s.Add(5*time.Minute)),
					ride(core.LegMRT, "NE", "NE16", "NE14", 2.3, s.Add(10*time.Minute)), walk(s.Add(15*time.Minute)),
					ride(core.LegBus, "325", "64009", "64441", 1.9, s.Add(20*time.Minute)))
			},
			want{149, 87, 66},
			want{99, 37, 16},
		},
		{
			"4: feeder 232 to Toa Payoh, then Toa Payoh to Newton, 2.6 km; the train's share is only 21 cents",
			func(s time.Time) core.Itinerary {
				return journey(
					ride(core.LegBus, "232", "52509", "52009", 2.0, s.Add(-15*time.Minute)), walk(s.Add(-5*time.Minute)),
					ride(core.LegMRT, "NS", "NS19", "NS21", 2.6, s))
			},
			want{149, 87, 66},
			want{128, 69, 52},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, w := range []struct {
				hhmm string
				want want
			}{{"08:00", tc.regular}, {"07:40", tc.peak}} {
				it := tc.trip(at(t, workday, w.hhmm))
				require.Equal(t, w.want, want{cents(t, c, it, "adult"), cents(t, c, it, "senior"), cents(t, c, it, "student")}, "tap-in %s", w.hhmm)
			}
		})
	}
}

func TestFare_DistanceFares(t *testing.T) {
	c := load(t)
	noon := at(t, workday, "12:00")

	// 158, NE and PE from Bartley to Oasis, 10.0 km: $1.86, as OneMap gave
	// on 15 Dec 2026. Per-ride fares would add up to $4.24.
	bartley := journey(
		ride(core.LegBus, "158", "63171", "66351", 3.6, noon), walk(noon.Add(12*time.Minute)),
		ride(core.LegMRT, "NE", "NE12", "NE17", 5.0, noon.Add(15*time.Minute)), walk(noon.Add(25*time.Minute)),
		ride(core.LegLRT, "PG", "PTC", "PE4", 1.4, noon.Add(28*time.Minute)))
	require.Equal(t, 186, cents(t, c, bartley, "adult"))

	require.Equal(t, 257, cents(t, c, journey(ride(core.LegMRT, "EW", "EW33", "EW4", 45, noon)), "adult"), "over 40.2 km")
	require.Equal(t, 128, cents(t, c, journey(ride(core.LegMRT, "EW", "EW1", "EW2", 3.24, noon)), "adult"), "3.24 km rounds to 3.2")
	require.Equal(t, 138, cents(t, c, journey(ride(core.LegMRT, "EW", "EW1", "EW2", 3.25, noon)), "adult"), "3.25 km rounds to 3.3")
	require.Equal(t, 78, cents(t, c, journey(ride(core.LegMRT, "EW", "EW1", "EW2", 3.0, noon)), "workfare"))
	require.Equal(t, 69, cents(t, c, journey(ride(core.LegMRT, "EW", "EW1", "EW2", 3.0, noon)), "disability"))
}

func TestFare_Feeder(t *testing.T) {
	c := load(t)
	noon := at(t, workday, "12:00")
	long := ride(core.LegBus, "232", "52509", "52009", 4.5, noon)
	require.Equal(t, 128, cents(t, c, journey(long), "adult"), "feeder alone: flat fare, whatever the distance")
	require.Equal(t, 52, cents(t, c, journey(long), "student"))

	withTrunk := journey(long, ride(core.LegBus, "8", "52009", "52071", 1.0, noon.Add(20*time.Minute)))
	require.Equal(t, 159, cents(t, c, withTrunk, "adult"), "feeder with another ride: 5.5 km by distance")
}

func TestFare_Express(t *testing.T) {
	c := load(t)
	noon := at(t, workday, "12:00")
	for _, service := range []string{"10e", "650"} { // express, City Direct
		it := journey(ride(core.LegBus, service, "a", "b", 4.0, noon), ride(core.LegMRT, "EW", "EW1", "EW2", 1.0, noon.Add(30*time.Minute)))
		f, ok := c.Fare(it, "adult")
		require.True(t, ok)
		require.Equal(t, core.Fare{Cents: 249, Approx: true}, f, "%s: express table on the whole 5.0 km", service)
	}
}

func TestFare_MorningDiscounts(t *testing.T) {
	c := load(t)
	nel := func(from string, start time.Time) core.Itinerary {
		return journey(ride(core.LegMRT, "NE", from, "NE6", 10, start)) // 186 cents
	}
	cases := []struct {
		name string
		it   core.Itinerary
		want int
	}{
		{"pre-peak, 7.44am", nel("NE12", at(t, workday, "07:44")), 136},
		{"7.45am is too late", nel("NE12", at(t, workday, "07:45")), 186},
		{"free ride from Punggol before 7.30am", nel("NE17", at(t, workday, "07:29")), 0},
		{"Punggol 7.30am to 7.44am: pre-peak only", nel("NE17", at(t, workday, "07:30")), 136},
		{"free ride from Kovan, 9.00am to 9.45am", nel("NE13", at(t, workday, "09:00")), 0},
		{"9.45am is too late", nel("NE13", at(t, workday, "09:45")), 186},
		{"Serangoon is not a free-ride station", nel("NE12", at(t, workday, "07:00")), 136},
		{"weekends pay in full", nel("NE12", at(t, "2026-12-19", "07:00")), 186},
		{"Christmas Day pays in full", nel("NE17", at(t, "2026-12-25", "07:00")), 186},
		{"no free rides before 27 Dec 2025", nel("NE17", at(t, "2025-12-17", "07:00")), 136},
		{
			"free ride on the Sengkang LRT covers the trip on to the NEL, not the bus after",
			journey(
				ride(core.LegLRT, "SK", "SE1", "STC", 0.9, at(t, workday, "07:20")),
				ride(core.LegMRT, "NE", "NE16", "NE14", 2.3, at(t, workday, "07:28")),
				ride(core.LegBus, "325", "64009", "64441", 1.9, at(t, workday, "07:40"))),
			21,
		},
		{
			"bus only: no discount",
			journey(ride(core.LegBus, "158", "63171", "66351", 3.6, at(t, workday, "07:00"))),
			138,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, cents(t, c, tc.it, "adult"))
		})
	}
}

func TestFare_HolidaysNotYetOut(t *testing.T) {
	c := load(t)
	it := journey(ride(core.LegMRT, "NE", "NE12", "NE6", 10, at(t, "2030-01-09", "07:00"))) // a Wednesday
	f, ok := c.Fare(it, "adult")
	require.True(t, ok)
	require.Equal(t, core.Fare{Cents: 136, Approx: true}, f, "taken as a working day")

	it = journey(ride(core.LegMRT, "NE", "NE12", "NE6", 10, at(t, "2030-01-09", "12:00")))
	f, _ = c.Fare(it, "adult")
	require.Equal(t, core.Fare{Cents: 186}, f, "no discount, so holidays do not matter")
}

func TestFare_Approximate(t *testing.T) {
	c := load(t)
	noon := at(t, workday, "12:00")
	unmatched := ride(core.LegBus, "158", "", "", 3.6, noon) // charged on the router's distance
	unknown := ride(core.LegBus, "999X", "a", "b", 3.6, noon)
	for _, it := range []core.Itinerary{journey(unmatched), journey(unknown)} {
		f, ok := c.Fare(it, "adult")
		require.True(t, ok)
		require.Equal(t, core.Fare{Cents: 138, Approx: true}, f)
	}
}

func TestFare_NoFare(t *testing.T) {
	c := load(t)
	noon := at(t, workday, "12:00")

	f, ok := c.Fare(journey(walk(noon)), "adult")
	require.True(t, ok)
	require.Equal(t, core.Fare{}, f, "walking is free")

	_, ok = c.Fare(journey(ride(core.LegMRT, "EW", "EW1", "EW2", 3, noon)), "tourist")
	require.False(t, ok, "unknown fare type")
	_, ok = c.Fare(journey(ride("FERRY", "", "", "", 3, noon)), "adult")
	require.False(t, ok, "not a bus or train")
	_, ok = c.Fare(journey(ride(core.LegMRT, "EW", "EW1", "EW2", 0, noon)), "adult")
	require.False(t, ok, "no distance")
}

func TestFor(t *testing.T) {
	c := load(t)
	f, ok := c.For("student")(journey(ride(core.LegMRT, "EW", "EW1", "EW2", 3, at(t, workday, "12:00"))))
	require.True(t, ok)
	require.Equal(t, 52, f.Cents)
}
