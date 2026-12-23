package bot

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// alertConfirmBehaviour is stepAlertConfirm: the trip, its latest departure
// and alert time, Yes or No (UC02 2).
func alertConfirmBehaviour() stepBehaviour {
	return stepBehaviour{
		view: func(s *session) Message {
			return Message{Text: confirmAlertText(s.newTrip(), s.user.LeadMin, s.now()), Buttons: yesNo()}
		},
		onButton: (*session).alertConfirmButton,
	}
}

// setAlert starts UC02 for the chosen route: it asks to confirm the trip and
// its alert time (2), unless the user has as many trips as allowed (1a).
func (s *session) setAlert(ctx context.Context) error {
	s.dropPrompt(ctx)
	if s.departurePassed() {
		s.end()
		return s.sayWithoutButtons(ctx, Message{Text: textDeparturePassed})
	}
	trips, err := s.b.Store.UpcomingTrips(ctx, s.user.TelegramID, s.now())
	if err != nil {
		return err
	}
	if lo.CountBy(trips, s.toCome) >= MaxScheduledTrips {
		s.end()
		return s.sayWithoutButtons(ctx, Message{Text: tooManyTripsText()})
	}
	return s.showNextStep(ctx, stepAlertConfirm)
}

// alertConfirmButton saves the trip (UC02 3-4) or drops it (3a).
func (s *session) alertConfirmButton(ctx context.Context, key, _ string) (bool, error) {
	switch key {
	case cbYes:
		if s.departurePassed() { // the clock moved while the user decided
			err := s.answer(ctx, textDeparturePassed)
			s.end()
			return true, err
		}
		t := s.newTrip()
		id, err := s.b.Store.ScheduleTrip(ctx, s.user.TelegramID, t)
		if errors.Is(err, ErrTooManyTrips) { // saved another way meanwhile
			err := s.answer(ctx, tooManyTripsText())
			s.end()
			return true, err
		}
		if errors.Is(err, ErrSamePlace) {
			err := s.answer(ctx, textSamePlace)
			s.end()
			return true, err
		}
		if err != nil {
			return true, err
		}
		s.b.log().InfoContext(ctx, "trip scheduled", "user", s.user.TelegramID, "trip", id,
			"latest_departure", t.Plan.LatestDeparture, "alert_at", t.AlertAt)
		p := s.conv.Plan
		fromHome := s.user.Home != nil && t.From.LatLng == s.user.Home.LatLng
		err = s.answer(ctx, alertSetText(t, p.Options[p.Chosen].Itinerary, fromHome, s.now()))
		s.end()
		return true, err
	case cbNo:
		err := s.answer(ctx, textNoAlert)
		s.end()
		return true, err
	default:
		return false, nil
	}
}

// departurePassed reports whether the chosen route's latest departure has
// passed, leaving nothing to alert for.
func (s *session) departurePassed() bool {
	p := s.conv.Plan
	return !p.Options[p.Chosen].Itinerary.Start.After(s.now())
}

// newTrip is the trip for the chosen route.
func (s *session) newTrip() Trip {
	p := s.conv.Plan
	chosen := p.Options[p.Chosen]
	plan := core.NewTripPlan(chosen.Itinerary, chosen.RouteKey, p.ArriveBy, lo.FromPtr(p.SafeDeparture))
	return Trip{
		From:     s.from(),
		To:       *p.To,
		ArriveBy: p.ArriveBy,
		Plan:     plan,
		AlertAt:  plan.LatestDeparture.Add(-s.user.Lead()),
	}
}

// toCome reports whether t's latest departure is still to come. A trip past
// it is over or under way, though its job may not have expired it yet.
func (s *session) toCome(t Trip) bool { return t.Plan.LatestDeparture.After(s.now()) }

// showTrips is /trips (UC09): the list of trips.
func (s *session) showTrips(ctx context.Context) error {
	s.end()
	return s.listTrips(ctx, false)
}

// listTrips says the user's trips, scheduled or under way, with a button to
// show each. fromMenu adds the way back to the menu.
func (s *session) listTrips(ctx context.Context, fromMenu bool) error {
	trips, err := s.b.Store.UpcomingTrips(ctx, s.user.TelegramID, s.now())
	if err != nil {
		return err
	}
	all := len(trips)
	trips = lo.Filter(trips, func(t Trip, _ int) bool { return t.SeriesID == 0 }) // the others are in /recurring
	m := Message{Text: lo.Ternary(all == 0, textNoTrip, textOnlyRecurring)}
	if len(trips) > 0 {
		show := lo.Ternary(fromMenu, cbTripMenuShow, cbTripShow)
		m.Text = tripsText(trips, s.user.Home, s.now())
		m.Buttons = numberRows(len(trips), func(i int) string { return tripData(trips[i].ID, show) })
	}
	if fromMenu {
		m.Buttons = append(m.Buttons, []Button{{Text: "⬅ Back", Data: cbTrip + ":" + cbTripMenu}})
	}
	_, err = s.say(ctx, m)
	return err
}

// showTrip turns the tapped list into trip t. After its latest departure it
// is still shown until the arrival time, without the cancel button, for a
// user on the way. The trip is shown at once from what is stored, then with
// its route step by step, which must be asked of the router again (design:
// Storing trips). If that fails, what is shown stands.
func (s *session) showTrip(ctx context.Context, t Trip, fromMenu bool) error {
	list := lo.Ternary(fromMenu, cbTripMenuList, cbTripList)
	buttons := [][]Button{{{Text: "⬅ Back", Data: cbTrip + ":" + list}}}
	if s.toCome(t) {
		buttons = append([][]Button{{{Text: "❌ Cancel trip", Data: tripData(t.ID, cbTripCancel)}}}, buttons...)
	}
	if _, err := s.say(ctx, Message{Text: tripText(t, keyRides(t.Plan.RouteKey), s.now()), Buttons: buttons}); err != nil {
		return err
	}
	if err := s.flush(ctx); err != nil { // show it while the router is asked
		return err
	}

	it, ok, err := s.b.Planner.TripRun(ctx, t.From.LatLng, t.To.LatLng, t.ArriveBy, t.Plan, s.user.Prefs)
	if err != nil {
		s.b.log().WarnContext(ctx, "trip route", "user", s.user.TelegramID, "trip", t.ID, "err", err)
	}
	if err != nil || !ok {
		return nil
	}
	fromHome := s.user.Home != nil && t.From.LatLng == s.user.Home.LatLng
	_, err = s.say(ctx, Message{Text: tripText(t, tripLegsText(t, it, fromHome), s.now()), Buttons: buttons})
	return err
}

// tripData is the callback data of a trip's button.
func tripData(tripID int64, action string) string {
	return cbTrip + ":" + strconv.FormatInt(tripID, 10) + ":" + action
}

// tripButton handles a button of the list of trips or of one trip, whose data
// after "trip:" is value. It leaves any flow the user is in as it is,
// but for going back to the menu.
func (s *session) tripButton(ctx context.Context, value string) (notice string, err error) {
	switch value {
	case cbTripList, cbTripMenuList:
		return "", s.listTrips(ctx, value == cbTripMenuList)
	case cbTripMenu:
		if s.conv.PromptID != s.tap.id {
			s.dropPrompt(ctx) // the menu replaces any other flow, as a command does
		}
		return "", s.showMenu(ctx, stepMenuTrips)
	}
	idText, action, _ := strings.Cut(value, ":")
	id, parseErr := strconv.ParseInt(idText, 10, 64)
	if parseErr != nil {
		s.removeButtons(ctx, s.tap.id)
		return textTripOver, nil
	}
	t, ok, err := s.b.Store.Trip(ctx, s.user.TelegramID, id)
	if err != nil {
		return "", err
	}
	fromMenu := action == cbTripMenuShow
	show := action == cbTripShow || fromMenu
	switch {
	case show && ok && t.ArriveBy.After(s.now()):
		return "", s.showTrip(ctx, t, fromMenu)
	case show: // the list is out of date
		return textTripOver, s.listTrips(ctx, fromMenu)
	case action == cbTripCancel && ok && s.toCome(t):
		return s.cancelTrip(ctx, t)
	default:
		s.removeButtons(ctx, s.tap.id)
		return textTripOver, nil
	}
}

// cancelTrip cancels t (UC09 2b), unless its job has ended it since.
func (s *session) cancelTrip(ctx context.Context, t Trip) (notice string, err error) {
	ok, err := s.b.Store.CancelTrip(ctx, s.user.TelegramID, t.ID)
	if err != nil {
		return "", err
	}
	if !ok {
		s.removeButtons(ctx, s.tap.id)
		return textTripOver, nil
	}
	s.b.log().InfoContext(ctx, "trip cancelled", "user", s.user.TelegramID, "trip", t.ID)
	return "", s.sayWithoutButtons(ctx, Message{Text: tripCancelledText(t, s.now())})
}
