package core_test

import (
	"testing"
	"time"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/core/coretest"
)

var (
	home = core.LatLng{Lat: 1.342781, Lng: 103.879746} // Bartley
	dest = core.LatLng{Lat: 1.402442, Lng: 103.912596} // Oasis LRT
)

// at returns hh:mm[:ss] on 16 Dec 2026 in SGT.
func at(t *testing.T, hhmmss string) time.Time {
	t.Helper()
	return on(t, 16, hhmmss)
}

// on returns hh:mm[:ss] on the given day of Dec 2026 in SGT.
func on(t *testing.T, day int, hhmmss string) time.Time {
	t.Helper()
	layout := "15:04"
	if len(hhmmss) > 5 {
		layout = "15:04:05"
	}
	hm, err := time.ParseInLocation(layout, hhmmss, clock.SGT)
	if err != nil {
		t.Fatal(err)
	}
	return time.Date(2026, 12, day, hm.Hour(), hm.Minute(), hm.Second(), 0, clock.SGT)
}

func planner(r core.Router, now time.Time) core.Planner {
	return core.Planner{Router: r, Clock: clock.NewFake(now)}
}

// Bartley to Oasis, arriving by 13:00 on 16 Dec 2026, as in the design's
// worked example: bus 158 leaves 12:14:32 and arrives 12:57:14, bus 146 leaves
// 12:07:54 and arrives 12:48:14, and a CC route walks 1,003 m.
func bartleyOasis(t *testing.T) (r158, r146, rCC coretest.Route) {
	r158 = coretest.Route{
		Legs: []coretest.Leg{
			{Mode: core.LegBus, Service: "158", From: "62071", To: "62139", Ride: 10 * time.Minute, Dist: 3200},
			{Mode: core.LegSubway, Service: "NE", From: "NE12", To: "NE17", Via: []string{"NE13", "NE14", "NE15", "NE16"}, Ride: 15 * time.Minute, Dist: 5300},
			{Mode: core.LegTram, Service: "PE", From: "PTC", To: "PE6", Via: []string{"PE7"}, Ride: 6 * time.Minute, Dist: 1500},
		},
		First:    at(t, "10:59:32"), // boards 12:17:32, so leaves 12:14:32
		Every:    13 * time.Minute,
		WalkTo:   3 * time.Minute,
		WalkFrom: 2*time.Minute + 42*time.Second,
		Transfer: 3 * time.Minute,
		Walk:     600,
		Fare:     "1.86",
	}
	r146 = coretest.Route{
		Legs: []coretest.Leg{
			{Mode: core.LegBus, Service: "146", From: "62101", To: "62059", Ride: 12 * time.Minute, Dist: 3600},
			{Mode: core.LegSubway, Service: "NE", From: "NE13", To: "NE17", Ride: 12 * time.Minute, Dist: 4400},
			{Mode: core.LegTram, Service: "PE", From: "PTC", To: "PE6", Ride: 6 * time.Minute, Dist: 1500},
		},
		First:    at(t, "10:59:54"), // boards 12:11:54, so leaves 12:07:54
		Every:    12 * time.Minute,
		WalkTo:   4 * time.Minute,
		WalkFrom: 20 * time.Second,
		Transfer: 3 * time.Minute,
		Walk:     450,
	}
	rCC = coretest.Route{
		Legs: []coretest.Leg{
			{Mode: core.LegSubway, Service: "CC", From: "CC13", To: "CC4", Ride: 22 * time.Minute, Dist: 9000},
		},
		First:    at(t, "10:57:20"),
		Every:    6 * time.Minute,
		WalkTo:   10 * time.Minute,
		WalkFrom: 7*time.Minute + 54*time.Second,
		Walk:     1003,
	}
	return
}

// mustRun returns rt's first run leaving at or after hh:mm[:ss].
func mustRun(t *testing.T, rt coretest.Route, hhmmss string) core.Itinerary {
	t.Helper()
	it, ok := rt.NextRun(at(t, hhmmss))
	if !ok {
		t.Fatalf("no run after %s", hhmmss)
	}
	return it
}

func keys(its []core.Itinerary) []string {
	out := make([]string, len(its))
	for i, it := range its {
		out[i] = core.RouteKey(it)
	}
	return out
}

func departAts(calls []coretest.Call) []time.Time {
	out := make([]time.Time, len(calls))
	for i, c := range calls {
		out[i] = c.DepartAt
	}
	return out
}
