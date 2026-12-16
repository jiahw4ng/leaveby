package bot_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/bot"
)

func TestCleanUp_DeletesAbandonedConversations(t *testing.T) {
	h := newHarness(t)
	h.setHome()
	h.planTo("oasis lrt", "13", "00")
	opts := h.sender.count()

	h.clock.Advance(bot.ConversationIdle - time.Minute)
	h.bot.CleanUp(t.Context())
	require.True(t, h.inFlow(), "idle for less than an hour")

	h.tap("1") // a step saves the conversation again
	h.tap("‹ Back")
	h.clock.Advance(bot.ConversationIdle - time.Minute)
	h.bot.CleanUp(t.Context())
	require.True(t, h.inFlow(), "idle for less than an hour since the last step")

	h.clock.Advance(2 * time.Minute)
	h.bot.CleanUp(t.Context())
	require.False(t, h.inFlow(), "idle for over an hour")

	h.tapOn(opts, "opt:0")
	require.Equal(t, "This button has expired.", h.notice)
	require.Empty(t, h.sender.get(opts).buttons, "the expired buttons are removed")
}
