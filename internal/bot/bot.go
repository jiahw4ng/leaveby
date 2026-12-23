// Package bot is LeaveBy's Telegram conversation logic: commands, buttons
// and the multi-step flows of the use cases. It knows nothing of the
// Telegram library: updates come in as Update and messages go out through
// Sender, so tests drive it with fakes (design: Testing strategy, bot).
//
// The files: bot.go dispatches updates, stepbehaviour.go looks up what each
// step of a flow shows and does, menu.go shows the menu (UC12), place.go
// resolves places (UC07, UC08), chooser.go asks for a trip's start and
// destination, savedplaces.go runs /places (UC10), plan.go runs /plan (UC01,
// UC04), timepicker.go builds the arrival time picker, recurring.go runs
// /recurring (UC11) and recurringtext.go writes its messages, trip.go sets a
// trip's alert (UC02) and lists, shows or cancels trips (UC09), prefs.go runs
// /prefs (UC05), alerts.go writes the scheduled trip's messages (UC03),
// mapview.go gives the route map its route, and format.go writes the rest.
package bot

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// command is a slash command: its name, its line in Telegram's menu and what it does. Each run
// replaces the current flow.
type command struct {
	name        string
	description string // empty keeps the command out of the menu
	run         func(*session, context.Context) error
}

var commands = []command{
	{"start", "Open the menu", (*session).start},
	{"plan", "Find the latest time to leave", (*session).startPlan},
	{"trips", "See or cancel your scheduled trips", (*session).showTrips},
	{"recurring", "Trips that repeat every week", (*session).startRecurring},
	{"places", "Your home and saved places", (*session).startPlaces},
	{"home", "", (*session).startPlaces}, // the older name of /places
	{"prefs", "Change your route and alert settings", (*session).startPrefs},
	{"cancel", "Stop what you are doing", (*session).cancel},
}

// MenuItem is one line of Telegram's command menu.
type MenuItem struct{ Name, Description string }

// Menu lists the commands for Telegram's menu, in order.
func Menu() []MenuItem {
	return lo.FilterMap(commands, func(c command, _ int) (MenuItem, bool) {
		return MenuItem{c.name, c.description}, c.description != ""
	})
}

// TelegramBot handles updates. Its fields are set once at start-up; it is safe for
// concurrent use, and serialises the updates of each user.
type TelegramBot struct {
	Store  Store
	Sender Sender
	Places Places
	// Stations knows the stations a place search can name; nil for none.
	Stations core.StationLookup
	Planner  core.Planner // its Clock is the bot's clock too
	Fares    Fares
	Log      *slog.Logger // nil means slog.Default()
	// MapURL is the route map Mini App's https address (internal/web); a
	// chosen route gets a Map button opening it. Empty for no button.
	MapURL string

	locks sync.Map // Telegram user ID -> *sync.Mutex
}

// Handle handles one update. For a button tap it returns the short notice
// to show on the tap, usually none.
//
// Errors are logged, and the user is told something went wrong and that
// their flow has been reset, so a broken step cannot trap them.
func (b *TelegramBot) Handle(ctx context.Context, u Update) (notice string) {
	mu := b.lockFor(u.UserID)
	mu.Lock()
	defer mu.Unlock()

	if err := b.handle(ctx, u, &notice); err != nil {
		b.log().ErrorContext(ctx, "handle update", "user", u.UserID, "err", err)
		_ = b.Store.DeleteConversation(ctx, u.UserID)
		_, _ = b.Sender.Send(ctx, u.ChatID, Message{Text: textSomethingWrong})
	}
	return notice
}

// handle runs one update. A panic is turned into an error, so one bad
// update cannot stop the bot.
func (b *TelegramBot) handle(ctx context.Context, u Update, notice *string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v\n%s", r, debug.Stack())
		}
	}()

	// fetch user from store, create with default prefs on first contact
	// get their conversation too
	userSession, err := b.loadUserSession(ctx, u)
	if err != nil {
		return err
	}

	// run update
	if *notice, err = userSession.dispatch(ctx, u); err != nil {
		return err
	}

	// write a pending edit to a tapped message
	if err := userSession.flush(ctx); err != nil {
		return err
	}

	// store the convo in postgres, or delete if flow ended
	return userSession.saveConversation(ctx)
}

func (b *TelegramBot) lockFor(userID int64) *sync.Mutex {
	mu, _ := b.locks.LoadOrStore(userID, &sync.Mutex{})
	return mu.(*sync.Mutex)
}

func (b *TelegramBot) log() *slog.Logger {
	if b.Log != nil {
		return b.Log
	}
	return slog.Default()
}

// session is one update being handled: the user, their conversation, and
// the chat to answer in.
type session struct {
	b    *TelegramBot
	chat int64
	user User
	conv Conversation
	tap  tapped
	// places is what stepPlaces, stepSavedPlace and stepPlaceChoose show, set
	// just before they are shown.
	places placesPage
	// recurring is the same for the steps that show recurring trips.
	recurring recurringPage
	// glance is the same for stepMenu.
	glance menuGlance
}

// tapped is the message whose button was tapped. A tap only edits: what the
// bot says in answer goes into that message, not a new one, so only typed
// input makes the chat longer. What is said is collected and written once,
// by flush, at the end of the update or before a slow step.
type tapped struct {
	id    int      // 0 outside a tap
	msg   *Message // what the message is to show; nil leaves it as it was
	dirty bool     // msg is not written yet
	strip bool     // msg is nil and the message's buttons are to go
	// notice is the short notice to show on the tap, usually none.
	notice string
}

// loadUserSession reads the user and their conversation. Anyone who writes to the bot
// becomes a user, with the default preferences.
func (b *TelegramBot) loadUserSession(ctx context.Context, u Update) (*session, error) {
	user, ok, err := b.Store.User(ctx, u.UserID)
	if err != nil {
		return nil, err
	}
	if !ok || user.ChatID != u.ChatID {
		if !ok {
			user = NewUser(u.UserID, u.ChatID)
		}
		user.ChatID = u.ChatID
		if err := b.Store.SaveUser(ctx, user); err != nil {
			return nil, err
		}
	}
	conv, _, err := b.Store.Conversation(ctx, u.UserID)
	if err != nil {
		return nil, err
	}
	return &session{b: b, chat: u.ChatID, user: user, conv: conv}, nil
}

// dispatch sends each kind of update to its handler
func (s *session) dispatch(ctx context.Context, u Update) (string, error) {
	switch {
	case u.Command != "":
		// clear the current conversation, start a new flow
		return "", s.command(ctx, u.Command)
	case u.Button != nil:
		// check that the tap is on the current prompt, then handle it
		// a tap on an old msg gets its buttons removed with an "expired" notice
		return s.button(ctx, *u.Button)
	default:
		// text or a shared location is only handled if the user is in a flow
		// otherwise they are told to use the buttons
		return "", s.input(ctx, u.Text, u.Location)
	}
}

// command runs a slash command. Unknown ones get the help text.
func (s *session) command(ctx context.Context, name string) error {
	s.dropPrompt(ctx)
	s.conv.Menu = ""
	cmd, ok := lo.Find(commands, func(c command) bool { return c.name == name })
	if !ok {
		s.end()
		return s.sayWithoutButtons(ctx, Message{Text: textHelp})
	}
	return cmd.run(s, ctx)
}

// start is /start: the menu (UC12), after a welcome and the home to set if
// there is none.
func (s *session) start(ctx context.Context) error {
	if s.user.Home != nil {
		return s.showMenu(ctx, stepMenu)
	}
	if err := s.sayWithoutButtons(ctx, Message{Text: textWelcome}); err != nil {
		return err
	}
	return s.startHome(ctx)
}

// button handles a tap. A trip's buttons work while the trip is scheduled.
// Otherwise, taps on anything but the current prompt are stale: their
// buttons are removed and the user is told.
func (s *session) button(ctx context.Context, tap ButtonTap) (string, error) {
	if value, ok := strings.CutPrefix(tap.Data, cbTrip+":"); ok {
		s.tap.id = tap.MessageID
		return s.tripButton(ctx, value)
	}
	if s.conv.Flow == "" || tap.MessageID != s.conv.PromptID {
		s.removeButtons(ctx, tap.MessageID)
		return textExpired, nil
	}
	s.tap.id = tap.MessageID
	key, value, _ := strings.Cut(tap.Data, ":")
	onButton := behaviourOf(s.conv.Step).onButton
	var handled bool
	var err error
	if onButton != nil {
		handled, err = onButton(s, ctx, key, value)
	}
	if !handled && err == nil {
		s.removeButtons(ctx, tap.MessageID)
		return textExpired, nil
	}
	return s.tap.notice, err
}

// input handles text or a shared location.
func (s *session) input(ctx context.Context, text string, loc *core.LatLng) error {
	if s.conv.Step == "" {
		return s.sayWithoutButtons(ctx, Message{Text: textHelp})
	}
	onInput := behaviourOf(s.conv.Step).onInput
	if onInput == nil {
		return s.sayWithoutButtons(ctx, Message{Text: textUseButtons})
	}
	return onInput(s, ctx, text, loc)
}

// end finishes the flow; the conversation is deleted on save.
func (s *session) end() { s.conv = Conversation{} }

func (s *session) saveConversation(ctx context.Context) error {
	if s.conv.Flow == "" {
		return s.b.Store.DeleteConversation(ctx, s.user.TelegramID)
	}
	return s.b.Store.SaveConversation(ctx, s.user.TelegramID, s.conv)
}

func (s *session) saveUser(ctx context.Context) error { return s.b.Store.SaveUser(ctx, s.user) }

func (s *session) now() time.Time { return s.b.Planner.Clock.Now() }

// sayWithoutButtons says m, which has no buttons: in a new message, or in the tapped
// message during a tap.
func (s *session) sayWithoutButtons(ctx context.Context, m Message) error {
	_, err := s.say(ctx, m) // ignore message id
	return err
}

// prompt says m, whose buttons answer the current step.
func (s *session) prompt(ctx context.Context, m Message) error {
	id, err := s.say(ctx, m)
	if err != nil {
		return err
	}
	s.conv.PromptID = id // save id as PromptID
	return nil
}

// say sends m, or during a tap puts it in the tapped message and returns
// that message's ID. Text already said in this tap (an answer, or a notice
// such as "Home set") stays above m, unless it carried buttons.
func (s *session) say(ctx context.Context, m Message) (int, error) {
	t := &s.tap
	if t.id == 0 {
		return s.b.Sender.Send(ctx, s.chat, m)
	}
	if t.msg != nil && t.msg.Buttons == nil && t.msg.Text != "" {
		m.Text = t.msg.Text + "\n\n" + m.Text
	}
	t.msg, t.dirty, t.strip = &m, true, false
	if m.Buttons == nil && s.conv.PromptID == t.id {
		s.conv.PromptID = 0
	}
	return t.id, nil
}

// replace edits message id into m, making it the current prompt if m has
// buttons. If the edit fails, m is sent as a new message instead, so the
// user is never left without an answer. The tapped message is written by
// flush.
func (s *session) replace(ctx context.Context, id int, m Message) error {
	if t := &s.tap; t.id != 0 && id == t.id {
		t.msg, t.dirty, t.strip = &m, true, false
	} else if err := s.b.Sender.Edit(ctx, s.chat, id, m); err != nil {
		s.b.log().WarnContext(ctx, "edit message", "user", s.user.TelegramID, "err", err)
		if id, err = s.b.Sender.Send(ctx, s.chat, m); err != nil {
			return err
		}
	}
	s.conv.PromptID = 0
	if m.Buttons != nil {
		s.conv.PromptID = id
	}
	return nil
}

// flush writes the tapped message, if anything changed it. Edits that fail
// send it as a new message instead, as replace does.
func (s *session) flush(ctx context.Context) error {
	t := &s.tap
	switch {
	case t.dirty:
		// new content
		// edit the tapped message
		t.dirty = false
		if err := s.b.Sender.Edit(ctx, s.chat, t.id, *t.msg); err != nil {
			s.b.log().WarnContext(ctx, "edit message", "user", s.user.TelegramID, "err", err)

			// if edit failed, send as a new message
			id, err := s.b.Sender.Send(ctx, s.chat, *t.msg)
			if err != nil {
				return err
			}

			// live buttons move to new message
			if s.conv.PromptID == t.id {
				s.conv.PromptID = id
			}
			t.id = id
		}
	case t.strip:
		// nothing new to say
		// just remove its buttons
		t.strip = false
		if err := s.b.Sender.RemoveButtons(ctx, s.chat, t.id); err != nil {
			s.b.log().DebugContext(ctx, "remove buttons", "user", s.user.TelegramID, "err", err)
		}
	}
	return nil
}

// answer turns the current prompt into a record of the user's answer, with
// no buttons left to tap.
func (s *session) answer(ctx context.Context, text string) error {
	if s.conv.PromptID == 0 {
		return nil
	}
	return s.replace(ctx, s.conv.PromptID, Message{Text: text})
}

// dropPrompt removes the current prompt's buttons, if any.
func (s *session) dropPrompt(ctx context.Context) {
	s.removeButtons(ctx, s.conv.PromptID)
	s.conv.PromptID = 0
}

// removeButtons removes a message's buttons. Failures only leave stale
// buttons behind, which are refused when tapped, so they are logged and
// otherwise ignored.
func (s *session) removeButtons(ctx context.Context, id int) {
	if id == 0 {
		return
	}
	if t := &s.tap; id == t.id {
		if t.msg != nil {
			t.msg.Buttons = nil
			t.dirty = true
		} else {
			t.strip = true
		}
		return
	}
	if err := s.b.Sender.RemoveButtons(ctx, s.chat, id); err != nil {
		s.b.log().DebugContext(ctx, "remove buttons", "user", s.user.TelegramID, "err", err)
	}
}

// cancel is /cancel: it leaves the current flow, if any.
func (s *session) cancel(ctx context.Context) error {
	text := lo.Ternary(s.conv.Flow != "", textCancelled, textNothingToCancel)
	s.end()
	return s.sayWithoutButtons(ctx, Message{Text: text})
}
