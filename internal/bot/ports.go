package bot

import (
	"context"
	"errors"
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
	Command  string       // "start" for /start, lower case, without arguments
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
	SeriesID int64 // the RecurringTrip it is a day of, or 0
	From, To core.Place
	ArriveBy time.Time
	Plan     core.TripPlan
	// AlertAt is the latest departure minus the user's lead time.
	AlertAt time.Time
}

// MaxScheduledTrips is the most trips a user may have scheduled at once.
const MaxScheduledTrips = 10

// ErrTooManyTrips is Store.ScheduleTrip refusing a trip because the user has
// MaxScheduledTrips already.
var ErrTooManyTrips = errors.New("too many scheduled trips")

// ErrSamePlace is Store.ScheduleTrip refusing a trip that starts and ends at
// the same place (core.SamePlace).
var ErrSamePlace = errors.New("the trip starts and ends at the same place")

// RecurringTrip is a trip that repeats every week (UC11). Its places are as
// they are now: it follows them when they move.
type RecurringTrip struct {
	ID       int64
	From, To core.Place
	Weekly   core.Weekly
	// Next is the arrival whose trip is to be planned next.
	Next time.Time
}

// MaxRecurringTrips is the most recurring trips a user may have.
const MaxRecurringTrips = 5

// ErrTooManyRecurring is Store.SaveRecurringTrip refusing a recurring trip
// because the user has MaxRecurringTrips already.
var ErrTooManyRecurring = errors.New("too many recurring trips")

// PlaceUse is what starts or ends at a place.
type PlaceUse struct {
	Trips  []Trip // scheduled or under way, the soonest first
	Series []RecurringTrip
}

// Any reports whether anything does.
func (u PlaceUse) Any() bool { return len(u.Trips)+len(u.Series) > 0 }

// MaxSavedPlaces is the most places a user may save, not counting home.
const MaxSavedPlaces = 10

// The refusals of Store.SavePlace and RenamePlace.
var (
	ErrTooManyPlaces = errors.New("too many saved places") // the user has MaxSavedPlaces
	ErrLabelTaken    = errors.New("label taken")           // by another saved place, ignoring case
)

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

	// UpcomingTrips returns the user's trips that are scheduled, or under way
	// at now: past their latest departure but not yet at their arrival time.
	// The soonest to leave comes first. A trip cancelled, or ended by a
	// fallback message, does not count.
	UpcomingTrips(ctx context.Context, telegramID int64, now time.Time) ([]Trip, error)
	// Trip returns the user's trip tripID; ok is false if it is not theirs, or
	// was cancelled or ended by a fallback message. Even its arrival time may
	// have passed.
	Trip(ctx context.Context, telegramID, tripID int64) (t Trip, ok bool, err error)
	// ScheduleTrip saves t as a scheduled trip and returns its ID. It returns
	// ErrTooManyTrips if the user has MaxScheduledTrips still to leave, and
	// ErrSamePlace if it goes nowhere. The user must exist.
	ScheduleTrip(ctx context.Context, telegramID int64, t Trip) (id int64, err error)
	// CancelTrip cancels the user's trip tripID, which ends its alerts and
	// rechecks. ok is false, and nothing changes, if it is not scheduled or
	// not theirs.
	CancelTrip(ctx context.Context, telegramID, tripID int64) (ok bool, err error)

	// SavedPlaces returns the places the user saved, oldest first (UC10).
	SavedPlaces(ctx context.Context, telegramID int64) ([]core.SavedPlace, error)
	// SavePlace saves p under label and returns its ID, or ErrLabelTaken or
	// ErrTooManyPlaces. The user must exist.
	SavePlace(ctx context.Context, telegramID int64, label string, p core.Place) (id int64, err error)
	// RenamePlace changes the label of the user's saved place placeID, or
	// returns ErrLabelTaken. ok is false if the place is gone.
	RenamePlace(ctx context.Context, telegramID, placeID int64, label string) (ok bool, err error)
	// PlaceUse returns the user's trips that are scheduled or under way at now,
	// and recurring trips, that start or end at the saved place placeID, or at
	// home if it is 0.
	PlaceUse(ctx context.Context, telegramID, placeID int64, now time.Time) (PlaceUse, error)
	// MovePlace makes the user's saved place placeID, or home if it is 0, the
	// place p, keeping its ID and label. replanned are the trips that follow
	// it, with their new plans: their alerts are due again. Any other trip
	// from or to the place, such as one under way, keeps it as it was, but
	// recurring trips always follow. ok is
	// false, and nothing changes, if the place is gone.
	MovePlace(ctx context.Context, telegramID, placeID int64, p core.Place, replanned []Trip) (ok bool, err error)
	// DeletePlace deletes the user's saved place placeID, unless
	// something uses it (PlaceUse): it returns that, and keeps the place. A place already gone, or not
	// theirs, is left as it is.
	DeletePlace(ctx context.Context, telegramID, placeID int64, now time.Time) (inUse PlaceUse, err error)

	// RecurringTrips returns the user's recurring trips, oldest first (UC11).
	RecurringTrips(ctx context.Context, telegramID int64) ([]RecurringTrip, error)
	// SaveRecurringTrip saves r, whose first trip is planned for r.Next, and
	// returns its ID. It returns ErrTooManyRecurring if the user has
	// MaxRecurringTrips, and ErrSamePlace if it goes nowhere.
	SaveRecurringTrip(ctx context.Context, telegramID int64, r RecurringTrip) (id int64, err error)
	// DeleteRecurringTrip deletes the user's recurring trip id and cancels its
	// trip still to leave, if one is planned. ok is false if it is gone.
	DeleteRecurringTrip(ctx context.Context, telegramID, id int64) (ok bool, err error)
}
