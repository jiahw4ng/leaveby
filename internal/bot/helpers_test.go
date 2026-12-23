package bot_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/core/coretest"
)

const (
	userID = 42
	chatID = 4242
)

var (
	bartley = core.Place{Name: "BARTLEY MRT STATION (CC12)", Address: "BARTLEY MRT STATION", LatLng: core.LatLng{Lat: 1.342781, Lng: 103.879746}}
	oasis   = core.Place{Name: "OASIS LRT STATION (PE6)", Address: "OASIS LRT STATION", LatLng: core.LatLng{Lat: 1.402442, Lng: 103.912596}}
	// Three places far enough apart not to merge.
	tampines = []core.Place{
		{Name: "TAMPINES MALL", Address: "4 TAMPINES CENTRAL 5 SINGAPORE 529510", LatLng: core.LatLng{Lat: 1.3525, Lng: 103.9447}},
		{Name: "TAMPINES HUB", Address: "1 TAMPINES WALK SINGAPORE 528523", LatLng: core.LatLng{Lat: 1.3532, Lng: 103.9405}},
		{Name: "TAMPINES WEST CC", Address: "5 TAMPINES AVENUE 3 SINGAPORE 529705", LatLng: core.LatLng{Lat: 1.3456, Lng: 103.9381}},
	}
)

// at returns hh:mm on 16 Dec 2026 in SGT.
func at(t *testing.T, hhmm string) time.Time {
	t.Helper()
	hm, err := time.ParseInLocation("15:04", hhmm, clock.SGT)
	if err != nil {
		t.Fatal(err)
	}
	return time.Date(2026, 12, 16, hm.Hour(), hm.Minute(), 0, 0, clock.SGT)
}

// routes are two routes from Bartley to Oasis. Bus 158 then the NE line
// takes 38 min door to door, boarding every 10 min from 06:00; bus 146 takes
// 45 min with no transfer and less walking, boarding every 15 min.
func routes(t *testing.T) []coretest.Route {
	return []coretest.Route{
		{
			Legs: []coretest.Leg{
				{Mode: core.LegBus, Service: "158", From: "62071", To: "62139", Ride: 10 * time.Minute, Dist: 3200},
				{Mode: core.LegMRT, Service: "NE", From: "NE12", To: "NE17", Via: []string{"NE13", "NE14", "NE15", "NE16"}, Ride: 20 * time.Minute, Dist: 5300},
			},
			First: at(t, "06:00"), Every: 10 * time.Minute,
			WalkTo: 3 * time.Minute, WalkFrom: 2 * time.Minute, Transfer: 3 * time.Minute, Walk: 500,
		},
		{
			Legs: []coretest.Leg{
				{Mode: core.LegBus, Service: "146", From: "62101", To: "65009", Ride: 35 * time.Minute, Dist: 9000},
			},
			First: at(t, "06:00"), Every: 15 * time.Minute,
			WalkTo: 5 * time.Minute, WalkFrom: 5 * time.Minute, Walk: 300,
		},
	}
}

// harness runs a bot with fakes for one user.
type harness struct {
	t      *testing.T
	bot    *bot.TelegramBot
	sender *fakeSender
	store  *bot.MemStore
	clock  *clock.Fake
	router *coretest.Router
	places *fakePlaces
	notice string // the notice the last tap returned
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{
		t:      t,
		sender: &fakeSender{},
		store:  bot.NewMemStore(),
		clock:  clock.NewFake(at(t, "10:25")),
		router: coretest.NewRouter(routes(t)...),
		places: &fakePlaces{
			search: map[string][]core.Place{
				"bartley mrt": {bartley},
				"oasis lrt":   {oasis},
				"tampines":    tampines,
			},
			found:   map[string]int{},
			reverse: map[core.LatLng]core.Place{},
		},
	}
	h.bot = &bot.TelegramBot{
		Store:   h.store,
		Sender:  h.sender,
		Places:  h.places,
		Planner: core.Planner{Router: h.router, Clock: h.clock},
		Fares:   fakeFares{},
		Log:     slog.New(slog.DiscardHandler),
	}
	h.store.Now = h.clock.Now
	return h
}

func (h *harness) handle(u bot.Update) {
	u.UserID, u.ChatID = userID, chatID
	h.notice = h.bot.Handle(context.Background(), u)
}

func (h *harness) command(name string)     { h.handle(bot.Update{Command: name}) }
func (h *harness) text(s string)           { h.handle(bot.Update{Text: s}) }
func (h *harness) location(ll core.LatLng) { h.handle(bot.Update{Location: &ll}) }

// tap taps the button labelled label on the newest message that has one.
func (h *harness) tap(label string) {
	h.t.Helper()
	for id := h.sender.count(); id > 0; id-- {
		if b, ok := h.sender.button(id, label); ok {
			h.tapOn(id, b.Data)
			return
		}
	}
	h.t.Fatalf("no button %q; buttons: %v", label, h.labels())
}

func (h *harness) tapOn(id int, data string) {
	h.handle(bot.Update{Button: &bot.ButtonTap{Data: data, MessageID: id}})
}

// last is the text of the message sent or edited last.
func (h *harness) last() string { return h.sender.last() }

// labels lists the buttons of the newest message that has any.
func (h *harness) labels() []string {
	for id := h.sender.count(); id > 0; id-- {
		if rows := h.sender.get(id).buttons; len(rows) > 0 {
			return lo.Map(lo.Flatten(rows), func(b bot.Button, _ int) string { return b.Text })
		}
	}
	return nil
}

func (h *harness) user() bot.User {
	h.t.Helper()
	u, ok, err := h.store.User(context.Background(), userID)
	if err != nil || !ok {
		h.t.Fatalf("no user: %v", err)
	}
	return u
}

func (h *harness) inFlow() bool {
	_, ok, err := h.store.Conversation(context.Background(), userID)
	if err != nil {
		h.t.Fatal(err)
	}
	return ok
}

// changeHome asks for a new home from /places, or for a first one from
// /start.
func (h *harness) changeHome() {
	h.t.Helper()
	if u, ok, _ := h.store.User(context.Background(), userID); !ok || u.Home == nil {
		h.command("start")
		return
	}
	h.command("places")
	h.tap("🏠 Home")
	h.tap("📍 Edit location")
}

// setHome goes through changeHome with Bartley, confirming it.
func (h *harness) setHome() {
	h.t.Helper()
	h.changeHome()
	h.text("bartley mrt")
	h.tap("Yes")
}

// startPlan starts an ad-hoc trip from the menu.
func (h *harness) startPlan() {
	h.t.Helper()
	h.openMenu("🧭 Plan a new trip", "New ad-hoc trip")
}

// startRecurring opens the recurring trips from the menu.
func (h *harness) startRecurring() {
	h.t.Helper()
	h.openMenu("🗓 Manage trips", "Manage recurring trips")
}

// planDest plans an ad-hoc trip from home to the arrival day for dest, which is
// confirmed and not saved.
func (h *harness) planDest(query string) {
	h.t.Helper()
	h.startPlan()
	h.tap("🏠 Home")
	h.text(query)
	h.tap("Yes")
	h.tap("No")
}

// planTo plans an ad-hoc trip up to the options for dest, arriving at hh:mm today.
func (h *harness) planTo(query, hour, minute string) {
	h.t.Helper()
	h.planDest(query)
	h.tap("Today")
	h.tap(hour)
	h.tap(hour + ":" + minute)
}

// requireContains fails unless s contains every part.
func requireContains(t *testing.T, s string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(s, p) {
			t.Fatalf("missing %q in:\n%s", p, s)
		}
	}
}

// fakeSender records messages; message IDs start at 1.
type fakeSender struct {
	mu        sync.Mutex
	msgs      []*sentMessage
	touched   int  // ID of the message sent or edited last
	failEdits bool // Edit fails, as for a message too old to edit
}

type sentMessage struct {
	text    string
	buttons [][]bot.Button
}

func (f *fakeSender) Send(_ context.Context, chat int64, m bot.Message) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if chat != chatID {
		return 0, fmt.Errorf("send to chat %d", chat)
	}
	f.msgs = append(f.msgs, &sentMessage{text: m.Text, buttons: m.Buttons})
	f.touched = len(f.msgs)
	return f.touched, nil
}

func (f *fakeSender) Edit(_ context.Context, _ int64, id int, m bot.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failEdits {
		return errors.New("message can't be edited")
	}
	if id < 1 || id > len(f.msgs) {
		return errors.New("no such message")
	}
	f.msgs[id-1] = &sentMessage{text: m.Text, buttons: m.Buttons}
	f.touched = id
	return nil
}

func (f *fakeSender) RemoveButtons(_ context.Context, _ int64, id int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id < 1 || id > len(f.msgs) {
		return errors.New("no such message")
	}
	f.msgs[id-1].buttons = nil
	return nil
}

func (f *fakeSender) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.msgs)
}

func (f *fakeSender) get(id int) sentMessage {
	f.mu.Lock()
	defer f.mu.Unlock()
	return *f.msgs[id-1]
}

func (f *fakeSender) last() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.touched == 0 {
		return ""
	}
	return f.msgs[f.touched-1].text
}

func (f *fakeSender) button(id int, label string) (bot.Button, bool) {
	return lo.Find(lo.Flatten(f.get(id).buttons), func(b bot.Button) bool { return b.Text == label })
}

// texts lists every message's current text, oldest first.
func (f *fakeSender) texts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return lo.Map(f.msgs, func(m *sentMessage, _ int) string { return m.text })
}

// fakePlaces answers searches from a table, keyed by lower-case query.
type fakePlaces struct {
	search  map[string][]core.Place
	found   map[string]int // total found, when more than the page holds
	reverse map[core.LatLng]core.Place
	fail    bool
	panics  bool
}

func (f *fakePlaces) Search(_ context.Context, query string) ([]core.Place, int, error) {
	if f.panics {
		panic("bug in place search")
	}
	if f.fail {
		return nil, 0, errors.New("onemap down")
	}
	q := strings.ToLower(query)
	matches := f.search[q]
	return matches, max(f.found[q], len(matches)), nil
}

func (f *fakePlaces) Reverse(_ context.Context, ll core.LatLng) (core.Place, bool, error) {
	if f.fail {
		return core.Place{}, false, errors.New("onemap down")
	}
	p, ok := f.reverse[ll]
	return p, ok, nil
}

// fakeFares charges $1.00 plus 10 cents a transfer.
type fakeFares struct{}

func (fakeFares) For(string) core.FareFunc {
	return func(it core.Itinerary) (core.Fare, bool) {
		return core.Fare{Cents: 100 + 10*it.Transfers}, true
	}
}
