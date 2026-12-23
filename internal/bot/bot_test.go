package bot_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/bot"
)

func TestCommand_UnknownShowsHelp(t *testing.T) {
	h := newHarness(t)
	h.command("frobnicate")
	for _, c := range bot.Menu() {
		requireContains(t, h.last(), "\n/"+c.Name+" – "+c.Description)
	}
}

// Planning starts from the menu, which asks which kind of trip and
// also lists the trips there are. Home is changed from /places.
func TestCommand_RemovedShowsHelp(t *testing.T) {
	for _, name := range []string{"plan", "trips", "recurring", "home"} {
		h := newHarness(t)
		h.setHome()
		h.command(name)
		requireContains(t, h.last(), "/start – Plan a trip")
		require.NotContains(t, h.last(), "/"+name)
		require.False(t, h.inFlow())
	}
}

func TestText_OutsideAFlowShowsHelp(t *testing.T) {
	h := newHarness(t)
	h.text("hello")
	requireContains(t, h.last(), "/start")
	require.Equal(t, int64(chatID), h.user().ChatID, "anyone who writes becomes a user")
}

func TestText_DuringPickerAsksForButtons(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.planDest("oasis lrt")
	h.text("1pm")
	requireContains(t, h.last(), "Please use the buttons above")
	require.Equal(t, []string{"Today", "Tomorrow"}, h.labels(), "the picker still works")
}

func TestCancel(t *testing.T) {
	h := newHarness(t)
	h.changeHome()
	h.text("bartley mrt")
	confirm := h.sender.count()
	h.command("cancel")
	requireContains(t, h.last(), "Cancelled.")
	require.False(t, h.inFlow())
	require.Empty(t, h.sender.get(confirm).buttons, "the cancelled prompt loses its buttons")

	h.command("cancel")
	requireContains(t, h.last(), "Nothing to cancel.")
}

func TestButton_StaleTapIsRefused(t *testing.T) {
	h := newHarness(t)
	h.changeHome()
	h.text("bartley mrt")
	confirm := h.sender.count()
	yes, _ := h.sender.button(confirm, "Yes")

	h.command("places") // a new command replaces the flow
	h.tapOn(confirm, yes.Data)
	require.Equal(t, "This button has expired.", h.notice)
	require.Nil(t, h.user().Home)
}

func TestButton_WrongButtonForStepIsRefused(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.startPlan()
	h.tap("🏠 Home")
	h.text("oasis lrt")
	confirm := h.sender.count()
	h.tapOn(confirm, "hr:13") // forged: an hour on a Yes/No prompt
	require.Equal(t, "This button has expired.", h.notice)
}

func TestConversationSurvivesTheStore(t *testing.T) {
	// MemStore keeps conversations as JSON, as Postgres will: the whole
	// ad-hoc trip flow, with Google results held mid-flow, must round-trip.
	h := newHarness(t)
	h.setHome()
	h.planTo("oasis lrt", "13", "00")
	c, ok, err := h.store.Conversation(context.Background(), userID)
	require.NoError(t, err)
	require.True(t, ok)
	require.Len(t, c.Plan.Options, 2)
	require.True(t, c.Plan.ArriveBy.Equal(at(t, "13:00")))
}

func TestHandle_FailureResetsTheFlow(t *testing.T) {
	h := newHarness(t)
	h.changeHome()
	h.places.panics = true
	h.text("bartley mrt")
	requireContains(t, h.last(), "Sorry, something went wrong")
	require.False(t, h.inFlow(), "a broken step cannot trap the user")

	h.places.panics = false
	h.setHome()
	require.Equal(t, bartley, *h.user().Home)
}

func TestTaps_EditInsteadOfSending(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.startPlan()
	h.tap("🏠 Home")
	h.text("oasis lrt")
	sent := h.sender.count()

	for _, label := range []string{"Yes", "No", "Today", "13", "13:00", "1", "‹ Back", "1", "🔔 Set alert", "Yes"} {
		h.tap(label)
		require.Equal(t, sent, h.sender.count(), "tapping %q sent a message", label)
	}
	requireContains(t, h.last(), "🔔 Alert set.")
	require.Empty(t, h.labels())
}

func TestTaps_PlaceCandidatesEditInPlace(t *testing.T) {
	h := newHarness(t)
	h.changeHome()
	h.text("tampines")
	sent := h.sender.count()
	h.tap("None of these")
	require.Equal(t, sent, h.sender.count())
	requireContains(t, h.last(), "None of these.", "Send another place name")

	h.text("tampines") // typing sends
	require.Equal(t, sent+1, h.sender.count())
	h.tap("1")
	require.Equal(t, sent+1, h.sender.count())
	requireContains(t, h.last(), "TAMPINES MALL", "Home set to")
	require.Equal(t, "TAMPINES MALL", h.user().Home.Name)
}

func TestTaps_FailedEditSendsInstead(t *testing.T) {
	h := newHarness(t)
	h.command("prefs")
	sent := h.sender.count()
	h.sender.failEdits = true
	h.tap("⏱ Buffer")
	require.Equal(t, sent+1, h.sender.count(), "the picker is sent when the menu cannot be edited")
	requireContains(t, h.last(), "How early do you want to arrive?")

	h.sender.failEdits = false
	h.tap("20 min") // on the new message: it is the prompt now
	requireContains(t, h.last(), "⏱ Buffer: <b>20 min</b>")
}
