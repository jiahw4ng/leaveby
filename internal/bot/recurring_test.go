package bot_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/core"
)

const (
	noRecurring = "You have no recurring trips. Add one, and I'll plan it and alert you on the days you choose."
	newButton   = "➕ New recurring trip"
)

func (h *harness) series() []bot.RecurringTrip {
	h.t.Helper()
	all, err := h.store.RecurringTrips(context.Background(), userID)
	require.NoError(h.t, err)
	return all
}

// addSeries saves home to Oasis on days at 09:00, behind the bot's back.
func (h *harness) addSeries(to core.Place, days core.Days) int64 {
	h.t.Helper()
	w := core.Weekly{Days: days, Minute: 9 * 60}
	id, err := h.store.SaveRecurringTrip(context.Background(), userID, bot.RecurringTrip{
		From: *h.user().Home, To: to, Weekly: w, Next: w.Next(h.clock.Now()),
	})
	require.NoError(h.t, err)
	return id
}

// It is Wed 16 Dec, 10:25.
func TestRecurring_Add(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	work := h.save("Work", oasis)
	h.command("recurring")
	require.Equal(t, noRecurring, h.last())
	require.Equal(t, []string{newButton}, h.labels())
	sent := h.sender.count()

	h.tap(newButton)
	require.Equal(t, askStart, h.last())
	h.tap("🏠 Home")
	h.tap("📍 Work")
	const ends = "<b>Start:</b> BARTLEY MRT STATION (CC12)\n(Home)\n\nTo\n\n<b>Destination:</b> OASIS LRT STATION (PE6)\n(Work)\n\n"
	require.Equal(t, ends+"When do you need to arrive? Pick the hour.", h.last())
	require.Len(t, h.labels(), 25, "every hour, and Back")
	h.tap("‹ Back")
	requireContains(t, h.last(), askDest)
	h.tap("📍 Work")
	h.tap("09")
	require.Equal(t, "Arrive at <b>OASIS LRT STATION (PE6)</b> at <b>09</b>:__. Which minute?", h.last())
	h.tap("09:00")
	require.Equal(t, ends+"Arrive by <b>09:00</b>. On which days?", h.last())
	require.Equal(t, []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun", "Select all", "Clear all", "Done", "‹ Back"}, h.labels())

	h.tap("Done")
	require.Equal(t, "Pick at least one day.", h.notice)
	h.tap("Select all")
	require.Equal(t, "✅ Sun", h.labels()[6])
	h.tap("Clear all")
	h.tap("Mon")
	h.tap("Wed")
	h.tap("Fri")
	h.tap("✅ Fri")
	require.Equal(t, []string{"✅ Mon", "Tue", "✅ Wed", "Thu", "Fri"}, h.labels()[:5])
	h.tap("Done")
	requireContains(t, h.last(), "Save this recurring trip?\n\n"+ends+"🔁 <b>Mon, Wed</b>, arriving by <b>09:00</b>",
		"alert you 15 min before you need to leave. The first trip is on Mon 21 Dec.")
	h.tap("Yes")
	require.Equal(t, "🔁 Recurring trip saved. The first trip is on Mon 21 Dec.\n\n"+
		"Your recurring trips. Tap a number to see or delete one.\n\n"+
		"1️⃣ <b>Mon, Wed 09:00</b>\n<b>Start:</b> Home\n<b>Dest:</b> OASIS LRT STATION (PE6)", h.last())
	require.Equal(t, []string{"1", newButton}, h.labels())
	require.Equal(t, sent, h.sender.count(), "one message throughout")

	all := h.series()
	require.Len(t, all, 1)
	assert.Equal(t, bartley, all[0].From)
	assert.Equal(t, work, all[0].To.SavedID)
	assert.Equal(t, core.Weekly{Days: 0b1010000, Minute: 540}, all[0].Weekly)
	assert.True(t, time.Date(2026, 12, 21, 9, 0, 0, 0, h.clock.Now().Location()).Equal(all[0].Next))
}

// An arrival today too close to plan ahead is left to an ad-hoc trip.
func TestRecurring_FirstTripIsPlannedAhead(t *testing.T) {
	for _, tt := range []struct{ hour, want string }{
		{"12", "The first trip is tomorrow (Thu 17 Dec). For the one today (Wed 16 Dec), plan an ad-hoc trip with /start."}, // to plan at 09:45
		{"13", "The first trip is today (Wed 16 Dec)."},                                                                     // at 10:45
	} {
		h := newHarness(t)
		h.setHome()
		h.save("Work", oasis)
		h.command("recurring")
		for _, label := range []string{newButton, "🏠 Home", "📍 Work", tt.hour, tt.hour + ":00", "Select all", "Done"} {
			h.tap(label)
		}
		requireContains(t, h.last(), "🔁 <b>Every day</b>", tt.want)
		h.tap("No")
		requireContains(t, h.last(), "OK, not saved.\n\n"+noRecurring)
		require.Empty(t, h.series())
	}
}

func TestRecurring_WithoutHomeSetsItFirst(t *testing.T) {
	h := newHarness(t)
	h.command("recurring")
	h.tap(newButton)
	requireContains(t, h.last(), "First, I need your home", "Where is home?")
	h.text("bartley mrt")
	h.tap("Yes")
	requireContains(t, h.last(), "Home set to", askStart)
	h.tap("🏠 Home")
	h.text("oasis lrt")
	h.tap("Yes")
	h.tap("No")
	requireContains(t, h.last(), "Pick the hour.")
}

func TestRecurring_AtMostFive(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	for range bot.MaxRecurringTrips {
		h.addSeries(oasis, core.EveryDay)
	}
	h.command("recurring")
	h.tap(newButton)
	requireContains(t, h.last(), "You already have 5 recurring trips, the most I can keep. Delete one first.\n\nYour recurring trips.")
}

func TestRecurring_OpenAndDelete(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	id := h.addSeries(oasis, core.EveryDay)
	other := h.addSeries(tampines[0], 0b1000000)

	h.command("recurring")
	h.tap("1")
	require.Equal(t, "🔁 <b>Every day 09:00</b>\n<b>Start:</b> Home\n<b>Dest:</b> OASIS LRT STATION (PE6)\n\n"+
		"Next trip: tomorrow (Thu 17 Dec)\nI'll plan it at 06:45, tomorrow (Thu 17 Dec).", h.last())
	require.Equal(t, []string{"🗑 Delete", "⬅ Back"}, h.labels())

	leave := at(t, "12:17")
	_, err := h.store.ScheduleTrip(context.Background(), userID, bot.Trip{
		SeriesID: id, From: bartley, To: oasis, ArriveBy: at(t, "13:00"),
		Plan:    core.TripPlan{RouteKey: "BUS:158:62071>62139", LatestDeparture: leave, FirstBoardAt: leave},
		AlertAt: at(t, "12:02"),
	})
	require.NoError(t, err)
	h.tap("⬅ Back")
	h.tap("1")
	requireContains(t, h.last(), "Next trip: today (Wed 16 Dec), leave by <b>12:17</b>\n🚌 158\n🔔 Alert at <b>12:02</b>")

	h.command("trips")
	require.Equal(t, "You have no other scheduled trips. Your recurring trips are in /recurring.", h.last())

	h.command("recurring")
	h.tap("1")
	h.tap("🗑 Delete")
	requireContains(t, h.last(), "Delete this recurring trip?", "This also cancels its trip on Wed 16 Dec, and that trip's alert.")
	h.tap("No")
	require.Equal(t, []string{"🗑 Delete", "⬅ Back"}, h.labels())
	require.Len(t, h.series(), 2)
	h.tap("🗑 Delete")
	h.tap("Yes")
	requireContains(t, h.last(), "Recurring trip deleted.\n\nYour recurring trips.", "TAMPINES MALL")
	require.Equal(t, other, h.series()[0].ID)
	require.Empty(t, h.trips())

	// One deleted elsewhere since its button was shown.
	_, err = h.store.DeleteRecurringTrip(context.Background(), userID, other)
	require.NoError(t, err)
	h.tap("1")
	require.Equal(t, "That recurring trip was deleted.\n\n"+noRecurring, h.last())
}

func TestRecurring_PlacesInUse(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	work := oasis
	work.SavedID = h.save("Work", oasis)
	h.addSeries(work, 0b1000000)

	h.command("places")
	h.tap("📍 Work")
	h.tap("🗑 Delete")
	requireContains(t, h.last(), "<b>Work</b> is used by your recurring trip to <b>OASIS LRT STATION (PE6)</b> (Mon 09:00). Delete it with /recurring first.")
	require.Len(t, h.savedPlaces(), 1)

	h.tap("📍 Edit location")
	h.text("bartley mrt")
	h.tap("Yes")
	requireContains(t, h.last(), "I didn't change <b>Work</b>: your recurring trip to <b>OASIS LRT STATION (PE6)</b> (Mon 09:00) would start and end at the same place.")
	require.Equal(t, oasis.LatLng, h.savedPlaces()[0].Place.LatLng)

	h.tap("📍 Edit location")
	h.text("tampines")
	h.tap("1")
	requireContains(t, h.last(), "Changed the location of <b>Work</b>.")
	require.Equal(t, tampines[0].LatLng, h.series()[0].To.LatLng, "it follows")
	h.editLocation("🏠 Home")
	h.text("oasis lrt")
	h.tap("Yes")
	require.Equal(t, oasis, h.series()[0].From)
}
