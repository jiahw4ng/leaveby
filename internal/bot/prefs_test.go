package bot_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/fares"
)

func TestPrefs_ShowsTheCurrentSettings(t *testing.T) {
	h := newHarness(t)
	h.command("prefs")
	requireContains(t, h.last(),
		"⚙️ <b>Preferences</b>",
		"🚍 Modes: <b>bus, MRT and LRT</b>",
		"⏱ Buffer: <b>10 min</b> before your arrival time",
		"🔔 Alert: <b>15 min</b> before your latest departure",
		"🚶 Max walk: <b>1,000 m</b>",
		"🎫 Fare: <b>Adult</b>",
	)
	require.Equal(t, []string{
		"✅ Bus", "✅ MRT", "✅ LRT",
		"⏱ Buffer", "🔔 Alert time",
		"🚶 Max walk", "🎫 Fare",
		"💾 Save", "Cancel",
	}, h.labels())
}

func TestPrefs_ChangesAndSavesEverySetting(t *testing.T) {
	h := newHarness(t)
	h.command("prefs")
	menu := h.sender.count()

	h.tap("✅ Bus")
	requireContains(t, h.last(), "🚍 Modes: <b>MRT and LRT</b>")
	h.tap("⬜ Bus")
	h.tap("✅ LRT")

	h.tap("⏱ Buffer")
	requireContains(t, h.last(), "How early do you want to arrive?")
	require.Contains(t, h.labels(), "✓ 10 min", "the current value is ticked")
	h.tap("20 min")

	h.tap("🔔 Alert time")
	h.tap("30 min")

	h.tap("🚶 Max walk")
	h.tap("500 m")

	h.tap("🎫 Fare")
	h.tap("Student")

	requireContains(t, h.last(),
		"🚍 Modes: <b>bus and MRT</b>",
		"⏱ Buffer: <b>20 min</b>",
		"🔔 Alert: <b>30 min</b>",
		"🚶 Max walk: <b>500 m</b>",
		"🎫 Fare: <b>Student</b>",
	)
	require.Equal(t, menu, h.sender.count(), "the menu and pickers are one message, edited in place")
	require.Equal(t, core.DefaultPrefs(), h.user().Prefs, "nothing is saved before Save")

	h.tap("💾 Save")
	requireContains(t, h.last(), "✅ Preferences saved.", "🎫 Fare: <b>Student</b>")
	require.Empty(t, h.labels())
	require.False(t, h.inFlow())
	u := h.user()
	assert.Equal(t, core.Prefs{BusOn: true, MRTOn: true, LRTOn: false, MaxWalkM: 500, BufferMin: 20, FareType: "student"}, u.Prefs)
	assert.Equal(t, 30, u.LeadMin)
}

func TestPrefs_LastModeStaysOn(t *testing.T) {
	h := newHarness(t)
	h.command("prefs")
	h.tap("✅ Bus")
	h.tap("✅ MRT")
	h.tap("✅ LRT")
	require.Equal(t, "At least one mode must stay on.", h.notice)
	requireContains(t, h.last(), "🚍 Modes: <b>LRT</b>")
	require.Contains(t, h.labels(), "✅ LRT")
}

func TestPrefs_BackKeepsTheValue(t *testing.T) {
	h := newHarness(t)
	h.command("prefs")
	h.tap("🚶 Max walk")
	h.tap("‹ Back")
	requireContains(t, h.last(), "🚶 Max walk: <b>1,000 m</b>")
	require.Contains(t, h.labels(), "💾 Save")
}

func TestPrefs_CancelDiscardsChanges(t *testing.T) {
	h := newHarness(t)
	h.command("prefs")
	h.tap("✅ Bus")
	h.tap("Cancel")
	requireContains(t, h.last(), "unchanged")
	require.False(t, h.inFlow())
	require.True(t, h.user().Prefs.BusOn)
}

func TestPrefs_AnotherCommandDiscardsChanges(t *testing.T) {
	h := newHarness(t)
	h.command("prefs")
	h.tap("⏱ Buffer")
	h.tap("30 min")
	h.command("cancel")
	require.Equal(t, 10, h.user().Prefs.BufferMin)
}

func TestPrefs_SaveWithoutChanges(t *testing.T) {
	h := newHarness(t)
	h.command("prefs")
	h.tap("💾 Save")
	requireContains(t, h.last(), "unchanged")
	require.False(t, h.inFlow())
}

func TestPrefs_RefusesForgedValues(t *testing.T) {
	h := newHarness(t)
	h.command("prefs")
	menu := h.sender.count()
	h.tap("⏱ Buffer")
	for _, data := range []string{"pref:buffer:7", "pref:buffer:-5", "pref:buffer:999", "pref:lead:15", "pref:fare:vip"} {
		h.tapOn(menu, data)
		require.Equal(t, "This button has expired.", h.notice, data)
		h.command("prefs")
		menu = h.sender.count()
		h.tap("⏱ Buffer")
	}
	require.Equal(t, 10, h.user().Prefs.BufferMin)
}

func TestPrefs_SavedPrefsApplyToPlanning(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.command("prefs")
	h.tap("🔔 Alert time")
	h.tap("30 min")
	h.tap("💾 Save")
	h.chooseRoute("13", "00")
	h.tap("🔔 Set alert")
	requireContains(t, h.last(), "🔔 Alert at <b>11:47</b>, 30 min before")
}

func TestPrefs_OffersEveryFareType(t *testing.T) {
	h := newHarness(t)
	h.command("prefs")
	h.tap("🎫 Fare")
	require.Len(t, h.labels(), len(fares.FareTypes)+1, "a button for each fare type, and Back")
}

func TestCommands_IncludePrefs(t *testing.T) {
	names := make([]string, 0, len(bot.Menu()))
	for _, c := range bot.Menu() {
		names = append(names, c.Name)
	}
	require.Contains(t, names, "prefs")
	require.Contains(t, names, "places")
	require.NotContains(t, names, "home", "it still works, but /places replaces it")
}
