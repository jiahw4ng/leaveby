package bot_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/core"
)

func (h *harness) savedPlaces() []core.SavedPlace {
	h.t.Helper()
	saved, err := h.store.SavedPlaces(context.Background(), userID)
	require.NoError(h.t, err)
	return saved
}

// addPlace goes through /places to save Oasis, up to the label.
func (h *harness) addPlace() {
	h.t.Helper()
	h.command("places")
	h.tap("➕ Add place")
	h.text("oasis lrt")
	h.tap("Yes")
}

func TestPlaces_NewUser(t *testing.T) {
	h := newHarness(t)
	h.command("places")
	require.Equal(t, "Your places\n\n🏠 <b>Home</b>\nNot set yet", h.last())
	require.Equal(t, []string{"🏠 Set home", "➕ Add place"}, h.labels())

	h.tap("🏠 Set home")
	requireContains(t, h.last(), "Where is home?")
	h.text("bartley mrt")
	h.tap("Yes")
	require.Equal(t, bartley, *h.user().Home)
}

func TestPlaces_HomeCommandIsAnAlias(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.command("home")
	requireContains(t, h.last(), "Your places\n\n🏠 <b>Home</b>\nBARTLEY MRT STATION (CC12)")
	require.Equal(t, []string{"🏠 Change home", "➕ Add place"}, h.labels())
}

func TestPlaces_Add(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.command("places")
	h.tap("➕ Add place")
	requireContains(t, h.last(), "Which place do you want to save?")
	h.text("oasis lrt")
	requireContains(t, h.last(), "Save this place?", "OASIS LRT STATION (PE6)")
	h.tap("Yes")
	requireContains(t, h.last(), "Enter a label for this location: <b>OASIS LRT STATION (PE6)</b>. Keep it within 20 characters (emojis allowed).")
	require.Empty(t, h.labels())

	h.text("  My \n work <3 ")
	require.Equal(t, "Saved <b>My work &lt;3</b>.\n\nYour places\n\n🏠 <b>Home</b>\nBARTLEY MRT STATION (CC12)\n\n"+
		"📍 <b>My work &lt;3</b>\nOASIS LRT STATION (PE6)\n\nTap 🗑 to delete a place.", h.last())
	require.Equal(t, []string{"🏠 Change home", "➕ Add place", "🗑 My work <3"}, h.labels())

	saved := h.savedPlaces()
	require.Len(t, saved, 1)
	assert.Equal(t, "My work <3", saved[0].Label)
	assert.Equal(t, oasis.Name, saved[0].Place.Name)
	assert.Equal(t, saved[0].ID, saved[0].Place.SavedID)
	assert.Equal(t, bartley, *h.user().Home, "home stays")

	// The list is live: add another from it, picked from several matches.
	h.tap("➕ Add place")
	h.text("tampines")
	h.tap("2")
	requireContains(t, h.last(), "Enter a label for this location: <b>TAMPINES HUB</b>")
	h.text("Gym")
	require.Len(t, h.savedPlaces(), 2)
}

func TestPlaces_LabelAskedAgain(t *testing.T) {
	const ask = "Enter a label for this location: <b>OASIS LRT STATION (PE6)</b>."
	family := "👨‍👩‍👧"
	for name, label := range map[string]string{
		"empty":             "",
		"spaces":            " \n ",
		"21 letters":        strings.Repeat("a", 21),
		"21 emoji":          strings.Repeat(family, 21),
		"a pile of accents": "a" + strings.Repeat("\u0301", 300),
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.addPlace()
			before := h.sender.count()
			h.text(label)
			require.Equal(t, before+1, h.sender.count())
			require.True(t, strings.HasPrefix(h.last(), ask), h.last())
			require.Empty(t, h.savedPlaces())

			h.text(strings.Repeat(family, 20)) // 20 as the user sees them
			require.Len(t, h.savedPlaces(), 1)
		})
	}

	t.Run("location", func(t *testing.T) {
		h := newHarness(t)
		h.addPlace()
		h.location(core.LatLng{Lat: 1.3, Lng: 103.8})
		require.True(t, strings.HasPrefix(h.last(), ask), h.last())
	})
}

func TestPlaces_LabelTaken(t *testing.T) {
	h := newHarness(t)
	h.addPlace()
	h.text("Work")
	h.addPlace()
	for _, label := range []string{"WORK", "home"} {
		h.text(label)
		requireContains(t, h.last(), "You already have a place called <b>"+label+"</b>.\n\nEnter a label for this location:")
		require.Len(t, h.savedPlaces(), 1)
	}
	h.text("Work 2")
	require.Len(t, h.savedPlaces(), 2)
}

func TestPlaces_TooMany(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.command("places")
	for i := range bot.MaxSavedPlaces - 1 {
		_, err := h.store.SavePlace(ctx, userID, fmt.Sprintf("Place %d", i), oasis)
		require.NoError(t, err)
	}
	// The last one is taken while the user types the label.
	h.addPlace()
	_, err := h.store.SavePlace(ctx, userID, "Last", oasis)
	require.NoError(t, err)
	h.text("Work")
	requireContains(t, h.last(), "You already have 10 saved places, the most I can keep. Delete one first.\n\nYour places")

	h.tap("➕ Add place")
	requireContains(t, h.last(), "You already have 10 saved places")
	h.tap("🗑 Last")
	h.tap("➕ Add place")
	requireContains(t, h.last(), "Which place do you want to save?")
}

func TestPlaces_Delete(t *testing.T) {
	h := newHarness(t)
	h.addPlace()
	h.text("Work")
	sent := h.sender.count()
	del, ok := h.sender.button(sent, "🗑 Work")
	require.True(t, ok)
	h.tap("🗑 Work")
	require.Equal(t, "Deleted Work.", h.notice)
	require.Equal(t, sent, h.sender.count(), "edited in place")
	require.Equal(t, []string{"🏠 Set home", "➕ Add place"}, h.labels())
	require.Empty(t, h.savedPlaces())

	h.tapOn(sent, del.Data) // a second tap before the edit showed
	require.Equal(t, "That place was removed.", h.notice)
	require.Equal(t, []string{"🏠 Set home", "➕ Add place"}, h.labels())

	h.tapOn(sent, "del:x")
	require.Equal(t, "This button has expired.", h.notice)
}

func TestPlaces_DeleteInUse(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	h.setHome()
	tr := h.scheduleTrip()
	h.addPlace()
	h.text("Work")
	work := h.savedPlaces()[0].Place

	to, from := tr, tr
	to.To = work
	from.From, from.To, from.ArriveBy = work, bartley, at(t, "14:00")
	from.Plan.LatestDeparture = at(t, "13:20")
	first, err := h.store.ScheduleTrip(ctx, userID, to)
	require.NoError(t, err)
	_, err = h.store.ScheduleTrip(ctx, userID, from)
	require.NoError(t, err)

	h.tap("🗑 Work")
	requireContains(t, h.last(), "<b>Work</b> is used by your trip to <b>OASIS LRT STATION (PE6)</b> by 13:00 today (Wed 16 Dec) and 1 other trip. "+
		"Cancel them with /trips first, or wait until the arrival time.\n\nYour places")
	require.Len(t, h.savedPlaces(), 1)

	_, err = h.store.CancelTrip(ctx, userID, first)
	require.NoError(t, err)
	h.clock.Set(at(t, "13:59")) // the other is under way
	h.tap("🗑 Work")
	requireContains(t, h.last(), "is used by your trip to <b>BARTLEY MRT STATION (CC12)</b> by 14:00 today (Wed 16 Dec). Cancel it")

	h.clock.Set(at(t, "14:00"))
	h.tap("🗑 Work")
	require.Empty(t, h.savedPlaces())
}
