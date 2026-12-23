package bot_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/core"
)

var (
	mainMenu = []string{"🧭 Plan a new trip", "🗓 Manage trips", "📍 Manage places", "⚙️ Change preferences"}
	planMenu = []string{"New ad-hoc trip", "New recurring trip", "⬅ Back"}
	tripMenu = []string{"Manage ad-hoc trips", "Manage recurring trips", "⬅ Back"}
)

const emptyMenu = "What would you like to do?\n\nNo more upcoming trips scheduled."

// addTrip saves a trip from home to Oasis, behind the bot's back.
func (h *harness) addTrip(seriesID int64, leave, arrive time.Time) {
	h.t.Helper()
	_, err := h.store.ScheduleTrip(context.Background(), userID, bot.Trip{
		SeriesID: seriesID, From: bartley, To: oasis, ArriveBy: arrive,
		Plan:    core.TripPlan{RouteKey: "BUS:158:62071>62139", LatestDeparture: leave, FirstBoardAt: leave},
		AlertAt: leave.Add(-15 * time.Minute),
	})
	require.NoError(h.t, err)
}

func (h *harness) openMenu(labels ...string) {
	h.t.Helper()
	h.command("start")
	for _, l := range labels {
		h.tap(l)
	}
}

func TestMenu_SubmenusAndBack(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.openMenu()
	require.Equal(t, emptyMenu, h.last())
	require.Equal(t, mainMenu, h.labels())
	sent := h.sender.count()
	h.tap("🧭 Plan a new trip")
	require.Equal(t, planMenu, h.labels())
	h.tap("⬅ Back")
	require.Equal(t, emptyMenu, h.last())
	h.tap("🗓 Manage trips")
	require.Equal(t, tripMenu, h.labels())
	h.tap("⬅ Back")
	require.Equal(t, mainMenu, h.labels())
	require.Equal(t, sent, h.sender.count(), "one message throughout")
}

// Each button starts its flow in the menu's message, and the first screen
// leads back to the menu it was opened from.
func TestMenu_OpensFlows(t *testing.T) {
	for name, tt := range map[string]struct {
		path []string
		want string
		back []string
	}{
		"ad-hoc":         {[]string{"🧭 Plan a new trip", "New ad-hoc trip"}, askStart, planMenu},
		"new recurring":  {[]string{"🧭 Plan a new trip", "New recurring trip"}, askStart, planMenu},
		"trips":          {[]string{"🗓 Manage trips", "Manage ad-hoc trips"}, "You have no scheduled trips.", tripMenu},
		"recurring list": {[]string{"🗓 Manage trips", "Manage recurring trips"}, noRecurring, tripMenu},
		"places":         {[]string{"📍 Manage places"}, "Your places.", mainMenu},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.setHome()
			h.openMenu()
			sent := h.sender.count()
			for _, l := range tt.path {
				h.tap(l)
			}
			requireContains(t, h.last(), tt.want)
			h.tap("⬅ Back")
			require.Equal(t, tt.back, h.labels())
			require.Equal(t, sent, h.sender.count(), "one message throughout")
		})
	}
}

func TestMenu_Preferences(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.openMenu("⚙️ Change preferences")
	require.Contains(t, h.labels(), "💾 Save")
}

// Flows opened by a command have no menu to go back to, even after one.
func TestMenu_CommandsHaveNoBack(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	for _, command := range []string{"plan", "places", "recurring", "trips"} {
		h.openMenu("🗓 Manage trips", "Manage recurring trips")
		h.command(command)
		require.NotContains(t, h.labels(), "⬅ Back", command)
	}
}

// Back still leads to the menu after going deeper into the flow.
func TestMenu_BackFromDeeper(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.addSeries(oasis, core.EveryDay)
	h.openMenu("🗓 Manage trips", "Manage recurring trips", "1", "⬅ Back", "⬅ Back")
	require.Equal(t, tripMenu, h.labels())

	h.openMenu("📍 Manage places", "🏠 Home", "⬅ Back", "⬅ Back")
	require.Equal(t, mainMenu, h.labels())

	h.addTrip(0, at(t, "12:17"), at(t, "13:00"))
	h.openMenu("🗓 Manage trips", "Manage ad-hoc trips", "1")
	require.Equal(t, []string{"❌ Cancel trip", "⬅ Back"}, h.labels())
	h.tap("⬅ Back")
	require.Equal(t, []string{"1", "⬅ Back"}, h.labels())
	h.tap("⬅ Back")
	require.Equal(t, tripMenu, h.labels())
	h.tap("⬅ Back")
	require.Equal(t, mainMenu, h.labels())
}

// It is Wed 16 Dec, 10:25.
func TestMenu_Glance(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	id := h.addSeries(oasis, 0b1111100)
	h.openMenu()
	require.Equal(t, "What would you like to do?\n\n"+
		"Next: <b>Home</b> → <b>OASIS LRT STATION (PE6)</b>, arrive by <b>09:00</b> tomorrow (Thu 17 Dec)\n"+
		"🔁 Mon, Tue, Wed, Thu, Fri", h.last(), "not planned yet")

	h.addTrip(id, at(t, "13:17"), at(t, "14:00"))
	h.openMenu()
	requireContains(t, h.last(), "leave by <b>13:17</b> today (Wed 16 Dec)\n🔁 Mon, Tue")

	h.addTrip(0, at(t, "10:20"), at(t, "11:00"))
	h.addTrip(0, at(t, "12:17"), at(t, "13:00"))
	h.openMenu()
	require.Equal(t, "What would you like to do?\n\n"+
		"🚶 On the way from <b>Home</b> to <b>OASIS LRT STATION (PE6)</b>, arrive by <b>11:00</b>\n\n"+
		"Next: <b>Home</b> → <b>OASIS LRT STATION (PE6)</b>, leave by <b>12:17</b> today (Wed 16 Dec)", h.last())
}
