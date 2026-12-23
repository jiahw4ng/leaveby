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

const placesList = "Your places. Tap one to see or change it."

func TestPlaces_NewUser(t *testing.T) {
	h := newHarness(t)
	h.command("places")
	require.Equal(t, placesList, h.last())
	require.Equal(t, []string{"🏠 Set home", "➕ Add place"}, h.labels())

	h.tap("🏠 Set home")
	requireContains(t, h.last(), "Where is home?")
	h.text("bartley mrt")
	h.tap("Yes")
	require.Equal(t, bartley, *h.user().Home)
	requireContains(t, h.last(), "Home set to <b>BARTLEY MRT STATION (CC12)</b>.\n\n🏠 <b>Home</b>")
}

func TestPlaces_HomeCommandIsAnAlias(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.command("home")
	require.Equal(t, placesList, h.last())
	require.Equal(t, []string{"🏠 Home", "➕ Add place"}, h.labels())
}

func TestPlaces_Home(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.command("places")
	sent := h.sender.count()
	h.tap("🏠 Home")
	require.Equal(t, "🏠 <b>Home</b>\n\n<b>BARTLEY MRT STATION (CC12)</b>\nBARTLEY MRT STATION", h.last())
	require.Equal(t, []string{"📍 Edit location", "⬅ Back"}, h.labels())
	h.tap("⬅ Back")
	require.Equal(t, placesList, h.last())
	require.Equal(t, sent, h.sender.count(), "edited in place")

	h.tap("🏠 Home")
	for _, data := range []string{"label", "del"} { // forged: home has neither
		h.tapOn(sent, data)
		require.Equal(t, "This button has expired.", h.notice, data)
		h.command("places")
		h.tap("🏠 Home")
		sent = h.sender.count()
	}

	h.tap("📍 Edit location")
	h.text("oasis lrt")
	requireContains(t, h.last(), "Replace your home, <b>BARTLEY MRT STATION (CC12)</b>, with this place?")
	h.tap("Yes")
	require.Equal(t, oasis, *h.user().Home)
	requireContains(t, h.last(), "🏠 <b>Home</b>\n\n<b>OASIS LRT STATION (PE6)</b>")
	require.Equal(t, []string{"📍 Edit location", "⬅ Back"}, h.labels())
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
	require.Equal(t, "Saved <b>My work &lt;3</b>.\n\n"+placesList, h.last())
	require.Equal(t, []string{"🏠 Home", "📍 My work <3", "➕ Add place"}, h.labels())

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

	h.tap("📍 Gym")
	require.Equal(t, "📍 <b>Gym</b>\n\n<b>TAMPINES HUB</b>\n1 TAMPINES WALK SINGAPORE 528523", h.last())
	require.Equal(t, []string{"✏️ Edit label", "📍 Edit location", "🗑 Delete", "⬅ Back"}, h.labels())
}

func TestPlaces_EditLabel(t *testing.T) {
	h := newHarness(t)
	h.addPlace()
	h.text("Gym")
	h.addPlace()
	h.text("work")
	id := h.savedPlaces()[1].ID

	h.tap("📍 work")
	h.tap("✏️ Edit label")
	const ask = "Enter a new label for <b>work</b>. Keep it within 20 characters (emojis allowed)."
	require.Equal(t, ask, h.last())
	h.text(strings.Repeat("a", 21))
	require.Equal(t, ask, h.last())
	for _, taken := range []string{"GYM", "Home"} {
		h.text(taken)
		require.Equal(t, "You already have a place called <b>"+taken+"</b>.\n\n"+ask, h.last())
	}
	h.text("Work") // its own label, in another case
	require.Equal(t, "Label changed.\n\n📍 <b>Work</b>\n\n<b>OASIS LRT STATION (PE6)</b>\nOASIS LRT STATION", h.last())
	saved := h.savedPlaces()
	require.Len(t, saved, 2)
	assert.Equal(t, "Work", saved[1].Label)
	assert.Equal(t, id, saved[1].ID)
	h.tap("⬅ Back")
	require.Equal(t, []string{"🏠 Set home", "📍 Gym", "📍 Work", "➕ Add place"}, h.labels())
}

const workWarning = "⚠️ Any trip from or to <b>Work</b> that you haven't left for yet will use the new location too, and so will recurring trips. " +
	"I'll plan it again, so its route and leave time may change."

// workTrip is a harness with home at Bartley, Work saved at Oasis and a trip
// between them for 13:00, by bus 158 and the NE line.
func workTrip(t *testing.T) (*harness, int64) {
	t.Helper()
	h := newHarness(t)
	h.setHome()
	h.save("Work", oasis)
	h.command("plan")
	h.tap("🏠 Home")
	h.tap("📍 Work")
	for _, label := range []string{"Today", "13", "13:00", "1", "🔔 Set alert", "Yes"} {
		h.tap(label)
	}
	tr, ok := h.trip()
	require.True(t, ok)
	h.router.Reset()
	return h, tr.ID
}

func (h *harness) editLocation(place string) {
	h.t.Helper()
	h.command("places")
	h.tap(place)
	h.tap("📍 Edit location")
}

func (h *harness) tripByID(id int64) bot.Trip {
	h.t.Helper()
	got, ok, err := h.store.Trip(context.Background(), userID, id)
	require.NoError(h.t, err)
	require.True(h.t, ok)
	return got
}

func TestPlaces_EditLocationMovesTrips(t *testing.T) {
	h, id := workTrip(t)
	work := h.savedPlaces()[0]
	before := h.tripByID(id)

	h.editLocation("📍 Work")
	requireContains(t, h.last(), "What is the new location of <b>Work</b>?", workWarning)
	h.text("oasis lrt")
	requireContains(t, h.last(), "Change the location of <b>Work</b> to this place?")
	h.tap("No")
	requireContains(t, h.last(), "Send another place name")
	require.Equal(t, work, h.savedPlaces()[0])

	h.text("tampines") // still the same edit
	h.tap("1")
	require.Equal(t, "Changed the location of <b>Work</b>. I planned this trip again:\n\n"+
		"<b>TAMPINES MALL</b> by 13:00 today (Wed 16 Dec)\nLeave by <b>12:17</b> · 🚌 158 › 🟣 NE\n\n"+
		"📍 <b>Work</b>\n\n<b>TAMPINES MALL</b>\n4 TAMPINES CENTRAL 5 SINGAPORE 529510", h.last())
	require.Equal(t, []string{"✏️ Edit label", "📍 Edit location", "🗑 Delete", "⬅ Back"}, h.labels())
	assert.Equal(t, bartley.LatLng, h.router.Calls()[0].From)
	assert.Equal(t, tampines[0].LatLng, h.router.Calls()[0].To)

	moved := h.savedPlaces()
	require.Len(t, moved, 1)
	assert.Equal(t, work.ID, moved[0].ID)
	assert.Equal(t, tampines[0].LatLng, moved[0].Place.LatLng)
	got := h.tripByID(id)
	assert.Equal(t, moved[0].Place, got.To)
	assert.Equal(t, before.Plan.RouteKey, got.Plan.RouteKey, "the same route, planned again")
	assert.True(t, before.Plan.LatestDeparture.Equal(got.Plan.LatestDeparture))
	assert.True(t, before.Plan.SafeDeparture.Equal(got.Plan.SafeDeparture))
	assert.True(t, before.AlertAt.Equal(got.AlertAt))

	h.tap("🗑 Delete")
	requireContains(t, h.last(), "<b>Work</b> is used by your trip", "TAMPINES MALL")
}

func TestPlaces_EditHomeMovesTrips(t *testing.T) {
	h, id := workTrip(t)
	h.router.Routes = h.router.Routes[1:] // the trip's route is gone: bus 146 is left
	h.editLocation("🏠 Home")
	requireContains(t, h.last(), "⚠️ Any trip from or to <b>Home</b>")
	h.text("tampines")
	h.tap("1")
	h.tap("Yes")
	requireContains(t, h.last(), "Changed the location of <b>Home</b>. I planned this trip again:",
		"<b>OASIS LRT STATION (PE6)</b> by 13:00 today (Wed 16 Dec)\nLeave by <b>12:10</b> · 🚌 146")
	require.Equal(t, tampines[0], *h.user().Home)
	got := h.tripByID(id)
	assert.Equal(t, tampines[0], got.From)
	assert.True(t, at(t, "12:10").Equal(got.Plan.LatestDeparture))
	assert.True(t, at(t, "11:55").Equal(got.AlertAt))
}

func TestPlaces_EditLocationRefused(t *testing.T) {
	for name, tt := range map[string]struct {
		setUp func(*harness)
		query string
		want  string
	}{
		"no route on time": {
			setUp: func(h *harness) { h.router.Routes = nil }, query: "tampines",
			want: "I didn't change <b>Work</b>: with that location, your trip to <b>OASIS LRT STATION (PE6)</b> by 13:00 today (Wed 16 Dec) would no longer work.",
		},
		"the other end of the trip": {
			setUp: func(*harness) {}, query: "bartley mrt",
			want: "I didn't change <b>Work</b>: with that location, your trip to <b>OASIS LRT STATION (PE6)</b>",
		},
		"routing down": {
			setUp: func(h *harness) { h.router.FailAll() }, query: "tampines",
			want: "I didn't change <b>Work</b>, because I couldn't plan your trips again right now.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, id := workTrip(t)
			trip, saved := h.tripByID(id), h.savedPlaces()
			tt.setUp(h)
			h.editLocation("📍 Work")
			h.text(tt.query)
			h.tap(map[bool]string{true: "1", false: "Yes"}[tt.query == "tampines"])
			requireContains(t, h.last(), tt.want, "📍 <b>Work</b>\n\n<b>OASIS LRT STATION (PE6)</b>")
			require.Equal(t, saved, h.savedPlaces())
			require.Equal(t, trip, h.tripByID(id))
		})
	}
}

func TestPlaces_EditLocationKeepsATripUnderWay(t *testing.T) {
	h, id := workTrip(t)
	h.clock.Set(at(t, "12:30"))
	h.editLocation("📍 Work")
	h.text("tampines")
	h.tap("1")
	requireContains(t, h.last(), "Changed the location of <b>Work</b>.\n\n📍 <b>Work</b>")
	require.Empty(t, h.router.Calls())
	require.Equal(t, oasis, h.tripByID(id).To)
}

// A place deleted elsewhere while it is open or being edited.
func TestPlaces_Gone(t *testing.T) {
	for name, act := range map[string]func(*harness, func()){
		"open":  func(h *harness, del func()) { h.tap("⬅ Back"); del(); h.tap("📍 Work") },
		"label": func(h *harness, del func()) { h.tap("✏️ Edit label"); del(); h.text("Office") },
		"location": func(h *harness, del func()) {
			h.tap("📍 Edit location")
			h.text("bartley mrt")
			del()
			h.tap("Yes")
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.addPlace()
			h.text("Work")
			h.tap("📍 Work")
			act(h, func() {
				_, err := h.store.DeletePlace(context.Background(), userID, h.savedPlaces()[0].ID, h.clock.Now())
				require.NoError(t, err)
			})
			require.Equal(t, "That place was removed.\n\n"+placesList, h.last())
			require.Equal(t, []string{"🏠 Set home", "➕ Add place"}, h.labels())
			require.Empty(t, h.savedPlaces())
		})
	}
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
	requireContains(t, h.last(), "You already have 10 saved places, the most I can keep. Delete one first.\n\n"+placesList)

	h.tap("➕ Add place")
	requireContains(t, h.last(), "You already have 10 saved places")
	h.tap("📍 Last")
	h.tap("🗑 Delete")
	h.tap("➕ Add place")
	requireContains(t, h.last(), "Which place do you want to save?")
}

func TestPlaces_Delete(t *testing.T) {
	h := newHarness(t)
	h.addPlace()
	h.text("Work")
	sent := h.sender.count()
	h.tap("📍 Work")
	h.tap("🗑 Delete")
	require.Equal(t, "Deleted <b>Work</b>.\n\n"+placesList, h.last())
	require.Equal(t, sent, h.sender.count(), "edited in place")
	require.Equal(t, []string{"🏠 Set home", "➕ Add place"}, h.labels())
	require.Empty(t, h.savedPlaces())

	h.tapOn(sent, "sp:x")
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

	h.tap("📍 Work")
	h.tap("🗑 Delete")
	requireContains(t, h.last(), "<b>Work</b> is used by your trip to <b>OASIS LRT STATION (PE6)</b> by 13:00 today (Wed 16 Dec) and 1 other trip. "+
		"Cancel them with /trips first, or wait until the arrival time.\n\n📍 <b>Work</b>")
	require.Len(t, h.savedPlaces(), 1)

	_, err = h.store.CancelTrip(ctx, userID, first)
	require.NoError(t, err)
	h.clock.Set(at(t, "13:59")) // the other is under way
	h.tap("🗑 Delete")
	requireContains(t, h.last(), "is used by your trip to <b>BARTLEY MRT STATION (CC12)</b> by 14:00 today (Wed 16 Dec). Cancel it")

	h.clock.Set(at(t, "14:00"))
	h.tap("🗑 Delete")
	require.Empty(t, h.savedPlaces())
}
