package bot_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/bot"
)

// chooseRoute plans to Oasis by hh:mm today and picks the first option.
func (h *harness) chooseRoute(hour, minute string) {
	h.t.Helper()
	h.planTo("oasis lrt", hour, minute)
	h.tap("1")
}

func (h *harness) trip() (bot.Trip, bool) {
	h.t.Helper()
	tr, ok, err := h.store.CurrentTrip(context.Background(), userID)
	require.NoError(h.t, err)
	return tr, ok
}

func TestAlert_SavesTheTrip(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.chooseRoute("13", "00")
	h.tap("🔔 Set alert")
	requireContains(t, h.last(),
		"Set an alert for this trip?",
		"🕐 Leave by <b>12:17</b> to reach <b>OASIS LRT STATION (PE6)</b> by 13:00 today (Wed 16 Dec)",
		"🔔 Alert at <b>12:02</b>, 15 min before",
	)
	require.Equal(t, []string{"Yes", "No"}, h.labels())

	h.tap("Yes")
	requireContains(t, h.last(),
		"🔔 Alert set.\n🕐 Leave by <b>12:17</b> to reach <b>OASIS LRT STATION (PE6)</b> by 13:00 today",
		"I'll message you at <b>12:02</b>.\n\n🏠 <b>BARTLEY MRT STATION (CC12)</b>\n",
		"┃ 🚌 12:20  <b>Bus 158</b>\n┃       62071 → 62139",
		"┃ 🟣 12:33  <b>North East Line</b>\n┃       NE12 → NE17",
		"🏁 12:55  <b>OASIS LRT STATION (PE6)</b>",
	)
	requireContains(t, h.last(), "Use /trip to see or cancel it.")
	require.Empty(t, h.labels())
	require.False(t, h.inFlow())

	// Bus 158 boards 12:20 and arrives 12:30; the 3 min walk makes the
	// 12:33 train with nothing to spare, so the deadline is the boarding.
	tr, ok := h.trip()
	require.True(t, ok)
	assert.Equal(t, bartley, tr.From)
	assert.Equal(t, oasis, tr.To)
	assert.True(t, at(t, "13:00").Equal(tr.ArriveBy))
	assert.True(t, at(t, "12:17").Equal(tr.Plan.LatestDeparture))
	assert.True(t, at(t, "12:07").Equal(tr.Plan.SafeDeparture))
	assert.True(t, at(t, "12:20").Equal(tr.Plan.FirstBoardAt))
	assert.True(t, at(t, "12:20").Equal(tr.Plan.BoardDeadline))
	assert.True(t, at(t, "12:02").Equal(tr.AlertAt))
	assert.Equal(t, []string{"NE12", "NE13", "NE14", "NE15", "NE16", "NE17"}, tr.Plan.RailStations)
	assert.NotEmpty(t, tr.Plan.RouteKey)
}

func TestAlert_UsesTheLeadTime(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	u := h.user()
	u.LeadMin = 30
	require.NoError(t, h.store.SaveUser(context.Background(), u))
	h.chooseRoute("13", "00")
	h.tap("🔔 Set alert")
	requireContains(t, h.last(), "🔔 Alert at <b>11:47</b>, 30 min before")
}

func TestAlert_Declined(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.chooseRoute("13", "00")
	h.tap("🔔 Set alert")
	h.tap("No")
	requireContains(t, h.last(), "OK, no alert set.")
	_, ok := h.trip()
	require.False(t, ok)
	require.False(t, h.inFlow())
}

func TestAlert_ReplacingAsksFirst(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.chooseRoute("13", "00")
	h.tap("🔔 Set alert")
	h.tap("Yes")
	first, _ := h.trip()

	// 1a2a: keep the existing trip.
	h.chooseRoute("13", "30")
	h.tap("🔔 Set alert")
	requireContains(t, h.last(), "You already have a trip:\n🕐 Leave by <b>12:17</b> to reach <b>OASIS LRT STATION (PE6)</b> by 13:00 today", "Replace it with this one?")
	h.tap("No")
	requireContains(t, h.last(), "OK, keeping your trip to <b>OASIS LRT STATION (PE6)</b>.")
	tr, _ := h.trip()
	require.Equal(t, first.ID, tr.ID)
	require.False(t, h.inFlow())

	// 1a2: replace it.
	h.chooseRoute("13", "30")
	h.tap("🔔 Set alert")
	h.tap("Yes")
	requireContains(t, h.last(), "OK, replacing your trip.", "Set an alert for this trip?", "by 13:30 today")
	h.tap("Yes")
	tr, _ = h.trip()
	require.NotEqual(t, first.ID, tr.ID)
	assert.True(t, at(t, "13:30").Equal(tr.ArriveBy))
}

func TestAlert_PastTripIsNotOffered(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.chooseRoute("11", "10") // leave 10:27
	h.tap("🔔 Set alert")
	h.tap("Yes")

	h.clock.Set(at(t, "10:40"))
	h.chooseRoute("13", "00")
	h.tap("🔔 Set alert")
	requireContains(t, h.last(), "Set an alert for this trip?")
}

func TestAlert_AlertTimePassed(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	// Leave 10:27, so the alert time, 10:12, passed before 10:25 (2a).
	h.chooseRoute("11", "10")
	h.tap("🔔 Set alert")
	requireContains(t, h.last(), "🔔 The alert time, 10:12, has passed, so I'll alert you straight away.")
	h.tap("Yes")
	requireContains(t, h.last(), "🔔 Alert set.", "I'll alert you straight away.")
}

func TestAlert_DeparturePassed(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.chooseRoute("11", "10") // leave 10:27
	h.clock.Advance(3 * time.Minute)
	h.tap("🔔 Set alert")
	requireContains(t, h.last(), "That departure has passed. Use /plan to plan again.")
	require.False(t, h.inFlow())

	// Or passing while the user decides.
	h.clock.Set(at(t, "10:25"))
	h.chooseRoute("11", "10")
	h.tap("🔔 Set alert")
	h.clock.Set(at(t, "10:27"))
	h.tap("Yes")
	requireContains(t, h.last(), "That departure has passed.")
	_, ok := h.trip()
	require.False(t, ok)
}

// scheduleTrip saves a trip to Oasis by 13:00, leaving 12:17 and alerting at
// 12:02.
func (h *harness) scheduleTrip() bot.Trip {
	h.t.Helper()
	h.chooseRoute("13", "00")
	h.tap("🔔 Set alert")
	h.tap("Yes")
	tr, ok := h.trip()
	require.True(h.t, ok)
	return tr
}

func TestTrip_None(t *testing.T) {
	h := newHarness(t)
	h.command("trip")
	requireContains(t, h.last(), "You have no scheduled trip.", "/plan")
	require.Empty(t, h.labels())
}

func TestTrip_Shows(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.scheduleTrip()
	h.router.Reset()
	before := h.sender.count()

	h.command("trip")
	require.Equal(t, before+1, h.sender.count(), "one message, edited to add the steps")
	requireContains(t, h.last(),
		"Your current trip from <b>BARTLEY MRT STATION (CC12)</b> to <b>OASIS LRT STATION (PE6)</b>\n\n"+
			"🕐 Leave by <b>12:17</b> to reach by <b>13:00</b> today (Wed 16 Dec)\n\n"+
			"Route:\n\n🏠 <b>BARTLEY MRT STATION (CC12)</b>\n┃ 🚌 12:20  <b>Bus 158</b>\n",
		"┃ 🟣 12:33  <b>North East Line</b>",
		"🏁 12:55  <b>OASIS LRT STATION (PE6)</b>\n\n"+
			"TLDR:\n🚌 Catch bus 158 at <b>12:20</b>\nTo be safe, leave <b>12:07</b>\n\n"+
			"🔔 Alert will be sent at <b>12:02</b>",
	)
	require.NotContains(t, h.last(), "timetable")
	require.Equal(t, []string{"❌ Cancel trip"}, h.labels())
	require.Len(t, h.router.Calls(), 1)
	require.False(t, h.inFlow())

	h.clock.Set(at(t, "12:10"))
	h.command("trip")
	requireContains(t, h.last(), "🔔 Alert was due at <b>12:02</b>")
	require.NotContains(t, h.last(), "To be safe", "its time has passed")
}

// A recheck moved the trip by the bus's live times.
func TestTrip_MovedOffTheTimetable(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	tr := h.scheduleTrip()
	tr.Plan.LatestDeparture = at(t, "12:15")
	_, err := h.store.ScheduleTrip(context.Background(), userID, tr)
	require.NoError(t, err)
	h.command("trip")
	requireContains(t, h.last(), "Leave by <b>12:15</b>", "┃ 🚌 12:20", "The steps show timetable times.")
}

// Past the latest departure the user may be on the way: the trip is shown
// until the arrival time, with nothing left to cancel.
func TestTrip_UnderWay(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.scheduleTrip()
	for _, now := range []string{"12:17", "12:59"} {
		h.clock.Set(at(t, now))
		h.command("trip")
		requireContains(t, h.last(),
			"🕐 Reach by <b>13:00</b> today (Wed 16 Dec). Latest departure was 12:17\n\nRoute:\n\n🏠",
			"TLDR:\n🚌 Catch bus 158 at <b>12:20</b>",
			"┃ 🚌 12:20  <b>Bus 158</b>", "🏁 12:55  <b>OASIS LRT STATION (PE6)</b>",
		)
		require.NotContains(t, h.last(), "Leave by")
		require.NotContains(t, h.last(), "🔔")
		require.Empty(t, h.labels())
	}

	h.clock.Set(at(t, "13:00"))
	h.command("trip")
	requireContains(t, h.last(), "You have no scheduled trip.")
}

func TestTrip_WithoutTheSteps(t *testing.T) {
	for name, breakRouter := range map[string]func(*harness, bot.Trip){
		"routing down":       func(h *harness, _ bot.Trip) { h.router.FailAll() },
		"route not returned": func(h *harness, tr bot.Trip) { h.router.HideAt(tr.Plan.RouteKey, tr.ArriveBy) },
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.setHome()
			breakRouter(h, h.scheduleTrip())
			h.command("trip")
			requireContains(t, h.last(), "Leave by <b>12:17</b>", "Route:\n\n🚌 158 › 🟣 NE\n\nTLDR:")
			require.NotContains(t, h.last(), "┃")
			h.tap("❌ Cancel trip")
			_, ok := h.trip()
			require.False(t, ok)
		})
	}
}

func TestTrip_Cancel(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.scheduleTrip()
	h.command("trip")
	h.tap("❌ Cancel trip")
	requireContains(t, h.last(), "❌ Trip to <b>OASIS LRT STATION (PE6)</b> by 13:00 today (Wed 16 Dec) cancelled.")
	require.Empty(t, h.labels())
	_, ok := h.trip()
	require.False(t, ok)

	h.command("trip")
	requireContains(t, h.last(), "You have no scheduled trip.")
}

// The button outlives the flow and the message being the newest, and leaves
// another flow as it is.
func TestTrip_CancelDuringAnotherFlow(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.scheduleTrip()
	h.command("trip")
	tripMsg := h.sender.count()
	b, ok := h.sender.button(tripMsg, "❌ Cancel trip")
	require.True(t, ok)

	h.command("prefs")
	h.tapOn(tripMsg, b.Data)
	requireContains(t, h.sender.get(tripMsg).text, "cancelled")
	_, ok = h.trip()
	require.False(t, ok)
	h.tap("🎫 Fare")
	require.Empty(t, h.notice, "/prefs goes on")
}

func TestTrip_CancelTooLate(t *testing.T) {
	setup := func(t *testing.T) (*harness, int, string) {
		h := newHarness(t)
		h.setHome()
		h.scheduleTrip()
		h.command("trip")
		id := h.sender.count()
		b, ok := h.sender.button(id, "❌ Cancel trip")
		require.True(t, ok)
		return h, id, b.Data
	}
	t.Run("departed", func(t *testing.T) {
		h, id, data := setup(t)
		h.clock.Set(at(t, "12:17"))
		h.tapOn(id, data)
		require.Equal(t, "This trip is no longer scheduled.", h.notice)
		require.Empty(t, h.sender.get(id).buttons)
	})
	t.Run("replaced", func(t *testing.T) {
		h, id, data := setup(t)
		h.chooseRoute("13", "30")
		h.tap("🔔 Set alert")
		h.tap("Yes")
		h.tap("Yes")
		h.tapOn(id, data)
		require.Equal(t, "This trip is no longer scheduled.", h.notice)
		tr, ok := h.trip()
		require.True(t, ok, "the new trip stays")
		assert.True(t, at(t, "13:30").Equal(tr.ArriveBy))
	})
	t.Run("unknown button", func(t *testing.T) {
		h, id, _ := setup(t)
		for _, data := range []string{"trip:", "trip:x:cancel", "trip:1:dance"} {
			h.tapOn(id, data)
			require.Equal(t, "This trip is no longer scheduled.", h.notice, data)
		}
		_, ok := h.trip()
		require.True(t, ok)
	})
}
