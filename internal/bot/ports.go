package bot

import (
	"context"
	"time"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// This file declares what the bot needs from the outside world. The
// telegram package implements Sender, onemap implements Places, fares
// implements Fares, and internal/store implements Store on Postgres
// (MemStore is the tests' Store).

// Update is one incoming Telegram update, reduced to what the bot reads.
// Exactly ONE of Command, Location, Button and Text is set; Text may be
// empty for messages the bot cannot read, such as stickers.
type Update struct {
	UserID int64 // Telegram user ID
	ChatID int64 // the private chat with that user

	// The following fields are mutually exclusive.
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

// Button is one inline button. It sends Data back to the bot, or, if WebApp
// is set, opens that Mini App instead.
type Button struct {
	Text   string
	Data   string // callback data, at most 64 bytes
	WebApp string // a Mini App's https URL
}

// Message is an outgoing message. Text is Telegram HTML: everything not
// written by the bot itself must be escaped.
type Message struct {
	Text string
	// []Button is a horizontal row of buttons
	// [][]Button is a vertical stack of rows
	// nil for no buttons
	Buttons [][]Button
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
	core.PlaceSearcher
	// Reverse names a point; ok is false when nothing is near.
	Reverse(ctx context.Context, p core.LatLng) (place core.Place, ok bool, err error)
}

// Fares computes fares. *fares.Calculator implements it.
type Fares interface {
	For(fareType string) core.FareFunc
}

// User is a LeaveBy user, as the users table holds them.
type User struct {
	TelegramID int64       `json:"telegram_id"`
	ChatID     int64       `json:"chat_id"`
	Home       *core.Place `json:"home,omitempty"` // nil until set (UC08)
	Prefs      core.Prefs  `json:"prefs"`
	// LeadMin is how many minutes before the latest departure the alert
	// goes (users.lead_minutes, 5 to 120). Set in /prefs (UC05).
	LeadMin int `json:"lead_min"`
}

// DefaultLeadMin is a new user's lead time, the users table's default.
const DefaultLeadMin = 15

// NewUser returns a new user with the default preferences and lead time.
func NewUser(telegramID, chatID int64) User {
	return User{TelegramID: telegramID, ChatID: chatID, Prefs: core.DefaultPrefs(), LeadMin: DefaultLeadMin}
}

// Lead returns LeadMin as a duration.
func (u User) Lead() time.Duration { return time.Duration(u.LeadMin) * time.Minute }

// Trip is a scheduled trip (UC02), as the trips table holds it. It keeps no
// itinerary: see core.TripPlan.
type Trip struct {
	ID       int64
	From, To core.Place
	ArriveBy time.Time
	Plan     core.TripPlan
	// AlertAt is the latest departure minus the user's lead time.
	AlertAt time.Time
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
	// DeleteIdleConversations deletes the conversations last saved before
	// cutoff, and returns how many there were.
	DeleteIdleConversations(ctx context.Context, cutoff time.Time) (int64, error)

	// CurrentTrip returns the user's scheduled trip, or if there is none the
	// last one to pass its latest departure, which they may be on; ok is
	// false if there is neither. Even its arrival time may have passed. A
	// trip cancelled, or ended by a fallback message, does not count.
	CurrentTrip(ctx context.Context, telegramID int64) (t Trip, ok bool, err error)
	// ScheduleTrip saves t as the user's scheduled trip and returns its ID.
	// Any trip already scheduled is closed in the same step (cancelled, or
	// expired if its latest departure has passed), so a failed save keeps it
	// (UC02 guarantees). The user must exist.
	ScheduleTrip(ctx context.Context, telegramID int64, t Trip) (id int64, err error)
	// CancelTrip cancels the user's trip tripID, which ends its alerts and
	// rechecks. ok is false, and nothing changes, if it is not scheduled or
	// not theirs.
	CancelTrip(ctx context.Context, telegramID, tripID int64) (ok bool, err error)
}
