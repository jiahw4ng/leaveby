package bot

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
)

func alertAt(hh, mm int) time.Time { return time.Date(2026, 12, 17, hh, mm, 0, 0, clock.SGT) }

func alertTrip() Trip {
	return Trip{
		From: core.Place{Name: "Bartley"}, To: core.Place{Name: "Oasis <PE6>"}, ArriveBy: alertAt(13, 0),
		Plan: core.TripPlan{
			RouteKey:        "BUS:158:62071>62139|MRT:NE:NE12>NE17|LRT:PG:PTC>PE6",
			LatestDeparture: alertAt(12, 17), SafeDeparture: alertAt(12, 7), FirstBoardAt: alertAt(12, 20),
		},
	}
}

func TestAlertMessage(t *testing.T) {
	assert.Equal(t, "⏰ <b>Leave by 12:17</b>\n"+
		"to reach <b>Oasis &lt;PE6&gt;</b> from <b>Bartley</b> by 13:00 today (Thu 17 Dec)\n"+
		"🚌 158 › 🟣 NE › ⚪ PG\n"+
		"🚌 Catch bus 158 at <b>12:20</b> · 📡 live\n"+
		"To be safe, leave <b>12:07</b>",
		AlertMessage(alertTrip(), AlertInfo{Live: true}, alertAt(12, 2)).Text)

	late := AlertMessage(alertTrip(), AlertInfo{Notes: []string{"NEL: 10 min <delay>"}}, alertAt(12, 10)).Text
	assert.Contains(t, late, "· 🗓 timetable", "not live")
	assert.NotContains(t, late, "To be safe", "the safe departure has passed")
	assert.Contains(t, late, "\nℹ️ NEL: 10 min &lt;delay&gt;")

	train := alertTrip()
	train.Plan.RouteKey = "MRT:DT:DT1>DT14"
	assert.Contains(t, AlertMessage(train, AlertInfo{}, alertAt(12, 2)).Text, "🔵 Catch the DT line at <b>12:20</b> · 🗓 timetable")

	walk := alertTrip()
	walk.Plan.RouteKey, walk.Plan.SafeDeparture = core.WalkOnlyKey, time.Time{}
	text := AlertMessage(walk, AlertInfo{}, alertAt(12, 2)).Text
	assert.Contains(t, text, "🚶 Walk only")
	assert.NotContains(t, text, "First")
}

func TestEarlierMessage(t *testing.T) {
	tr := alertTrip()
	tr.Plan.LatestDeparture = alertAt(12, 11)
	assert.Equal(t, "⚠️ <b>Leave earlier: by 12:11</b>, not 12:17\nto reach <b>Oasis &lt;PE6&gt;</b> from <b>Bartley</b> by 13:00. The first bus is coming sooner than planned.",
		EarlierMessage(tr, alertAt(12, 17)).Text)
}

func TestRerouteMessage(t *testing.T) {
	tr := alertTrip()
	tr.Plan.LatestDeparture = alertAt(12, 10)
	it := core.Itinerary{End: alertAt(12, 55), Legs: []core.Leg{
		{
			Mode: core.LegBus, Transit: true, RouteShortName: "146", Start: alertAt(12, 15), StopCount: 20,
			From: core.Stop{Code: "62101", Name: "Opp Bartley Stn"}, To: core.Stop{Code: "65009", Name: "Punggol Int"},
		},
	}}
	disrupted := core.RecheckResult{Reason: core.Disrupted, Disruption: core.TrainDisruption{Line: "NEL"}, Itinerary: it}
	assert.Equal(t, "🔀 <b>New route</b>: a disruption on the North East Line.\n"+
		"⏰ <b>Leave by 12:10</b> to reach <b>Oasis &lt;PE6&gt;</b> from <b>Bartley</b> by 13:00 today (Thu 17 Dec)\n\n"+
		"🏠 <b>Bartley</b>\n"+
		"┃ 🚌 12:15  <b>Bus 146</b> · 20 stops\n"+
		"┃       Opp Bartley Stn → Punggol Int\n"+
		"🏁 12:55  <b>Oasis &lt;PE6&gt;</b>",
		RerouteMessage(tr, disrupted, true, alertAt(12, 0)).Text)

	late := core.RecheckResult{Reason: core.BusLate, Itinerary: it}
	assert.Contains(t, RerouteMessage(tr, late, false, alertAt(12, 0)).Text, "the planned bus won't reach the stop in time.")
}

func TestFallbackMessage(t *testing.T) {
	next := core.Itinerary{Start: alertAt(12, 27), End: alertAt(13, 5), Legs: []core.Leg{{Mode: core.LegBus, Transit: true, RouteShortName: "146"}}}
	res := core.RecheckResult{
		Outcome: core.NoOnTime, Reason: core.Disrupted, Disruption: core.TrainDisruption{Line: "NEL"},
		Fallback: core.FallbackResult{Found: true, Itinerary: next, Late: 5 * time.Minute},
	}
	assert.Equal(t, "❗ <b>No public transport gets you to Oasis &lt;PE6&gt; from Bartley by 13:00 now</b>: a disruption on the North East Line.\n\n"+
		"Next: leave <b>12:27</b> → arrive 13:05, <b>5 min late</b>\n🚌 146\n\nConsider a taxi or ride-hailing.",
		FallbackMessage(alertTrip(), res).Text)

	res.Fallback = core.FallbackResult{}
	assert.Contains(t, FallbackMessage(alertTrip(), res).Text, "No public transport is left.")
	res.FallbackFailed = true
	assert.Contains(t, FallbackMessage(alertTrip(), res).Text, "I couldn't check the next option right now.")
}

func TestLeaveNowMessage(t *testing.T) {
	assert.Equal(t, "🚶 <b>Leave now</b> to reach <b>Oasis &lt;PE6&gt;</b> from <b>Bartley</b> by 13:00.\n🚌 Catch bus 158 at <b>12:20</b>",
		LeaveNowMessage(alertTrip()).Text)
}
