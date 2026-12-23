package bot

import (
	"context"
	"fmt"
	"time"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// /start (UC12) is a menu, edited in place: the main one and two submenus. A
// button starts its flow as the flow's command does, in the same message. The
// flow's first screen gets a Back button to the menu it was opened from
// (Conversation.Menu), but for /prefs, which has Cancel.

// Values of cbMenu.
const (
	menuPlan          = "plan"          // the submenu to plan a trip
	menuTrips         = "trips"         // the submenu to manage trips
	menuPlaces        = "places"        // /places
	menuPrefs         = "prefs"         // /prefs
	menuNewTrip       = "new"           // an ad-hoc trip
	menuNewRecurring  = "new_recurring" // a new recurring trip
	menuTripList      = "list"          // the ad-hoc trips
	menuRecurringList = "recurring"     // the recurring trips
)

// menuGlance is what the main menu says of the user's trips, found before it
// is shown.
type menuGlance struct {
	underWay []Trip
	next     *nextTrip // nil if there is none
}

// nextTrip is the trip to arrive soonest of those still to leave.
type nextTrip struct {
	from, to core.Place
	arriveBy time.Time
	leaveBy  time.Time // zero for a recurring trip's not planned yet
	days     core.Days // of its recurring trip, or 0
}

// menuBehaviour is stepMenu, the main menu.
func menuBehaviour() stepBehaviour {
	return stepBehaviour{
		view: func(s *session) Message {
			return Message{
				Text: "What would you like to do?\n\n" + glanceText(s.glance, s.user.Home, s.now()),
				Buttons: [][]Button{
					menuRow("🧭 Plan a new trip", menuPlan),
					menuRow("🗓 Manage trips", menuTrips),
					menuRow("📍 Manage places", menuPlaces),
					menuRow("⚙️ Change preferences", menuPrefs),
				},
			}
		},
		onButton: (*session).menuButton,
	}
}

// menuPlanBehaviour is stepMenuPlan, the submenu to plan a trip.
func menuPlanBehaviour() stepBehaviour {
	return stepBehaviour{
		view: func(*session) Message {
			return Message{Text: textMenuPlan, Buttons: [][]Button{
				menuRow("New ad-hoc trip", menuNewTrip), menuRow("New recurring trip", menuNewRecurring), menuBackRow(),
			}}
		},
		onButton: (*session).menuButton,
	}
}

// menuTripsBehaviour is stepMenuTrips, the submenu to manage trips.
func menuTripsBehaviour() stepBehaviour {
	return stepBehaviour{
		view: func(*session) Message {
			return Message{Text: textMenuTrips, Buttons: [][]Button{
				menuRow("Manage ad-hoc trips", menuTripList), menuRow("Manage recurring trips", menuRecurringList), menuBackRow(),
			}}
		},
		onButton: (*session).menuButton,
	}
}

func menuRow(text, value string) []Button { return []Button{{Text: text, Data: cbMenu + ":" + value}} }

func menuBackRow() []Button { return []Button{{Text: "⬅ Back", Data: cbBack}} }

// showMenu shows the menu at step: in the tapped message, or in a new one.
func (s *session) showMenu(ctx context.Context, step string) error {
	if step == stepMenu {
		if err := s.loadGlance(ctx); err != nil {
			return err
		}
	}
	s.conv = Conversation{Flow: flowMenu}
	return s.showPage(ctx, step)
}

// backToMenu shows the menu that the flow was opened from, if it was.
func (s *session) backToMenu(ctx context.Context) (bool, error) {
	if s.conv.Menu == "" {
		return false, nil
	}
	return true, s.showMenu(ctx, s.conv.Menu)
}

// withMenuBack adds the way back to a flow's first screen, if the flow was
// opened from the menu.
func (s *session) withMenuBack(rows [][]Button) [][]Button {
	if s.conv.Menu == "" {
		return rows
	}
	return append(rows, menuBackRow())
}

// menuButton handles the buttons of all three menus.
func (s *session) menuButton(ctx context.Context, key, value string) (bool, error) {
	if key == cbBack && s.conv.Step != stepMenu {
		return true, s.showMenu(ctx, stepMenu)
	}
	if key != cbMenu {
		return false, nil
	}
	s.conv.Menu = s.conv.Step // where Back returns to
	switch value {
	case menuPlan:
		return true, s.showMenu(ctx, stepMenuPlan)
	case menuTrips:
		return true, s.showMenu(ctx, stepMenuTrips)
	case menuPlaces:
		return true, s.startPlaces(ctx)
	case menuPrefs:
		return true, s.startPrefs(ctx)
	case menuNewTrip:
		return true, s.startPlan(ctx)
	case menuNewRecurring:
		return true, s.addRecurring(ctx)
	case menuTripList:
		s.end()
		return true, s.listTrips(ctx)
	case menuRecurringList:
		return true, s.showRecurring(ctx, "")
	default:
		return false, nil
	}
}

// loadGlance finds the trips under way and the next one, which may be a
// recurring trip's that is not planned yet.
func (s *session) loadGlance(ctx context.Context) error {
	trips, err := s.b.Store.UpcomingTrips(ctx, s.user.TelegramID, s.now())
	if err != nil {
		return err
	}
	series, err := s.b.Store.RecurringTrips(ctx, s.user.TelegramID)
	if err != nil {
		return err
	}
	toCome, underWay := lo.FilterReject(trips, func(t Trip, _ int) bool { return s.toCome(t) })
	next := lo.Map(toCome, func(t Trip, _ int) nextTrip {
		r, _ := lo.Find(series, func(r RecurringTrip) bool { return r.ID == t.SeriesID })
		return nextTrip{from: t.From, to: t.To, arriveBy: t.ArriveBy, leaveBy: t.Plan.LatestDeparture, days: r.Weekly.Days}
	})
	for _, r := range series {
		if r.Next.After(s.now()) {
			next = append(next, nextTrip{from: r.From, to: r.To, arriveBy: r.Next, days: r.Weekly.Days})
		}
	}
	s.glance = menuGlance{underWay: underWay}
	if len(next) > 0 {
		soonest := lo.MinBy(next, func(a, b nextTrip) bool { return a.arriveBy.Before(b.arriveBy) })
		s.glance.next = &soonest
	}
	return nil
}

func glanceText(g menuGlance, home *core.Place, now time.Time) string {
	out := ""
	for _, t := range g.underWay {
		out += fmt.Sprintf("🚶 On the way from <b>%s</b> to <b>%s</b>, arrive by <b>%s</b>\n\n",
			homeOrName(t.From, home), homeOrName(t.To, home), hhmm(t.ArriveBy))
	}
	n := g.next
	if n == nil {
		return out + "No more upcoming trips scheduled."
	}
	when, at := "leave", n.leaveBy
	if at.IsZero() {
		when, at = "arrive", n.arriveBy
	}
	out += fmt.Sprintf("Next: <b>%s</b> → <b>%s</b>, %s by <b>%s</b> %s",
		homeOrName(n.from, home), homeOrName(n.to, home), when, hhmm(at), dayPhrase(at, now))
	if n.days != 0 {
		out += "\n🔁 " + daysText(n.days)
	}
	return out
}
