package bot_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/core"
)

func TestPlan_WithoutHomeSetsHomeFirst(t *testing.T) {
	h := newHarness(t)
	h.command("plan")
	texts := h.sender.texts()
	requireContains(t, texts[0], "First, I need your home")
	requireContains(t, texts[1], "Where is home?")

	h.text("bartley mrt")
	h.tap("Yes")
	texts = h.sender.texts()
	requireContains(t, texts[len(texts)-2], "Home set to")
	requireContains(t, h.last(), "Where to?", "Starting from home: <b>BARTLEY MRT STATION (CC12)</b>")
	require.Equal(t, []string{"Start somewhere else"}, h.labels())
}

func TestPlan_LatestDepartureSafeDepartureAndFallback(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.command("plan")
	h.text("oasis lrt")
	requireContains(t, h.last(), "Is this where you're going?", "OASIS LRT STATION (PE6)")
	h.tap("Yes")

	requireContains(t, h.last(), "When do you need to arrive at <b>OASIS LRT STATION (PE6)</b>?")
	require.Equal(t, []string{"Today", "Tomorrow"}, h.labels())
	picker := h.sender.count()

	h.tap("Today")
	requireContains(t, h.last(), "today (Wed 16 Dec). Which hour?")
	require.Equal(t, []string{"10", "11", "12", "13"}, h.labels()[:4], "hours that have passed are hidden")
	h.tap("13")
	require.Equal(t, []string{"13:00", "13:10", "13:20", "13:30", "13:40", "13:50", "‹ Back"}, h.labels())
	h.tap("13:00")
	require.Equal(t, picker+1, h.sender.count(), "the picker was edited in place, then one search message sent")
	requireContains(t, h.sender.get(picker).text, "Arrive at <b>OASIS LRT STATION (PE6)</b> by <b>13:00</b> today")

	// Bus 158 and the NE line board at 12:20 and arrive 12:55; bus 146
	// boards 12:15 and arrives 12:55, with no transfer and less walking.
	opts := h.last()
	requireContains(t, opts,
		"Routes to <b>OASIS LRT STATION (PE6)</b>, arriving by <b>13:00</b> today",
		"1️⃣ <b>Leave latest</b>\nLeave <b>12:17</b> → arrive 12:55\n🚌 158 › 🟣 NE\n🚶 500 m · 🔁 1 · 💳 $1.10",
		"2️⃣ <b>Cheapest · Least walking · Fewest transfers</b>\nLeave <b>12:10</b> → arrive 12:55\n🚌 146\n🚶 300 m · 🔁 0 · 💳 $1.00",
	)
	require.Equal(t, []string{"1", "2"}, h.labels())

	h.tap("1")
	require.Empty(t, h.sender.get(picker+1).buttons, "the options stay, without buttons")
	// With the 10 min buffer, the 12:10 boarding arrives 12:45.
	requireContains(t, h.last(),
		"🕐 <b>Leave by 12:17</b>\nto reach <b>OASIS LRT STATION (PE6)</b> by 13:00 today",
		"🛟 Safe: leave <b>12:07</b>, arrive 12:45 (10 min buffer)",
		"🏠 <b>BARTLEY MRT STATION (CC12)</b>",
		"🚌 12:20  <b>Bus 158</b>\n      62071 → 62139",
		"🟣 12:33  <b>North East Line</b>\n      NE12 → NE17",
		"🏁 12:55  <b>OASIS LRT STATION (PE6)</b>\n\n🚶 500 m · 🔁 1 transfer · 💳 $1.10",
	)
	require.Equal(t, []string{"🔔 Set alert", "What if I miss it?"}, h.labels())

	// Missing 12:17, the next 158 boards 12:30 and arrives 13:05.
	h.tap("What if I miss it?")
	requireContains(t, h.last(), "If you miss the <b>12:17</b> departure, the next option leaves at <b>12:27</b> and arrives at <b>13:05</b>, <b>5 min late</b>")
	require.Equal(t, []string{"🔔 Set alert"}, h.labels(), "the alert can still be set")
	require.Empty(t, h.sender.get(h.sender.count()-1).buttons, "the route's buttons are gone")
}

func TestPlan_StartSomewhereElse(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.command("plan")
	h.tap("Start somewhere else")
	requireContains(t, h.last(), "Where are you starting from?")
	h.text("tampines")
	h.tap("1. TAMPINES MALL")
	requireContains(t, h.last(), "Where to?", "Starting from <b>TAMPINES MALL</b>")
	require.Empty(t, h.labels(), "no second start button")

	h.text("oasis lrt")
	h.tap("Yes")
	h.tap("Today")
	h.tap("13")
	h.tap("13:00")
	h.tap("1")
	requireContains(t, h.last(), "📍 <b>TAMPINES MALL</b>")
	require.Equal(t, tampines[0].LatLng, h.router.Calls()[0].From)
}

func TestPlan_PickerHidesPastMinutesAndGoesBack(t *testing.T) {
	h := newHarness(t) // 10:25
	h.setHome()
	h.command("plan")
	h.text("oasis lrt")
	h.tap("Yes")
	h.tap("Today")
	h.tap("10")
	require.Equal(t, []string{"10:30", "10:40", "10:50", "‹ Back"}, h.labels())
	h.tap("‹ Back")
	requireContains(t, h.last(), "Which hour?")
	h.tap("‹ Back")
	require.Equal(t, []string{"Today", "Tomorrow"}, h.labels())
	h.tap("Tomorrow")
	requireContains(t, h.last(), "tomorrow (Thu 17 Dec)")
	require.Len(t, h.labels(), 25, "every hour, and Back")
}

func TestPlan_TodayHiddenAfterLastSlot(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.clock.Set(at(t, "23:55"))
	h.command("plan")
	h.text("oasis lrt")
	h.tap("Yes")
	require.Equal(t, []string{"Tomorrow"}, h.labels())
}

func TestPlan_TimePassedWhilePicking(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.command("plan")
	h.text("oasis lrt")
	h.tap("Yes")
	h.tap("Today")
	h.tap("10")
	h.clock.Set(at(t, "10:45"))
	h.tap("10:40")
	requireContains(t, h.last(), "That time has passed. Pick a later one.", "Which hour?")
	require.Empty(t, h.router.Calls(), "no search for a time that has passed")

	h.tap("10")
	require.Equal(t, []string{"10:50", "‹ Back"}, h.labels())
}

func TestPlan_NoRouteOnTime(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.planTo("oasis lrt", "10", "40")
	// The first 158 still catchable boards 10:30 and arrives 11:05.
	requireContains(t, h.last(),
		"No public transport gets you to <b>OASIS LRT STATION (PE6)</b> by <b>10:40</b> today",
		"The earliest you can arrive is <b>11:05</b> (25 min late), leaving at 10:27:\n🚌 158 › 🟣 NE",
		"Consider a taxi or ride-hailing.",
	)
	require.False(t, h.inFlow())
}

func TestPlan_FiltersExcludeEveryRoute(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	u := h.user()
	u.Prefs.BusOn = false
	require.NoError(t, h.store.SaveUser(context.Background(), u))

	h.planTo("oasis lrt", "13", "00")
	requireContains(t, h.last(), "No route using only MRT and LRT arrives on time. Some do if I include every mode. Show them?")
	h.tap("Yes")
	requireContains(t, h.last(), "1️⃣ <b>Leave latest</b>", "Pick a route:")
	h.tap("1")
	requireContains(t, h.last(), "<b>Leave by 12:17</b>")
}

func TestPlan_DecliningOtherModesEnds(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	u := h.user()
	u.Prefs.BusOn = false
	require.NoError(t, h.store.SaveUser(context.Background(), u))

	h.planTo("oasis lrt", "13", "00")
	h.tap("No")
	requireContains(t, h.last(), "OK. Use /plan to try another time or place.")
	require.False(t, h.inFlow())
}

func TestPlan_WalkingOverLimit(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	u := h.user()
	u.Prefs.MaxWalkM = 200
	require.NoError(t, h.store.SaveUser(context.Background(), u))

	h.planTo("oasis lrt", "13", "00")
	requireContains(t, h.last(), "Every on-time route walks more than your 200 m limit. Show routes walking up to 500 m?")
	h.tap("Yes")
	requireContains(t, h.last(), "Pick a route:")
}

func TestPlan_RoutingDown(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.router.FailAll()
	h.planTo("oasis lrt", "13", "00")
	requireContains(t, h.last(), "I couldn't reach the routing service. Please try again later.")
	require.False(t, h.inFlow())
}

func TestPlan_KeepsUsersPlaceWhenRelaxed(t *testing.T) {
	// The relaxed search's prefs are offered, not saved: the user's own
	// filters stay as they set them (US4).
	h := newHarness(t)
	h.setHome()
	u := h.user()
	u.Prefs.BusOn = false
	require.NoError(t, h.store.SaveUser(context.Background(), u))
	h.planTo("oasis lrt", "13", "00")
	h.tap("Yes")
	require.False(t, h.user().Prefs.BusOn)
	require.Equal(t, core.Modes{MRT: true, LRT: true}, h.router.Calls()[0].Modes)
}
