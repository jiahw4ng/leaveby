package bot

import (
	"context"
	"strconv"
	"strings"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// replaceTripBehaviour is stepReplaceTrip: a trip is already scheduled,
// replace it, Yes or No (UC02 1a).
func replaceTripBehaviour() stepBehaviour {
	return stepBehaviour{
		view: func(s *session) Message {
			return Message{Text: replaceTripText(s.scheduled, s.now()), Buttons: yesNo()}
		},
		onButton: (*session).replaceTripButton,
	}
}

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

// setAlert starts UC02 for the chosen route: it asks to replace a trip
// already scheduled (1a), then to confirm the trip and its alert time (2).
func (s *session) setAlert(ctx context.Context) error {
	s.dropPrompt(ctx)
	if s.departurePassed() {
		s.end()
		return s.sayWithoutButtons(ctx, Message{Text: textDeparturePassed})
	}
	old, ok, err := s.activeTrip(ctx)
	if err != nil {
		return err
	}
	if ok {
		s.scheduled = old
		return s.showNextStep(ctx, stepReplaceTrip)
	}
	return s.showNextStep(ctx, stepAlertConfirm)
}

// replaceTripButton answers whether to replace the scheduled trip (UC02 1a).
func (s *session) replaceTripButton(ctx context.Context, key, _ string) (bool, error) {
	switch key {
	case cbYes:
		if err := s.answer(ctx, textReplacingTrip); err != nil {
			return true, err
		}
		return true, s.showNextStep(ctx, stepAlertConfirm)
	case cbNo:
		old, _, err := s.b.Store.CurrentTrip(ctx, s.user.TelegramID)
		if err != nil {
			return true, err
		}
		err = s.answer(ctx, keepTripText(old))
		s.end()
		return true, err
	default:
		return false, nil
	}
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

// activeTrip is the user's scheduled trip, if its latest departure is still
// to come. One whose departure has passed is over, though its job may not
// have marked it expired yet; saving a new trip closes it.
func (s *session) activeTrip(ctx context.Context) (Trip, bool, error) {
	t, ok, err := s.b.Store.CurrentTrip(ctx, s.user.TelegramID)
	if err != nil || !ok || !t.Plan.LatestDeparture.After(s.now()) {
		return Trip{}, false, err
	}
	return t, true, nil
}

// showTrip is /trip (UC09). It shows the scheduled trip, and after its latest
// departure still shows it until the arrival time, without the cancel
// button, for a user on the way. The trip is shown at once from what is
// stored, then its route step by step, which must be asked of the router
// again (design: Storing trips). If that fails, the first message stands.
func (s *session) showTrip(ctx context.Context) error {
	s.end()
	t, ok, err := s.b.Store.CurrentTrip(ctx, s.user.TelegramID)
	if err != nil {
		return err
	}
	if !ok || !t.ArriveBy.After(s.now()) {
		return s.sayWithoutButtons(ctx, Message{Text: textNoTrip})
	}
	var buttons [][]Button
	if t.Plan.LatestDeparture.After(s.now()) {
		buttons = [][]Button{{{Text: "❌ Cancel trip", Data: tripData(t.ID, cbTripCancel)}}}
	}
	id, err := s.say(ctx, Message{Text: tripText(t, keyRides(t.Plan.RouteKey), s.now()), Buttons: buttons})
	if err != nil {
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
	m := Message{Text: tripText(t, tripLegsText(t, it, fromHome), s.now()), Buttons: buttons}
	if err := s.b.Sender.Edit(ctx, s.chat, id, m); err != nil {
		s.b.log().WarnContext(ctx, "edit message", "user", s.user.TelegramID, "err", err)
	}
	return nil
}

// tripData is the callback data of a trip's button.
func tripData(tripID int64, action string) string {
	return cbTrip + ":" + strconv.FormatInt(tripID, 10) + ":" + action
}

// tripButton handles a trip's button, whose data after "trip:" is value. It
// leaves any flow the user is in as it is. A trip that is over, replaced or
// not the user's loses its buttons.
func (s *session) tripButton(ctx context.Context, value string) (notice string, err error) {
	idText, action, _ := strings.Cut(value, ":")
	id, parseErr := strconv.ParseInt(idText, 10, 64)
	t, ok, err := s.activeTrip(ctx)
	if err != nil {
		return "", err
	}
	if parseErr != nil || action != cbTripCancel || !ok || t.ID != id {
		s.removeButtons(ctx, s.tap.id)
		return textTripOver, nil
	}
	// Its job may have ended the trip since.
	if ok, err = s.b.Store.CancelTrip(ctx, s.user.TelegramID, id); err != nil {
		return "", err
	}
	if !ok {
		s.removeButtons(ctx, s.tap.id)
		return textTripOver, nil
	}
	s.b.log().InfoContext(ctx, "trip cancelled", "user", s.user.TelegramID, "trip", id)
	return "", s.sayWithoutButtons(ctx, Message{Text: tripCancelledText(t, s.now())})
}
