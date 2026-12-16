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
