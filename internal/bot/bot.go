// Package bot is LeaveBy's Telegram conversation logic: commands, buttons
// and the multi-step flows of the use cases. It knows nothing of the
// Telegram library: updates come in as Update and messages go out through
// Sender, so tests drive it with fakes (design: Testing strategy, bot).
//
// The files: bot.go dispatches updates, place.go resolves places (UC07,
// UC08), plan.go runs /plan (UC01, UC04), timepicker.go builds the arrival
// time picker, and format.go writes the messages.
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

// Commands lists the commands for Telegram's command menu, in order.
var Commands = []struct{ Name, Description string }{
	{"plan", "Find the latest time to leave"},
	{"home", "Change your home"},
	{"prefs", "Change your route and alert settings"},
	{"cancel", "Stop what you are doing"},
}

// Bot handles updates. Its fields are set once at start-up; it is safe for
// concurrent use, and serialises the updates of each user.
type Bot struct {
	Store   Store
	Sender  Sender
	Places  Places
	Planner core.Planner // its Clock is the bot's clock too
	Fares   Fares
	Log     *slog.Logger // nil means slog.Default()

	locks sync.Map // Telegram user ID -> *sync.Mutex
}

// Handle handles one update. For a button tap it returns the short notice
// to show on the tap, usually none.
//
// Errors are logged, and the user is told something went wrong and that
// their flow has been reset, so a broken step cannot trap them.
func (b *Bot) Handle(ctx context.Context, u Update) (notice string) {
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
func (b *Bot) handle(ctx context.Context, u Update, notice *string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v\n%s", r, debug.Stack())
		}
	}()
	s, err := b.load(ctx, u)
	if err != nil {
		return err
	}
	if *notice, err = s.dispatch(ctx, u); err != nil {
		return err
	}
	return s.saveConversation(ctx)
}

func (b *Bot) lockFor(userID int64) *sync.Mutex {
	mu, _ := b.locks.LoadOrStore(userID, &sync.Mutex{})
	return mu.(*sync.Mutex)
}

func (b *Bot) log() *slog.Logger {
	if b.Log != nil {
		return b.Log
	}
	return slog.Default()
}

// session is one update being handled: the user, their conversation, and
// the chat to answer in.
type session struct {
	b    *Bot
	chat int64
	user User
	conv Conversation
}

// load reads the user and their conversation. Anyone who writes to the bot
// becomes a user, with the default preferences.
func (b *Bot) load(ctx context.Context, u Update) (*session, error) {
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

func (s *session) dispatch(ctx context.Context, u Update) (string, error) {
	switch {
	case u.Command != "":
		return "", s.command(ctx, u.Command)
	case u.Button != nil:
		return s.button(ctx, *u.Button)
	default:
		return "", s.input(ctx, u.Text, u.Location)
	}
}

// command starts a flow, replacing the current one.
func (s *session) command(ctx context.Context, name string) error {
	inFlow := s.conv.Flow != ""
	s.dropPrompt(ctx)
	s.conv = Conversation{}
	switch name {
	case "start":
		return s.start(ctx)
	case "plan":
		return s.startPlan(ctx)
	case "home":
		return s.startHome(ctx)
	case "prefs":
		return s.startPrefs(ctx)
	case "cancel":
		return s.send(ctx, Message{Text: lo.Ternary(inFlow, textCancelled, textNothingToCancel)})
	default:
		return s.send(ctx, Message{Text: textHelp})
	}
}

// start is /start: a welcome, then the home to set if there is none.
func (s *session) start(ctx context.Context) error {
	if s.user.Home != nil {
		return s.send(ctx, Message{Text: welcomeBackText(*s.user.Home)})
	}
	if err := s.send(ctx, Message{Text: textWelcome}); err != nil {
		return err
	}
	return s.startHome(ctx)
}

// button handles a tap. Taps on anything but the current prompt are stale:
// their buttons are removed and the user is told.
func (s *session) button(ctx context.Context, tap ButtonTap) (string, error) {
	if s.conv.Flow == "" || tap.MessageID != s.conv.PromptID {
		s.removeButtons(ctx, tap.MessageID)
		return textExpired, nil
	}
	key, value, _ := strings.Cut(tap.Data, ":")
	var notice string
	var handled bool
	var err error
	switch s.conv.Step {
	case stepPlace:
		handled, err = s.placeButton(ctx, key)
	case stepPlacePick:
		handled, err = s.pickButton(ctx, key, value)
	case stepPlaceConfirm:
		handled, err = s.confirmButton(ctx, key)
	case stepDay, stepHour, stepMinute:
		handled, err = s.timeButton(ctx, key, value)
	case stepRelax:
		handled, err = s.relaxButton(ctx, key)
	case stepOptions:
		handled, err = s.optionsButton(ctx, key, value)
	case stepRoute:
		handled, err = s.routeButton(ctx, key)
	case stepReplaceTrip:
		handled, err = s.replaceTripButton(ctx, key)
	case stepAlertConfirm:
		handled, err = s.alertConfirmButton(ctx, key)
	case stepPrefs, stepPrefsPick:
		notice, handled, err = s.prefsButton(ctx, key, value)
	}
	if !handled && err == nil {
		s.removeButtons(ctx, tap.MessageID)
		return textExpired, nil
	}
	return notice, err
}

// input handles text or a shared location.
func (s *session) input(ctx context.Context, text string, loc *core.LatLng) error {
	switch s.conv.Step {
	case stepPlace, stepPlacePick, stepPlaceConfirm:
		// A new place replaces any candidates or confirmation on show.
		s.dropPrompt(ctx)
		return s.placeInput(ctx, text, loc)
	case "":
		return s.send(ctx, Message{Text: textHelp})
	default:
		return s.send(ctx, Message{Text: textUseButtons})
	}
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

// send sends a message without buttons.
func (s *session) send(ctx context.Context, m Message) error {
	_, err := s.b.Sender.Send(ctx, s.chat, m)
	return err
}

// prompt sends a message whose buttons answer the current step.
func (s *session) prompt(ctx context.Context, m Message) error {
	id, err := s.b.Sender.Send(ctx, s.chat, m)
	if err != nil {
		return err
	}
	s.conv.PromptID = id
	return nil
}

// replace edits message id into m, making it the current prompt if m has
// buttons. If the edit fails, m is sent as a new message instead, so the
// user is never left without an answer.
func (s *session) replace(ctx context.Context, id int, m Message) error {
	if err := s.b.Sender.Edit(ctx, s.chat, id, m); err != nil {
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
	if err := s.b.Sender.RemoveButtons(ctx, s.chat, id); err != nil {
		s.b.log().DebugContext(ctx, "remove buttons", "user", s.user.TelegramID, "err", err)
	}
}
