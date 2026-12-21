package bot_test

import (
	"context"
	"net/url"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/bot"
)

const mapURL = "https://leaveby.example/map"

// mapButton is the Map button of message id, and the message ID its address
// carries.
func (h *harness) mapButton(id int) (bot.Button, int) {
	h.t.Helper()
	b, ok := h.sender.button(id, "🗺 Map")
	require.True(h.t, ok, "no Map button; buttons: %v", h.labels())
	u, err := url.Parse(b.WebApp)
	require.NoError(h.t, err)
	msgID, ok := bot.MapMessageID(u.Query())
	require.True(h.t, ok, "no message ID in %s", b.WebApp)
	return b, msgID
}

func (h *harness) chosenRoute(msgID int) (bot.MapRoute, bool) {
	h.t.Helper()
	r, ok, err := h.bot.ChosenRoute(context.Background(), userID, msgID)
	require.NoError(h.t, err)
	return r, ok
}

func TestMap_ButtonOpensTheChosenRoute(t *testing.T) {
	h := newHarness(t)
	h.bot.MapURL = mapURL
	h.setHome()
	h.planTo("oasis lrt", "13", "00")
	id := h.sender.count()

	h.tap("1")
	require.Equal(t, []string{"🔔 Set alert", "🗺 Map", "‹ Back"}, h.labels())
	b, msgID := h.mapButton(id)
	require.Equal(t, mapURL+"?m="+strconv.Itoa(id), b.WebApp)
	require.Empty(t, b.Data)
	require.Equal(t, id, msgID)

	r, ok := h.chosenRoute(msgID)
	require.True(t, ok)
	require.Equal(t, bartley, r.From, "from home")
	require.Equal(t, oasis, r.To)
	require.WithinDuration(t, at(t, "13:00"), r.ArriveBy, 0)
	require.WithinDuration(t, at(t, "12:17"), r.Itinerary.Start, 0)
	require.Equal(t, "158", r.Itinerary.Legs[1].RouteShortName)
	require.True(t, r.HasFare)
	require.Equal(t, 110, r.Fare.Cents, "the chosen route's fare")

	h.tap("‹ Back")
	h.tap("2")
	r, ok = h.chosenRoute(msgID)
	require.True(t, ok)
	require.Equal(t, "146", r.Itinerary.Legs[1].RouteShortName, "the route now shown")
}

func TestMap_NoRouteOnceTheMessageMovesOn(t *testing.T) {
	h := newHarness(t)
	h.bot.MapURL = mapURL
	h.setHome()
	h.planTo("oasis lrt", "13", "00")
	id := h.sender.count()
	h.tap("1")

	_, ok := h.chosenRoute(id + 1)
	require.False(t, ok, "another message's ID")

	h.tap("‹ Back")
	_, ok = h.chosenRoute(id)
	require.False(t, ok, "back at the options")

	h.tap("1")
	h.command("home")
	_, ok = h.chosenRoute(id)
	require.False(t, ok, "another flow")

	h.command("cancel")
	_, ok = h.chosenRoute(id)
	require.False(t, ok, "no conversation")
}

func TestMap_NoButtonWithoutMapURL(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.planTo("oasis lrt", "13", "00")
	h.tap("1")
	require.Equal(t, []string{"🔔 Set alert", "‹ Back"}, h.labels())
}
