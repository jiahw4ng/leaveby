package bot_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/core"
)

const (
	askStart  = "What is your starting location?"
	askDest   = "What is your destination?"
	askSave   = "Would you like to save this location?"
	sameEnds  = "Your trip can't start and end at the same place. Pick another."
	startHome = "<b>Start:</b> BARTLEY MRT STATION (CC12)\n(Home)\n\n"
	placeGone = "That place was removed."
)

// save saves p under label, behind the bot's back.
func (h *harness) save(label string, p core.Place) int64 {
	h.t.Helper()
	id, err := h.store.SavePlace(context.Background(), userID, label, p)
	require.NoError(h.t, err)
	return id
}

func (h *harness) conversation() bot.Conversation {
	h.t.Helper()
	c, ok, err := h.store.Conversation(context.Background(), userID)
	require.NoError(h.t, err)
	require.True(h.t, ok)
	return c
}

func TestChooser_SavedPlaces(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	work := h.save("Work", oasis)
	h.save("Gym", tampines[0])

	h.command("plan")
	sent := h.sender.count()
	require.Equal(t, askStart, h.last())
	require.Equal(t, []string{"🏠 Home", "📍 Work", "📍 Gym", "Other location"}, h.labels())
	h.tap("📍 Work")
	require.Equal(t, "<b>Start:</b> OASIS LRT STATION (PE6)\n(Work)\n\n"+askDest, h.last())
	require.Equal(t, []string{"🏠 Home", "📍 Gym", "Other location"}, h.labels(), "without the start")
	h.tap("🏠 Home")
	require.Equal(t, "<b>Start:</b> OASIS LRT STATION (PE6)\n(Work)\n\nTo\n\n<b>Destination:</b> BARTLEY MRT STATION (CC12)\n(Home)\n\nWhen do you need to arrive?", h.last())
	require.Equal(t, sent, h.sender.count(), "edited in place")

	plan := h.conversation().Plan
	assert.Equal(t, work, plan.From.SavedID, "the trip will use the saved place")
	assert.Equal(t, bartley, *plan.To)
}

func TestChooser_OtherLocationAndBack(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.command("plan")
	h.tap("Other location")
	require.Equal(t, "Enter a place name, postal code or address, or share a location.", h.last())
	require.Equal(t, []string{"‹ Back"}, h.labels())
	h.tap("‹ Back")
	require.Equal(t, askStart, h.last())

	h.tap("Other location")
	h.text("tampines")
	h.tap("None of these")
	requireContains(t, h.last(), "Send another place name")
	h.tap("‹ Back")
	require.Equal(t, askStart, h.last())

	h.tap("Other location")
	h.text("tampines")
	h.tap("1")
	require.Equal(t, "📍 <b>TAMPINES MALL</b>\n4 TAMPINES CENTRAL 5 SINGAPORE 529510\n\n"+askSave, h.last())
	require.Equal(t, []string{"Yes", "No"}, h.labels())
	h.tap("No")
	require.Equal(t, "<b>Start:</b> TAMPINES MALL\n\n"+askDest, h.last())
	require.Empty(t, h.savedPlaces())

	// The route is searched from the start chosen.
	h.text("oasis lrt")
	h.tap("Yes")
	h.tap("No")
	h.tap("Today")
	h.tap("13")
	h.tap("13:00")
	require.Equal(t, tampines[0].LatLng, h.router.Calls()[0].From)
	h.tap("1")
	requireContains(t, h.last(), "📍 <b>TAMPINES MALL</b>")
}

func TestChooser_SaveTheLocation(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.save("Gym", tampines[0])
	h.command("plan")
	h.tap("🏠 Home")
	h.text("oasis lrt")
	h.tap("Yes")
	h.tap("Yes")
	const ask = "Enter a label for this location: <b>OASIS LRT STATION (PE6)</b>. Keep it within 20 characters (emojis allowed)."
	require.Equal(t, ask, h.last())
	h.text("this label is too long")
	require.Equal(t, ask, h.last())
	h.text("gym")
	require.Equal(t, "You already have a place called <b>gym</b>.\n\n"+ask, h.last())
	h.text("Work")
	require.Contains(t, h.sender.texts(), "Saved <b>Work</b>.")
	requireContains(t, h.last(), "<b>Destination:</b> OASIS LRT STATION (PE6)\n(Work)\n\nWhen do you need to arrive")

	saved := h.savedPlaces()
	require.Len(t, saved, 2)
	assert.Equal(t, oasis.LatLng, saved[1].Place.LatLng)
	assert.Equal(t, saved[1].ID, h.conversation().Plan.To.SavedID)

	// As a start, it leads to the destination.
	h.command("plan")
	h.text("tampines")
	h.tap("2")
	h.tap("Yes")
	h.text("Hub")
	require.Equal(t, "<b>Start:</b> TAMPINES HUB\n(Hub)\n\n"+askDest, h.last())
	require.Equal(t, []string{"🏠 Home", "📍 Gym", "📍 Work", "Other location"}, h.labels())
}

func TestChooser_SimilarToASavedPlace(t *testing.T) {
	near := oasis.LatLng
	near.Lat += 0.0001 // about 11 m
	setUp := func(t *testing.T) (*harness, int64) {
		h := newHarness(t)
		h.setHome()
		work := h.save("Work", oasis)
		h.command("plan")
		h.tap("🏠 Home")
		h.location(near)
		h.tap("Yes")
		requireContains(t, h.last(), "This location is similar to your existing saved place <b>Work</b>. Use that instead?")
		return h, work
	}
	t.Run("yes", func(t *testing.T) {
		h, work := setUp(t)
		h.tap("Yes")
		requireContains(t, h.last(), "<b>Destination:</b> OASIS LRT STATION (PE6)\n(Work)\n\nWhen do you need to arrive")
		assert.Equal(t, work, h.conversation().Plan.To.SavedID)
	})
	t.Run("no", func(t *testing.T) {
		h, _ := setUp(t)
		h.tap("No")
		requireContains(t, h.last(), "Shared location", askSave)
		h.tap("No")
		to := h.conversation().Plan.To
		assert.Equal(t, near, to.LatLng)
		assert.Zero(t, to.SavedID)
	})
	t.Run("home", func(t *testing.T) {
		h, _ := setUp(t)
		h.command("plan")
		h.text("bartley mrt")
		h.tap("Yes")
		requireContains(t, h.last(), "similar to your existing saved place <b>Home</b>")
		h.tap("Yes")
		require.Equal(t, startHome+askDest, h.last())
	})
}

func TestChooser_SaveNotOfferedWhenFull(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	fill := func(n int) {
		for i := range n {
			h.save(fmt.Sprintf("Place %d", i), core.Place{Name: "X", LatLng: core.LatLng{Lat: 1.3 + float64(i)/1000, Lng: 103.8}})
		}
	}
	fill(bot.MaxSavedPlaces - 1)
	h.command("plan")
	h.tap("🏠 Home")
	h.text("oasis lrt")
	h.tap("Yes")
	h.tap("Yes")
	h.save("Last", tampines[0]) // elsewhere, before the label is typed
	h.text("Work")
	requireContains(t, h.sender.texts()[h.sender.count()-2], "You already have 10 saved places")
	requireContains(t, h.last(), "When do you need to arrive")

	h.command("plan")
	h.tap("🏠 Home")
	h.text("oasis lrt")
	h.tap("Yes")
	require.Equal(t, startHome+"To\n\n<b>Destination:</b> OASIS LRT STATION (PE6)\n\nWhen do you need to arrive?", h.last(), "the place is named once")
}

func TestChooser_SavedPlaceRemoved(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	id := h.save("Work", oasis)
	h.command("plan")
	_, err := h.store.DeletePlace(context.Background(), userID, id, h.clock.Now())
	require.NoError(t, err)
	h.tap("📍 Work")
	require.Equal(t, placeGone+"\n\n"+askStart, h.last())
	require.Equal(t, []string{"🏠 Home", "Other location"}, h.labels())

	h.tapOn(h.sender.count(), "sp:x")
	require.Equal(t, "This button has expired.", h.notice)
}

func TestChooser_SameStartAndDestination(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.planTo("oasis lrt", "13", "00")
	calls := len(h.router.Calls())

	h.tap("🏁 Change destination")
	h.text("bartley mrt")
	h.tap("Yes")
	requireContains(t, h.last(), sameEnds+"\n\nWhat is your new destination, instead of <b>OASIS LRT STATION (PE6)</b>?")
	require.Len(t, h.router.Calls(), calls, "refused before searching")

	h.command("plan")
	h.tap("🏠 Home")
	h.tapOn(h.sender.count(), "sp:0") // forged: home is left out
	requireContains(t, h.last(), sameEnds+"\n\n"+startHome+askDest)
}
