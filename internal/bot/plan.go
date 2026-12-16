package bot

import (
	"context"
	"errors"
	"strconv"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// startPlan is /plan (UC01). A user without a home sets one first (1a).
func (s *session) startPlan(ctx context.Context) error {
	s.conv = Conversation{Flow: flowPlan}
	if s.user.Home == nil {
		if err := s.send(ctx, Message{Text: textNeedHome}); err != nil {
			return err
		}
		return s.askPlace(ctx, placeHome)
	}
	return s.askPlace(ctx, placeDest)
}

// from is where the trip starts: the place given (1b), or home.
func (s *session) from() core.Place {
	if p := s.conv.Plan.From; p != nil {
		return *p
	}
	return lo.FromPtr(s.user.Home)
}

// search runs the latest-departure search (UC01 7) in a "Searching" message
// that then becomes the answer.
func (s *session) search(ctx context.Context) error {
	id, err := s.b.Sender.Send(ctx, s.chat, Message{Text: textSearching})
	if err != nil {
		return err
	}
	p := &s.conv.Plan
	res, err := s.b.Planner.Plan(ctx, s.from().LatLng, p.To.LatLng, p.ArriveBy, s.user.Prefs)
	switch {
	case errors.Is(err, core.ErrArrivalPassed), errors.Is(err, core.ErrBeyondHorizon):
		return s.timePassed(ctx, id) // 6a, if the clock passed the time during the search
	case errors.Is(err, core.ErrRoutingUnavailable):
		s.b.log().WarnContext(ctx, "plan", "user", s.user.TelegramID, "err", err)
		s.end()
		return s.replace(ctx, id, Message{Text: textRoutingDown}) // 7c
	case err != nil:
		return err
	}

	switch res.Kind {
	case core.PlanNoRoute:
		text := noRouteText(res, *p, s.now()) // 7a
		s.end()
		return s.replace(ctx, id, Message{Text: text})
	case core.PlanFiltersExclude, core.PlanWalkExceeds:
		p.Result = &res
		s.conv.Step = stepRelax
		return s.replace(ctx, id, Message{Text: relaxText(res, s.user.Prefs), Buttons: yesNo()}) // 7b
	default:
		p.Result = &res
		return s.showOptions(ctx, id)
	}
}

// relaxButton answers whether to show routes outside the user's filters
// (UC01 7b2).
func (s *session) relaxButton(ctx context.Context, key string) (bool, error) {
	switch key {
	case cbYes:
		return true, s.showOptions(ctx, s.conv.PromptID)
	case cbNo:
		id := s.conv.PromptID
		s.end()
		return true, s.replace(ctx, id, Message{Text: textNoRoutesShown})
	default:
		return false, nil
	}
}

// showOptions turns message id into the route options (UC01 8).
func (s *session) showOptions(ctx context.Context, id int) error {
	p := &s.conv.Plan
	res := p.Result
	p.Options = core.RouteOptions(res.Search.Routes, s.fareFunc(res.Prefs.FareType))
	s.conv.Step = stepOptions
	buttons := lo.Map(p.Options, func(_ core.RouteOption, i int) Button {
		return Button{Text: strconv.Itoa(i + 1), Data: cbOption + ":" + strconv.Itoa(i)}
	})
	return s.replace(ctx, id, Message{Text: optionsText(*p, s.now()), Buttons: [][]Button{buttons}})
}

// optionButton shows the chosen route with its latest and safe departures
// (UC01 9-10).
func (s *session) optionButton(ctx context.Context, key, value string) (bool, error) {
	p := &s.conv.Plan
	i, err := strconv.Atoi(value)
	if key != cbOption || err != nil || i < 0 || i >= len(p.Options) {
		return false, nil
	}
	p.Chosen = i
	s.dropPrompt(ctx) // the options stay on screen for comparison
	chosen := p.Options[i]

	res := p.Result
	safe := safeDeparture{}
	safe.it, safe.ok, err = s.b.Planner.SafeDeparture(ctx, res.Search, chosen.RouteKey, s.from().LatLng, p.To.LatLng, res.Prefs)
	if err != nil {
		s.b.log().WarnContext(ctx, "safe departure", "user", s.user.TelegramID, "err", err)
		safe.failed = true
	}
	p.SafeDeparture = nil
	if safe.ok {
		p.SafeDeparture = &safe.it.Start
	}
	s.conv.Step = stepRoute
	return true, s.prompt(ctx, Message{
		Text:    routeText(*p, s.from(), s.user.Home, safe, res.Prefs, s.now()),
		Buttons: [][]Button{{alertButton, {Text: "What if I miss it?", Data: cbMissed}}},
	})
}

// alertButton sets an alert for the chosen route (UC02).
var alertButton = Button{Text: "🔔 Set alert", Data: cbAlert}

// routeButton sets an alert for the chosen route (UC02), or shows the next
// option after its latest departure (UC04).
func (s *session) routeButton(ctx context.Context, key string) (bool, error) {
	switch key {
	case cbAlert:
		return true, s.setAlert(ctx)
	case cbMissed:
		return true, s.missed(ctx)
	default:
		return false, nil
	}
}

// missed shows the next option after the chosen route's latest departure
// (UC04). The alert can still be set from its message.
func (s *session) missed(ctx context.Context) error {
	p := s.conv.Plan
	chosen := p.Options[p.Chosen]
	fb, err := s.b.Planner.Fallback(ctx, p.Result.Search, s.from().LatLng, p.To.LatLng,
		core.MissedDepartAt(chosen.Itinerary.Start), p.ArriveBy, p.Result.Prefs)
	if err != nil {
		s.b.log().WarnContext(ctx, "fallback", "user", s.user.TelegramID, "err", err)
		return s.send(ctx, Message{Text: textFallbackDown}) // the button stays, to try again
	}
	s.dropPrompt(ctx)
	return s.prompt(ctx, Message{Text: fallbackText(fb, chosen.Itinerary), Buttons: [][]Button{{alertButton}}})
}

func (s *session) fareFunc(fareType string) core.FareFunc {
	if s.b.Fares == nil {
		return nil
	}
	return s.b.Fares.For(fareType)
}

// safeDeparture is the outcome of Planner.SafeDeparture.
type safeDeparture struct {
	it     core.Itinerary
	ok     bool // false: no run arrives with the buffer to spare
	failed bool // the routing request failed
}
