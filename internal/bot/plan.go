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
// that then becomes the answer. What any earlier search found is dropped
// first: the start, destination or arrival time may have changed (8a).
func (s *session) search(ctx context.Context) error {
	p := &s.conv.Plan
	p.Result, p.Options, p.Chosen = nil, nil, 0
	p.SafeDeparture, p.Safe, p.Fallback = nil, nil, nil
	id, err := s.say(ctx, Message{Text: textSearching})
	if err != nil {
		return err
	}
	if err := s.flush(ctx); err != nil { // show it while the search runs
		return err
	}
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

// replan searches again for the same arrival time, after the start or
// destination changed (UC01 8a).
func (s *session) replan(ctx context.Context) error {
	s.conv.Place = placeData{}
	return s.search(ctx)
}

// showOptions turns message id into the route options (UC01 8), with
// buttons to change the start, destination or arrival time (8a).
func (s *session) showOptions(ctx context.Context, id int) error {
	p := &s.conv.Plan
	res := p.Result
	p.Options = core.RouteOptions(res.Search.Routes, s.fareFunc(res.Prefs.FareType))
	s.conv.Step = stepOptions
	buttons := lo.Map(p.Options, func(_ core.RouteOption, i int) Button {
		return Button{Text: strconv.Itoa(i + 1), Data: cbOption + ":" + strconv.Itoa(i)}
	})
	return s.replace(ctx, id, Message{Text: optionsText(*p, s.now()), Buttons: [][]Button{
		buttons,
		{{Text: "📍 Change start", Data: cbChangeFrom}, {Text: "🏁 Change destination", Data: cbChangeTo}},
		{{Text: "🕐 Change arrival time", Data: cbChangeTime}},
	}})
}

// optionsButton picks a route, or changes the start, destination or arrival
// time. A new arrival time is picked in a new picker; picking it searches
// again, as the first one did.
func (s *session) optionsButton(ctx context.Context, key, value string) (bool, error) {
	switch key {
	case cbChangeFrom:
		return true, s.changePlace(ctx, placeStart)
	case cbChangeTo:
		return true, s.changePlace(ctx, placeDest)
	case cbChangeTime:
		s.dropPrompt(ctx)
		return true, s.askDay(ctx)
	default:
		return s.optionButton(ctx, key, value)
	}
}

// optionButton turns the options message into the chosen route, with its
// latest and safe departures (UC01 9-10) and the next option if the latest
// departure is missed (UC04). Back turns it into the options again.
func (s *session) optionButton(ctx context.Context, key, value string) (bool, error) {
	p := &s.conv.Plan
	i, err := strconv.Atoi(value)
	if key != cbOption || err != nil || i < 0 || i >= len(p.Options) {
		return false, nil
	}
	p.Chosen = i
	safe := s.safeDeparture(ctx)
	p.SafeDeparture = nil
	if safe.ok {
		p.SafeDeparture = &safe.it.Start
	}
	fb := s.fallback(ctx)
	s.conv.Step = stepRoute
	buttons := [][]Button{{{Text: "🔔 Set alert", Data: cbAlert}}}
	if s.b.MapURL != "" {
		buttons = append(buttons, []Button{{Text: "🗺 Map", WebApp: mapLink(s.b.MapURL, s.conv.PromptID)}})
	}
	return true, s.replace(ctx, s.conv.PromptID, Message{
		Text:    routeText(*p, s.from(), s.user.Home, safe, fb, p.Result.Prefs, s.now()),
		Buttons: append(buttons, backRow()),
	})
}

// safeDeparture finds the chosen route's safe departure. Each answer is kept
// with the options, so going back and picking the route again costs no
// request; a failed request is not kept, so the next pick tries again.
func (s *session) safeDeparture(ctx context.Context) safeDeparture {
	p := &s.conv.Plan
	if kept, ok := p.Safe[p.Chosen]; ok {
		return safeDeparture{it: kept.Itinerary, ok: kept.OK}
	}
	res := p.Result
	var safe safeDeparture
	var err error
	safe.it, safe.ok, err = s.b.Planner.SafeDeparture(ctx, res.Search, p.Options[p.Chosen].RouteKey, s.from().LatLng, p.To.LatLng, res.Prefs)
	if err != nil {
		s.b.log().WarnContext(ctx, "safe departure", "user", s.user.TelegramID, "err", err)
		return safeDeparture{failed: true}
	}
	if p.Safe == nil {
		p.Safe = map[int]keptSafe{}
	}
	p.Safe[p.Chosen] = keptSafe{Itinerary: safe.it, OK: safe.ok}
	return safe
}

// fallback finds the next option after the chosen route's latest departure
// (UC04), kept like the safe departure. It is nil if the request failed.
func (s *session) fallback(ctx context.Context) *core.FallbackResult {
	p := &s.conv.Plan
	if kept, ok := p.Fallback[p.Chosen]; ok {
		return &kept
	}
	res := p.Result
	fb, err := s.b.Planner.Fallback(ctx, res.Search, s.from().LatLng, p.To.LatLng,
		core.MissedDepartAt(p.Options[p.Chosen].Itinerary.Start), p.ArriveBy, res.Prefs)
	if err != nil {
		s.b.log().WarnContext(ctx, "fallback", "user", s.user.TelegramID, "err", err)
		return nil
	}
	if p.Fallback == nil {
		p.Fallback = map[int]core.FallbackResult{}
	}
	p.Fallback[p.Chosen] = fb
	return &fb
}

// routeButton sets an alert for the chosen route (UC02), or goes back to the
// options.
func (s *session) routeButton(ctx context.Context, key string) (bool, error) {
	switch key {
	case cbAlert:
		return true, s.setAlert(ctx)
	case cbBack:
		return true, s.showOptions(ctx, s.conv.PromptID)
	default:
		return false, nil
	}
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
