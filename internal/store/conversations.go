package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/store/storedb"
)

// Conversation returns the user's current flow; ok is false if they are in
// none. The whole conversation is kept as JSON in conversations.data; the
// flow and step columns copy it, for reading the table by hand.
func (s *Store) Conversation(ctx context.Context, telegramID int64) (bot.Conversation, bool, error) {
	raw, err := s.q.GetConversation(ctx, telegramID)
	if isNoRows(err) {
		return bot.Conversation{}, false, nil
	}
	if err != nil {
		return bot.Conversation{}, false, fmt.Errorf("store: load conversation: %w", err)
	}
	var c bot.Conversation
	if err := json.Unmarshal(raw, &c); err != nil {
		return bot.Conversation{}, false, fmt.Errorf("store: load conversation: %w", err)
	}
	return c, true, nil
}

// SaveConversation replaces the user's conversation. The user must exist.
func (s *Store) SaveConversation(ctx context.Context, telegramID int64, c bot.Conversation) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return fmt.Errorf("store: save conversation: %w", err)
	}
	n, err := s.q.UpsertConversation(ctx, storedb.UpsertConversationParams{
		TelegramUserID: telegramID, Flow: c.Flow, Step: c.Step, Data: raw,
	})
	if err != nil {
		return fmt.Errorf("store: save conversation: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("store: save conversation: no user with Telegram ID %d", telegramID)
	}
	return nil
}

// DeleteConversation ends the user's flow, if any.
func (s *Store) DeleteConversation(ctx context.Context, telegramID int64) error {
	if err := s.q.DeleteConversation(ctx, telegramID); err != nil {
		return fmt.Errorf("store: delete conversation: %w", err)
	}
	return nil
}

// DeleteIdleConversations deletes the conversations last saved before
// cutoff, and returns how many there were.
func (s *Store) DeleteIdleConversations(ctx context.Context, cutoff time.Time) (int64, error) {
	n, err := s.q.DeleteIdleConversations(ctx, cutoff)
	if err != nil {
		return 0, fmt.Errorf("store: delete idle conversations: %w", err)
	}
	return n, nil
}
