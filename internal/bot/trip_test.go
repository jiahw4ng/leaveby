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
	tr, ok, err := h.store.ScheduledTrip(context.Background(), userID)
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
	requireContains(t, h.last(), "🔔 Alert set.", "I'll message you at <b>12:02</b>.")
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

func TestAlert_AfterTheFallback(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.chooseRoute("13", "00")
	h.tap("What if I miss it?")
	h.tap("🔔 Set alert")
	requireContains(t, h.last(), "🕐 Leave by <b>12:17</b>")
	h.tap("Yes")
	_, ok := h.trip()
	require.True(t, ok)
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
	texts := h.sender.texts()
	requireContains(t, texts[len(texts)-2], "OK, replacing your trip.")
	requireContains(t, h.last(), "Set an alert for this trip?", "by 13:30 today")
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
