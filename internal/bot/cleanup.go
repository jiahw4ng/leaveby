package bot

import (
	"context"
	"time"
)

// A conversation untouched for ConversationIdle is abandoned: the cleanup
// deletes it, every cleanupEvery. Its Google results go with it, since they
// are held only while the user chooses (design: Conversation state). Its
// buttons then answer "This button has expired".
const (
	ConversationIdle = time.Hour
	cleanupEvery     = 10 * time.Minute
)

// RunCleanup deletes abandoned conversations at start-up and then every
// cleanupEvery, until ctx is done.
func (b *TelegramBot) RunCleanup(ctx context.Context) {
	t := time.NewTicker(cleanupEvery)
	defer t.Stop()

	// an infinite loop
	for {
		// run CleanUp
		b.CleanUp(ctx)

		select {
		// if ctx is done, return
		case <-ctx.Done():
			return
		// otherwise wait for the next tick
		case <-t.C:
		}
	}
}

// CleanUp deletes the conversations untouched for ConversationIdle. A
// failure is logged, and the next run tries again.
func (b *TelegramBot) CleanUp(ctx context.Context) {
	n, err := b.Store.DeleteIdleConversations(ctx, b.Planner.Clock.Now().Add(-ConversationIdle))
	switch {
	case ctx.Err() != nil:
	case err != nil:
		b.log().WarnContext(ctx, "clean up conversations", "err", err)
	case n > 0:
		b.log().InfoContext(ctx, "abandoned conversations deleted", "count", n)
	}
}
