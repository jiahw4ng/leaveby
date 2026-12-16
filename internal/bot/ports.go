package bot

import (
	"context"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// This file declares what the bot needs from the outside world. The
// telegram package implements Sender, onemap implements Places, fares
// implements Fares, and internal/store implements Store on Postgres
// (MemStore is the tests' Store).

// Update is one incoming Telegram update, reduced to what the bot reads.
// Exactly one of Command, Location, Button and Text is set; Text may be
// empty for messages the bot cannot read, such as stickers.
type Update struct {
	UserID int64 // Telegram user ID
	ChatID int64 // the private chat with that user

	Command  string       // "plan" for /plan, lower case, without arguments
	Location *core.LatLng // a shared Telegram location
	Button   *ButtonTap
	Text     string
}

// ButtonTap is a tap on an inline button.
type ButtonTap struct {
	Data      string // the button's callback data, at most 64 bytes
	MessageID int    // the message that carried the button
}

// Button is one inline button.
type Button struct {
	Text string
	Data string // callback data, at most 64 bytes
}

// Message is an outgoing message. Text is Telegram HTML: everything not
// written by the bot itself must be escaped.
type Message struct {
	Text    string
	Buttons [][]Button // rows of inline buttons; nil for none
}

// Sender sends and edits Telegram messages.
type Sender interface {
	Send(ctx context.Context, chatID int64, m Message) (messageID int, err error)
	// Edit replaces a message's text and buttons.
	Edit(ctx context.Context, chatID int64, messageID int, m Message) error
	// RemoveButtons drops a message's buttons and keeps its text.
	RemoveButtons(ctx context.Context, chatID int64, messageID int) error
}

// Places finds places (UC07). *onemap.Client implements it.
type Places interface {
	// Search returns the first page of raw matches and how many were found
	// in all.
	Search(ctx context.Context, query string) (places []core.Place, found int, err error)
	// Reverse names a point; ok is false when nothing is near.
	Reverse(ctx context.Context, p core.LatLng) (place core.Place, ok bool, err error)
}

// Fares computes fares. *fares.Calculator implements it.
type Fares interface {
	For(fareType string) core.FareFunc
}

// User is a LeaveBy user, as the users table will hold them.
type User struct {
	TelegramID int64       `json:"telegram_id"`
	ChatID     int64       `json:"chat_id"`
	Home       *core.Place `json:"home,omitempty"` // nil until set (UC08)
	Prefs      core.Prefs  `json:"prefs"`
}

// Store keeps users and their conversations, keyed by Telegram user ID.
type Store interface {
	// User returns the user; ok is false if there is none.
	User(ctx context.Context, telegramID int64) (u User, ok bool, err error)
	SaveUser(ctx context.Context, u User) error
	// Conversation returns the user's current flow; ok is false if they are
	// in none.
	Conversation(ctx context.Context, telegramID int64) (c Conversation, ok bool, err error)
	SaveConversation(ctx context.Context, telegramID int64, c Conversation) error
	DeleteConversation(ctx context.Context, telegramID int64) error
}
