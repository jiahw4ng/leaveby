package bot_test

import (
	"context"
	"fmt"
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

// trips are the user's trips, the soonest first.
func (h *harness) trips() []bot.Trip {
	h.t.Helper()
	trips, err := h.store.UpcomingTrips(context.Background(), userID, h.clock.Now())
	require.NoError(h.t, err)
	return trips
}

// trip is the soonest trip.
func (h *harness) trip() (bot.Trip, bool) {
	h.t.Helper()
	trips := h.trips()
	if len(trips) == 0 {
		return bot.Trip{}, false
	}
	return trips[0], true
}

// openTrip opens the soonest trip from the list.
func (h *harness) openTrip() {
	h.t.Helper()
	h.command("trips")
	h.tap("1")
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
	requireContains(t, h.last(), "Use /trips to see or cancel it.")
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

func TestAlert_SecondTripKeepsTheFirst(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	first := h.scheduleTrip()

	h.chooseRoute("13", "30")
	h.tap("🔔 Set alert")
	requireContains(t, h.last(), "Set an alert for this trip?", "by 13:30 today")
	h.tap("Yes")
	trips := h.trips()
	require.Len(t, trips, 2)
	assert.Equal(t, first, trips[0])
	assert.True(t, at(t, "13:30").Equal(trips[1].ArriveBy))
}

func TestAlert_TooManyTrips(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.setHome()
	tr := h.scheduleTrip()
	for range bot.MaxScheduledTrips - 2 {
		_, err := h.store.ScheduleTrip(ctx, userID, tr)
		require.NoError(t, err)
	}

	// The last place is taken while the user decides.
	h.chooseRoute("13", "30")
	h.tap("🔔 Set alert")
	requireContains(t, h.last(), "Set an alert for this trip?")
	_, err := h.store.ScheduleTrip(ctx, userID, tr)
	require.NoError(t, err)
	h.tap("Yes")
	requireContains(t, h.last(), "You already have 10 scheduled trips", "/trips")
	require.False(t, h.inFlow())
	require.Len(t, h.trips(), bot.MaxScheduledTrips)

	// Full from the start: refused before the confirmation.
	h.chooseRoute("13", "30")
	h.tap("🔔 Set alert")
	requireContains(t, h.last(), "You already have 10 scheduled trips")
	require.False(t, h.inFlow())

	// Trips under way do not count.
	h.clock.Set(at(t, "12:20"))
	h.chooseRoute("13", "30")
	h.tap("🔔 Set alert")
	h.tap("Yes")
	requireContains(t, h.last(), "🔔 Alert set.")
}

func TestAlert_SameStartAndDestination(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.planTo("bartley mrt", "13", "00")
	h.tap("1")
	h.tap("🔔 Set alert")
	h.tap("Yes")
	requireContains(t, h.last(), "That trip starts and ends at the same place.")
	require.Empty(t, h.trips())
	require.False(t, h.inFlow())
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
	h.command("trips")
	requireContains(t, h.last(), "You have no scheduled trips.", "/plan")
	require.Empty(t, h.labels())
}

func TestTrip_Lists(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	later := h.scheduleTrip()
	later.From, later.To = oasis, bartley
	later.ArriveBy = at(t, "13:00").AddDate(0, 0, 1)
	later.Plan.LatestDeparture = at(t, "12:17").AddDate(0, 0, 1)
	_, err := h.store.ScheduleTrip(context.Background(), userID, later)
	require.NoError(t, err)

	h.command("trips")
	const (
		oasisTrip = "<b>Start:</b> Home\n<b>Dest:</b> OASIS LRT STATION (PE6)"
		homeTrip  = "<b>Start:</b> OASIS LRT STATION (PE6)\n<b>Dest:</b> Home"
	)
	require.Equal(t, "Your trips. Tap a number to see or cancel one.\n\n"+
		"1️⃣ <b>Wed 16 Dec, 13:00</b> · leave by 12:17\n"+oasisTrip+"\n\n"+
		"2️⃣ <b>Thu 17 Dec, 13:00</b> · leave by 12:17\n"+homeTrip, h.last())
	require.Equal(t, []string{"1", "2"}, h.labels())
	require.False(t, h.inFlow())
	h.tap("2")
	requireContains(t, h.last(), "Your trip from <b>OASIS LRT STATION (PE6)</b>")

	// One under way is marked, and stays until its arrival time.
	h.clock.Set(at(t, "12:17"))
	h.command("trips")
	requireContains(t, h.last(), "1️⃣ <b>Wed 16 Dec, 13:00</b> · 🚶 under way\n"+oasisTrip)
	h.clock.Set(at(t, "13:00"))
	h.command("trips")
	requireContains(t, h.last(), "1️⃣ <b>Thu 17 Dec, 13:00</b> · leave by 12:17\n"+homeTrip)
	require.Equal(t, []string{"1"}, h.labels())
}

// The most trips there can be to come fill two rows of buttons.
func TestTrip_ListsTen(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	tr := h.scheduleTrip()
	for range bot.MaxScheduledTrips - 1 {
		_, err := h.store.ScheduleTrip(context.Background(), userID, tr)
		require.NoError(t, err)
	}
	h.command("trips")
	requireContains(t, h.last(), "\n\n10. <b>Wed 16 Dec, 13:00</b>")
	rows := h.sender.get(h.sender.count()).buttons
	require.Len(t, rows, 2)
	require.Len(t, rows[1], 5)
	require.Equal(t, "10", rows[1][4].Text)
}

func TestTrip_Shows(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.scheduleTrip()
	h.router.Reset()
	before := h.sender.count()

	h.openTrip()
	require.Equal(t, before+1, h.sender.count(), "one message, edited into the trip and then its steps")
	requireContains(t, h.last(),
		"Your trip from <b>BARTLEY MRT STATION (CC12)</b> to <b>OASIS LRT STATION (PE6)</b>\n\n"+
			"🕐 Leave by <b>12:17</b> to reach by <b>13:00</b> today (Wed 16 Dec)\n\n"+
			"Route:\n\n🏠 <b>BARTLEY MRT STATION (CC12)</b>\n┃ 🚌 12:20  <b>Bus 158</b>\n",
		"┃ 🟣 12:33  <b>North East Line</b>",
		"🏁 12:55  <b>OASIS LRT STATION (PE6)</b>\n\n"+
			"TLDR:\n🚌 Catch bus 158 at <b>12:20</b>\nTo be safe, leave <b>12:07</b>\n\n"+
			"🔔 Alert will be sent at <b>12:02</b>",
	)
	require.NotContains(t, h.last(), "timetable")
	require.Equal(t, []string{"❌ Cancel trip", "⬅ Back"}, h.labels())
	require.Len(t, h.router.Calls(), 1)
	require.False(t, h.inFlow())

	h.tap("⬅ Back")
	require.Equal(t, before+1, h.sender.count())
	requireContains(t, h.last(), "Your trips.")
	require.Equal(t, []string{"1"}, h.labels())

	h.clock.Set(at(t, "12:10"))
	h.openTrip()
	requireContains(t, h.last(), "🔔 Alert was due at <b>12:02</b>")
	require.NotContains(t, h.last(), "To be safe", "its time has passed")
}

// A recheck moved the trip by the bus's live times.
func TestTrip_MovedOffTheTimetable(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.setHome()
	tr := h.scheduleTrip()
	_, err := h.store.CancelTrip(ctx, userID, tr.ID)
	require.NoError(t, err)
	tr.Plan.LatestDeparture = at(t, "12:15")
	_, err = h.store.ScheduleTrip(ctx, userID, tr)
	require.NoError(t, err)
	h.openTrip()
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
		h.openTrip()
		requireContains(t, h.last(),
			"🕐 Reach by <b>13:00</b> today (Wed 16 Dec). Latest departure was 12:17\n\nRoute:\n\n🏠",
			"TLDR:\n🚌 Catch bus 158 at <b>12:20</b>",
			"┃ 🚌 12:20  <b>Bus 158</b>", "🏁 12:55  <b>OASIS LRT STATION (PE6)</b>",
		)
		require.NotContains(t, h.last(), "Leave by")
		require.NotContains(t, h.last(), "🔔")
		require.Equal(t, []string{"⬅ Back"}, h.labels())
	}

	h.clock.Set(at(t, "13:00"))
	h.command("trips")
	requireContains(t, h.last(), "You have no scheduled trips.")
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
			h.openTrip()
			requireContains(t, h.last(), "Leave by <b>12:17</b>", "Route:\n\n🚌 158 › 🟣 NE\n\nTLDR:")
			require.NotContains(t, h.last(), "┃")
			h.tap("❌ Cancel trip")
			require.Empty(t, h.trips())
		})
	}
}

func TestTrip_CancelsOnlyThatTrip(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.scheduleTrip()
	h.chooseRoute("13", "30")
	h.tap("🔔 Set alert")
	h.tap("Yes")

	h.openTrip()
	h.tap("❌ Cancel trip")
	requireContains(t, h.last(), "❌ Trip to <b>OASIS LRT STATION (PE6)</b> by 13:00 today (Wed 16 Dec) cancelled.")
	require.Empty(t, h.labels())
	trips := h.trips()
	require.Len(t, trips, 1)
	assert.True(t, at(t, "13:30").Equal(trips[0].ArriveBy))
}

// Trip buttons outlive the flow and the message being the newest, and leave
// another flow as it is.
func TestTrip_DuringAnotherFlow(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	tr := h.scheduleTrip()
	h.command("trips")
	list := h.sender.count()

	h.command("prefs")
	h.tapOn(list, tripData(tr, "show"))
	requireContains(t, h.sender.get(list).text, "Your trip from")
	h.tapOn(list, "trip:list")
	requireContains(t, h.sender.get(list).text, "Your trips.")
	h.tapOn(list, tripData(tr, "cancel"))
	requireContains(t, h.sender.get(list).text, "cancelled")
	require.Empty(t, h.trips())
	h.tap("🎫 Fare")
	require.Empty(t, h.notice, "/prefs goes on")
}

func tripData(tr bot.Trip, action string) string { return fmt.Sprintf("trip:%d:%s", tr.ID, action) }

// A trip that ended since the list was sent: the list is brought up to date.
func TestTrip_ShowTooLate(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	tr := h.scheduleTrip()
	other := tr
	other.ArriveBy = at(t, "14:00")
	_, err := h.store.ScheduleTrip(context.Background(), userID, other)
	require.NoError(t, err)
	h.command("trips")

	_, err = h.store.CancelTrip(context.Background(), userID, tr.ID)
	require.NoError(t, err)
	h.tap("1")
	require.Equal(t, "This trip is no longer scheduled.", h.notice)
	requireContains(t, h.last(), "1️⃣ <b>Wed 16 Dec, 14:00</b>")
	require.Equal(t, []string{"1"}, h.labels())

	h.clock.Set(at(t, "14:00"))
	h.tap("1")
	require.Equal(t, "This trip is no longer scheduled.", h.notice)
	requireContains(t, h.last(), "You have no scheduled trips.")
}

func TestTrip_CancelTooLate(t *testing.T) {
	setup := func(t *testing.T) (*harness, int, bot.Trip) {
		h := newHarness(t)
		h.setHome()
		tr := h.scheduleTrip()
		h.openTrip()
		return h, h.sender.count(), tr
	}
	t.Run("departed", func(t *testing.T) {
		h, id, tr := setup(t)
		h.clock.Set(at(t, "12:17"))
		h.tapOn(id, tripData(tr, "cancel"))
		require.Equal(t, "This trip is no longer scheduled.", h.notice)
		require.Empty(t, h.sender.get(id).buttons)
	})
	t.Run("cancelled already", func(t *testing.T) {
		h, id, tr := setup(t)
		h.openTrip()
		h.tap("❌ Cancel trip")
		h.tapOn(id, tripData(tr, "cancel"))
		require.Equal(t, "This trip is no longer scheduled.", h.notice)
		require.Empty(t, h.sender.get(id).buttons)
	})
	t.Run("unknown button", func(t *testing.T) {
		h, id, _ := setup(t)
		for _, data := range []string{"trip:", "trip:x:cancel", "trip:1:dance"} {
			h.tapOn(id, data)
			require.Equal(t, "This trip is no longer scheduled.", h.notice, data)
		}
		require.Len(t, h.trips(), 1)
	})
}
