package bot

import (
	"context"
	"errors"
	"strconv"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// /recurring (UC11) lists the trips that repeat every week, to look at,
// delete or add to. A new one asks for the start and destination as an
// ad-hoc trip does (chooser.go), then the hour and minute (timepicker.go), then the days.
// Its route is not picked: the PlanRecurring job plans each day's trip a few
// hours ahead.

// recurringData is the recurring trip being added, with Plan's start,
// destination and hour, or the one open.
type recurringData struct {
	ID     int64     `json:"id,omitempty"` // the one open
	Minute int       `json:"minute"`
	Days   core.Days `json:"days"`
}

// recurringPage is what stepRecurring, stepRecurringOpen and
// stepRecurringDelete show, found before they are shown.
type recurringPage struct {
	all  []RecurringTrip
	open RecurringTrip
	trip *Trip  // the open one's trip still to leave, if one is planned
	note string // said first; empty for none
}

// recurringBehaviour is stepRecurring: the recurring trips, numbered, and a
// button to add one (UC11 2).
func recurringBehaviour() stepBehaviour {
	return stepBehaviour{view: recurringView, onButton: (*session).recurringButton}
}

// recurringOpenBehaviour is stepRecurringOpen: one recurring trip and its
// next trip, with a button to delete it.
func recurringOpenBehaviour() stepBehaviour {
	return stepBehaviour{
		view: func(s *session) Message {
			return Message{
				Text:    recurringText(s.recurring.open, s.recurring.trip, s.user, s.now()),
				Buttons: [][]Button{{{Text: "🗑 Delete", Data: cbRecurringDelete}}, {{Text: "⬅ Back", Data: cbBack}}},
			}
		},
		onButton: (*session).recurringOpenButton,
	}
}

// recurringDeleteBehaviour is stepRecurringDelete: delete it? Yes or No.
func recurringDeleteBehaviour() stepBehaviour {
	return stepBehaviour{
		view: func(s *session) Message {
			return Message{Text: deleteRecurringText(s.recurring.open, s.recurring.trip, s.user.Home), Buttons: yesNo()}
		},
		onButton: (*session).recurringDeleteButton,
	}
}

// daysBehaviour is stepDays: the days of the week, each on or off.
func daysBehaviour() stepBehaviour {
	return stepBehaviour{view: daysView, onButton: (*session).daysButton}
}

// recurringConfirmBehaviour is stepRecurringConfirm: the new recurring trip,
// Yes or No.
func recurringConfirmBehaviour() stepBehaviour {
	return stepBehaviour{
		view: func(s *session) Message {
			return Message{Text: confirmRecurringText(s.newRecurring(), s.conv.Plan, s.user, s.now()), Buttons: yesNo()}
		},
		onButton: (*session).recurringConfirmButton,
	}
}

// startRecurring is /recurring.
func (s *session) startRecurring(ctx context.Context) error { return s.showRecurring(ctx, "") }

// showRecurring starts the flow over, at the recurring trips as they are now.
func (s *session) showRecurring(ctx context.Context, note string) error {
	all, err := s.b.Store.RecurringTrips(ctx, s.user.TelegramID)
	if err != nil {
		return err
	}
	s.conv = Conversation{Flow: flowRecurring, Menu: s.conv.Menu}
	s.recurring = recurringPage{all: all, note: note}
	return s.showPage(ctx, stepRecurring)
}

func recurringView(s *session) Message {
	all := s.recurring.all
	rows := numberRows(len(all), func(i int) string { return cbRecurring + ":" + strconv.FormatInt(all[i].ID, 10) })
	rows = append(rows, []Button{{Text: "➕ New recurring trip", Data: cbRecurringAdd}})
	return Message{Text: under(s.recurring.note, recurringListText(all, s.user.Home)), Buttons: s.withMenuBack(rows)}
}

func (s *session) recurringButton(ctx context.Context, key, value string) (bool, error) {
	switch key {
	case cbBack:
		return s.backToMenu(ctx)
	case cbRecurring:
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return false, nil
		}
		return true, s.openRecurring(ctx, id, stepRecurringOpen)
	case cbRecurringAdd:
		return true, s.addRecurring(ctx)
	default:
		return false, nil
	}
}

// openRecurring shows recurring trip id at step. One deleted since its button
// was shown gets the list instead.
func (s *session) openRecurring(ctx context.Context, id int64, step string) error {
	all, err := s.b.Store.RecurringTrips(ctx, s.user.TelegramID)
	if err != nil {
		return err
	}
	open, ok := lo.Find(all, func(r RecurringTrip) bool { return r.ID == id })
	if !ok {
		return s.showRecurring(ctx, textRecurringGone)
	}
	trips, err := s.b.Store.UpcomingTrips(ctx, s.user.TelegramID, s.now())
	if err != nil {
		return err
	}
	s.conv = Conversation{Flow: flowRecurring, Menu: s.conv.Menu, Recurring: recurringData{ID: id}}
	s.recurring = recurringPage{open: open}
	if t, ok := lo.Find(trips, func(t Trip) bool { return t.SeriesID == id && s.toCome(t) }); ok {
		s.recurring.trip = &t
	}
	return s.showPage(ctx, step)
}

func (s *session) recurringOpenButton(ctx context.Context, key, _ string) (bool, error) {
	switch key {
	case cbBack:
		return true, s.showRecurring(ctx, "")
	case cbRecurringDelete:
		return true, s.openRecurring(ctx, s.conv.Recurring.ID, stepRecurringDelete)
	default:
		return false, nil
	}
}

func (s *session) recurringDeleteButton(ctx context.Context, key, _ string) (bool, error) {
	id := s.conv.Recurring.ID
	switch key {
	case cbYes:
		ok, err := s.b.Store.DeleteRecurringTrip(ctx, s.user.TelegramID, id)
		if err != nil {
			return true, err
		}
		s.b.log().InfoContext(ctx, "recurring trip deleted", "user", s.user.TelegramID, "series", id)
		return true, s.showRecurring(ctx, lo.Ternary(ok, textRecurringDeleted, textRecurringGone))
	case cbNo:
		return true, s.openRecurring(ctx, id, stepRecurringOpen)
	default:
		return false, nil
	}
}

// addRecurring starts a new recurring trip, unless the user has as many as
// allowed. A user without a home sets one first.
func (s *session) addRecurring(ctx context.Context) error {
	all, err := s.b.Store.RecurringTrips(ctx, s.user.TelegramID)
	if err != nil {
		return err
	}
	if len(all) >= MaxRecurringTrips {
		return s.showRecurring(ctx, tooManyRecurringText())
	}
	return s.startTrip(ctx, flowRecurring)
}

func daysView(s *session) Message {
	days := s.conv.Recurring.Days
	toggles := lo.Times(core.DaysPerWeek, func(i int) Button {
		return Button{Text: lo.Ternary(days.Has(i), "✅ ", "") + dayNames[i], Data: cbWeekday + ":" + strconv.Itoa(i)}
	})
	rows := append(lo.Chunk(toggles, daysPerRow),
		[]Button{{Text: "Select all", Data: cbWeekday + ":" + weekdayAll}, {Text: "Clear all", Data: cbWeekday + ":" + weekdayNone}},
		[]Button{{Text: "Done", Data: cbWeekday + ":" + weekdayDone}},
		backRow())
	return Message{Text: askDaysText(s.from(), s.conv.Plan, s.newRecurring().Weekly), Buttons: rows}
}

// daysPerRow keeps the names short of being cut on a phone.
const daysPerRow = 4

func (s *session) daysButton(ctx context.Context, key, value string) (bool, error) {
	if key == cbBack {
		return true, s.showPicker(ctx, s.conv.PromptID, stepMinute, "")
	}
	if key != cbWeekday {
		return false, nil
	}
	days := &s.conv.Recurring.Days
	switch value {
	case weekdayAll:
		*days = core.EveryDay
	case weekdayNone:
		*days = 0
	case weekdayDone:
		if *days == 0 {
			s.tap.notice = textNoDays
			return true, nil
		}
		return true, s.showNextStep(ctx, stepRecurringConfirm)
	default:
		i, err := strconv.Atoi(value)
		if err != nil || i < 0 || i >= core.DaysPerWeek {
			return false, nil
		}
		*days = days.Toggle(i)
	}
	return true, s.showNextStep(ctx, stepDays)
}

// newRecurring is the recurring trip being added. Its first trip is the first
// whose time to be planned is still ahead: one to arrive sooner is better
// planned as an ad-hoc trip, where the user can see whether it can be made.
func (s *session) newRecurring() RecurringTrip {
	p, d := s.conv.Plan, s.conv.Recurring
	w := core.Weekly{Days: d.Days, Minute: p.Hour*minsPerHour + d.Minute}
	return RecurringTrip{
		From: s.from(), To: *p.To, Weekly: w,
		Next: w.Next(s.now().Add(core.PlanAhead(s.user.Lead()))),
	}
}

func (s *session) recurringConfirmButton(ctx context.Context, key, _ string) (bool, error) {
	switch key {
	case cbYes:
		r := s.newRecurring()
		id, err := s.b.Store.SaveRecurringTrip(ctx, s.user.TelegramID, r)
		switch {
		case errors.Is(err, ErrTooManyRecurring): // saved another way meanwhile
			return true, s.showRecurring(ctx, tooManyRecurringText())
		case errors.Is(err, ErrSamePlace):
			return true, s.showRecurring(ctx, textSameEnds)
		case err != nil:
			return true, err
		}
		s.b.log().InfoContext(ctx, "recurring trip saved", "user", s.user.TelegramID, "series", id, "next", r.Next)
		return true, s.showRecurring(ctx, recurringSavedText(r, s.now()))
	case cbNo:
		return true, s.showRecurring(ctx, textRecurringNotSaved)
	default:
		return false, nil
	}
}
