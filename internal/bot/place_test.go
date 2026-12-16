package bot_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/core"
)

func TestStart_NewUserSetsHome(t *testing.T) {
	h := newHarness(t)
	h.command("start")
	requireContains(t, h.last(), "Where is home?")

	h.text("Bartley MRT")
	requireContains(t, h.last(), "Set this as your home?", "BARTLEY MRT STATION (CC12)")
	require.Equal(t, []string{"Yes", "No"}, h.labels())

	h.tap("Yes")
	requireContains(t, h.last(), "Home set to <b>BARTLEY MRT STATION (CC12)</b>", "/plan")
	require.Equal(t, bartley, *h.user().Home)
	require.False(t, h.inFlow())
	require.Empty(t, h.labels(), "no buttons left to tap")
}

func TestStart_ReturningUser(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.command("start")
	requireContains(t, h.last(), "Welcome back", "BARTLEY")
	require.False(t, h.inFlow())
}

func TestHome_ReplacingAsksFirst(t *testing.T) {
	h := newHarness(t)
	h.setHome()

	h.command("home")
	requireContains(t, h.last(), "Your home is <b>BARTLEY MRT STATION (CC12)</b>")
	h.text("oasis lrt")
	requireContains(t, h.last(), "Replace your home, <b>BARTLEY MRT STATION (CC12)</b>, with this place?", "OASIS LRT STATION (PE6)")

	h.tap("No")
	requireContains(t, h.last(), "OK. Send another place name, postal code or address, or share your location (📎 › Location).")
	require.Equal(t, bartley, *h.user().Home)

	h.text("oasis lrt")
	h.tap("Yes")
	require.Equal(t, oasis, *h.user().Home)
}

func TestPlace_Candidates(t *testing.T) {
	h := newHarness(t)
	h.command("home")
	h.text("tampines")
	requireContains(t, h.last(), "Which one?", "1. <b>TAMPINES MALL</b>", "4 TAMPINES CENTRAL 5")
	require.Equal(t, []string{"1. TAMPINES MALL", "2. TAMPINES HUB", "3. TAMPINES WEST CC", "None of these"}, h.labels())

	h.tap("2. TAMPINES HUB")
	// A first home needs no second confirmation (UC08 1a).
	require.Equal(t, tampines[1], *h.user().Home)
	require.False(t, h.inFlow())
}

func TestPlace_CandidateForExistingHomeAsksToReplace(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.command("home")
	h.text("tampines")
	h.tap("1. TAMPINES MALL")
	requireContains(t, h.last(), "Replace your home", "TAMPINES MALL")
	h.tap("Yes")
	require.Equal(t, tampines[0], *h.user().Home)
}

func TestPlace_NoneOfThese(t *testing.T) {
	h := newHarness(t)
	h.command("home")
	h.text("tampines")
	h.tap("None of these")
	requireContains(t, h.last(), "OK. Send another place name, postal code or address")
	require.Nil(t, h.user().Home)

	h.text("bartley mrt") // still asking for a place
	h.tap("Yes")
	require.Equal(t, bartley, *h.user().Home)
}

func TestPlace_NoMatch(t *testing.T) {
	h := newHarness(t)
	h.command("home")
	h.text("Nowhere <b>")
	requireContains(t, h.last(), "I couldn't find “Nowhere &lt;b&gt;”")
	require.True(t, h.inFlow())
}

func TestPlace_TooMany(t *testing.T) {
	h := newHarness(t)
	var many []core.Place
	for i := range 8 {
		many = append(many, core.Place{Name: fmt.Sprintf("BEDOK %d", i), LatLng: core.LatLng{Lat: 1.32 + float64(i)/100, Lng: 103.93}})
	}
	h.places.search["bedok"] = many
	h.command("home")
	h.text("bedok")
	requireContains(t, h.last(), "matches too many places")
}

func TestPlace_MorePagesThanShownIsTooMany(t *testing.T) {
	h := newHarness(t)
	h.places.found["tampines"] = 120 // OneMap returned one page of many
	h.command("home")
	h.text("tampines")
	requireContains(t, h.last(), "matches too many places")
}

func TestPlace_SharedLocationKeepsItsCoordinates(t *testing.T) {
	h := newHarness(t)
	pin := core.LatLng{Lat: 1.34301, Lng: 103.87999}
	h.places.reverse[pin] = core.Place{Name: "BLK 12 BARTLEY RD", LatLng: core.LatLng{Lat: 1.3431, Lng: 103.8801}}
	h.command("home")
	h.location(pin)
	requireContains(t, h.last(), "Set this as your home?", "BLK 12 BARTLEY RD")
	h.tap("Yes")
	require.Equal(t, pin, h.user().Home.LatLng)
	require.Equal(t, "BLK 12 BARTLEY RD", h.user().Home.Name)
}

func TestPlace_SharedLocationWithoutAddress(t *testing.T) {
	h := newHarness(t)
	pin := core.LatLng{Lat: 1.3, Lng: 103.8}
	h.command("home")
	h.location(pin)
	requireContains(t, h.last(), "Shared location")
	h.tap("Yes")
	require.Equal(t, core.Place{Name: "Shared location", LatLng: pin}, *h.user().Home)
}

func TestPlace_SearchDown(t *testing.T) {
	h := newHarness(t)
	h.places.fail = true
	h.command("home")
	h.text("bartley mrt")
	requireContains(t, h.last(), "Place search isn't working")
	require.True(t, h.inFlow())

	h.places.fail = false
	h.text("bartley mrt")
	h.tap("Yes")
	require.Equal(t, bartley, *h.user().Home)
}

func TestPlace_NewSearchReplacesCandidates(t *testing.T) {
	h := newHarness(t)
	h.command("home")
	h.text("tampines")
	list := h.sender.count()
	h.text("bartley mrt")
	require.Empty(t, h.sender.get(list).buttons, "old candidates lose their buttons")
	h.tap("Yes")
	require.Equal(t, bartley, *h.user().Home)
}
