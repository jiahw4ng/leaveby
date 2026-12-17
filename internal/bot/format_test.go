package bot

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
)

func TestLegLine(t *testing.T) {
	at := time.Date(2026, 12, 17, 10, 56, 0, 0, clock.SGT)
	ride := func(mode, svc string, from, to core.Stop, stops int) core.Leg {
		return core.Leg{Mode: mode, Transit: true, RouteShortName: svc, From: from, To: to, StopCount: stops, Start: at}
	}
	tests := []struct {
		name string
		leg  core.Leg
		want string
	}{
		{
			"station codes lead, as on signs",
			ride(core.LegMRT, "DT", core.Stop{Code: "DT1", Name: "Bukit Panjang"}, core.Stop{Code: "DT14", Name: "Bugis"}, 13),
			"🔵 10:56  <b>Downtown Line</b> · 13 stops\n      DT1 Bukit Panjang → DT14 Bugis",
		},
		{
			"bus stops show names only",
			ride(core.LegBus, "975", core.Stop{Code: "45009", Name: "Opp Sungei Gedong Camp"}, core.Stop{Code: "44009", Name: "Bt Panjang Stn Exit B"}, 1),
			"🚌 10:56  <b>Bus 975</b> · 1 stop\n      Opp Sungei Gedong Camp → Bt Panjang Stn Exit B",
		},
		{
			"LRT, unknown stop count, names escaped",
			ride(core.LegLRT, "PG", core.Stop{Code: "PTC", Name: "Punggol"}, core.Stop{Name: "Oasis <PE6>"}, 0),
			"⚪ 10:56  <b>Punggol LRT</b>\n      PTC Punggol → Oasis &lt;PE6&gt;",
		},
		{
			"unknown line, code only",
			ride(core.LegMRT, "JR", core.Stop{Code: "JS1"}, core.Stop{}, 2),
			"🚇 10:56  <b>JR Line</b> · 2 stops\n      JS1 → a stop",
		},
		{"walk", core.Leg{Mode: core.LegWalk, Start: at, Distance: 1234.4}, "🚶 10:56  Walk 1,234 m"},
		{"change within a station", core.Leg{Mode: core.LegWalk, Start: at}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, legLine(tc.leg))
		})
	}
}

func TestRides(t *testing.T) {
	legs := []core.Leg{
		{Mode: core.LegBus, Transit: true, RouteShortName: "975"},
		{Mode: core.LegWalk},
		{Mode: core.LegMRT, Transit: true, RouteShortName: "CC"},
		{Mode: core.LegLRT, Transit: true, RouteShortName: "BP"},
	}
	assert.Equal(t, "🚌 975 › 🟡 CC › ⚪ BP", rides(core.Itinerary{Legs: legs}))
	assert.Equal(t, "🚶 Walk only", rides(core.Itinerary{Legs: legs[1:2]}))
	assert.Equal(t, "1️⃣", keycap(1))
}

func TestLegsText_Timeline(t *testing.T) {
	at := func(hh, mm int) time.Time { return time.Date(2026, 12, 17, hh, mm, 0, 0, clock.SGT) }
	it := core.Itinerary{
		End: at(12, 55),
		Legs: []core.Leg{
			{Mode: core.LegWalk, Start: at(12, 17), Distance: 250},
			{
				Mode: core.LegBus, Transit: true, RouteShortName: "158", Start: at(12, 20), StopCount: 5,
				From: core.Stop{Code: "62071", Name: "Bartley Stn Exit A"}, To: core.Stop{Code: "62139", Name: "Serangoon Stn"},
			},
			{Mode: core.LegWalk, Start: at(12, 30)}, // a change within the station: left out
			{
				Mode: core.LegMRT, Transit: true, RouteShortName: "NE", Start: at(12, 33), StopCount: 5,
				From: core.Stop{Code: "NE12", Name: "Serangoon"}, To: core.Stop{Code: "NE17", Name: "Punggol"},
			},
		},
	}
	from := core.Place{Name: "Home & Co"}
	to := core.Place{Name: "Oasis"}
	assert.Equal(t, "🏠 <b>Home &amp; Co</b>\n"+
		"┃ 🚶 12:17  Walk 250 m\n"+
		"┃ 🚌 12:20  <b>Bus 158</b> · 5 stops\n"+
		"┃       Bartley Stn Exit A → Serangoon Stn\n"+
		"┃ 🟣 12:33  <b>North East Line</b> · 5 stops\n"+
		"┃       NE12 Serangoon → NE17 Punggol\n"+
		"🏁 12:55  <b>Oasis</b>", legsText(it, from, to, true))
	assert.Contains(t, legsText(it, from, to, false), "📍 <b>Home &amp; Co</b>\n")
}

func TestAlertMessage(t *testing.T) {
	at := func(hh, mm int) time.Time { return time.Date(2026, 12, 17, hh, mm, 0, 0, clock.SGT) }
	trip := Trip{
		To: core.Place{Name: "Oasis <PE6>"}, ArriveBy: at(13, 0),
		Plan: core.TripPlan{RouteKey: "BUS:158:62071>62139|MRT:NE:NE12>NE17|LRT:PG:PTC>PE6", LatestDeparture: at(12, 17), SafeDeparture: at(12, 7)},
	}
	assert.Equal(t, Message{Text: "⏰ <b>Leave by 12:17</b> (in 15 min)\n" +
		"to reach <b>Oasis &lt;PE6&gt;</b> by 13:00 today (Thu 17 Dec)\n" +
		"🚌 158 › 🟣 NE › ⚪ PG\n" +
		"To be safe, leave <b>12:07</b> (in 5 min)"}, AlertMessage(trip, at(12, 2)))

	late := AlertMessage(trip, at(12, 16).Add(30*time.Second))
	assert.Contains(t, late.Text, "<b>Leave by 12:17</b> (now)", "under a minute left")
	assert.NotContains(t, late.Text, "To be safe", "the safe departure has passed")

	trip.Plan.RouteKey, trip.Plan.SafeDeparture = core.WalkOnlyKey, time.Time{}
	walk := AlertMessage(trip, at(12, 2))
	assert.Contains(t, walk.Text, "🚶 Walk only")
	assert.NotContains(t, walk.Text, "To be safe", "no safe departure was found")
}
