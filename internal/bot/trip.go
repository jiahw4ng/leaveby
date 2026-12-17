package bot

import (
	"context"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// setAlert starts UC02 for the chosen route: it asks to replace a trip
// already scheduled (1a), then to confirm the trip and its alert time (2).
func (s *session) setAlert(ctx context.Context) error {
	s.dropPrompt(ctx)
	if s.departurePassed() {
		s.end()
		return s.send(ctx, Message{Text: textDeparturePassed})
	}
	old, ok, err := s.b.Store.ScheduledTrip(ctx, s.user.TelegramID)
	if err != nil {
		return err
	}
	// A trip whose latest departure has passed is over, though nothing has
	// marked it expired yet: saving the new one closes it.
	if ok && old.Plan.LatestDeparture.After(s.now()) {
		s.conv.Step = stepReplaceTrip
		return s.prompt(ctx, Message{Text: replaceTripText(old, s.now()), Buttons: yesNo()})
	}
	return s.confirmAlert(ctx)
}

// replaceTripButton answers whether to replace the scheduled trip (UC02 1a).
func (s *session) replaceTripButton(ctx context.Context, key string) (bool, error) {
	switch key {
	case cbYes:
		if err := s.answer(ctx, textReplacingTrip); err != nil {
			return true, err
		}
		return true, s.confirmAlert(ctx)
	case cbNo:
		old, _, err := s.b.Store.ScheduledTrip(ctx, s.user.TelegramID)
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

// confirmAlert shows the trip, its latest departure and alert time, and asks
// to confirm (UC02 2).
func (s *session) confirmAlert(ctx context.Context) error {
	s.conv.Step = stepAlertConfirm
	return s.prompt(ctx, Message{Text: confirmAlertText(s.newTrip(), s.user.LeadMin, s.now()), Buttons: yesNo()})
}

// alertConfirmButton saves the trip (UC02 3-4) or drops it (3a).
func (s *session) alertConfirmButton(ctx context.Context, key string) (bool, error) {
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
