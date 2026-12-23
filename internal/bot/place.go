package bot

import (
	"context"
	"strconv"
	"strings"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// maxCandidates is the most places UC07 offers as buttons (2b). If there are
// more, it offers the best ones and invites more detail (2c).
const maxCandidates = 5

// startHome asks a user without a home for it (UC08): /start.
func (s *session) startHome(ctx context.Context) error {
	s.conv = Conversation{Flow: flowHome}
	return s.askPlace(ctx, placeHome)
}

// placeBehaviour is stepPlace: it waits for a place as text or a location.
func placeBehaviour() stepBehaviour {
	return stepBehaviour{view: placeView, onButton: (*session).placeButton, onInput: (*session).placeInput}
}

// placePickBehaviour is stepPlacePick: up to 5 candidates as buttons. A
// place typed instead replaces them.
func placePickBehaviour() stepBehaviour {
	return stepBehaviour{view: candidatesView, onButton: (*session).pickButton, onInput: (*session).placeInput}
}

// placeConfirmBehaviour is stepPlaceConfirm: one place, Yes or No. A place
// typed instead replaces it.
func placeConfirmBehaviour() stepBehaviour {
	return stepBehaviour{
		view: func(s *session) Message {
			return Message{
				Text:    confirmPlaceText(s.conv.Place, s.user.Home),
				Buttons: yesNo(),
			}
		},
		onButton: (*session).confirmButton,
		onInput:  (*session).placeInput,
	}
}

// askPlace asks for a place as text or a location (UC07 1).
func (s *session) askPlace(ctx context.Context, purpose string) error {
	s.conv.Place = placeData{For: purpose}
	return s.showNextStep(ctx, stepPlace)
}

// changePlace asks for a new start or destination for a plan already
// searched, from the route options.
func (s *session) changePlace(ctx context.Context, purpose string) error {
	s.dropPrompt(ctx)
	s.conv.Place = placeData{For: purpose, Change: true}
	return s.showNextStep(ctx, stepPlace)
}

// placeView asks for the place, by what it is for.
func placeView(s *session) Message {
	place, plan := s.conv.Place, s.conv.Plan
	switch {
	case place.Retry:
		return Message{Text: textTryAgain}
	case place.For == placeHome:
		return Message{Text: askHomeText(s.user.Home)}
	case place.For == placeSave:
		return Message{Text: lo.Ternary(place.SavedID == 0, textAskSave, askMoveText(place.Label))}
	case place.For == placeStart && place.Change:
		m := Message{Text: changeStartText(s.from(), plan.From == nil)}
		if plan.From != nil {
			m.Buttons = [][]Button{{{Text: "🏠 Start from home", Data: cbStartHome}}}
		}
		return m
	case place.For == placeStart:
		return Message{Text: textAskStart}
	case place.Change: // placeDest, as below
		return Message{Text: changeDestText(*plan.To)}
	case plan.From != nil:
		return Message{Text: askDestText(*plan.From, false)}
	default:
		return Message{
			Text:    askDestText(*s.user.Home, true),
			Buttons: [][]Button{{{Text: "Start somewhere else", Data: cbStartElse}}},
		}
	}
}

// placeButton handles "Start somewhere else" on the destination prompt
// (UC01 1b), and "Start from home" when changing the start.
func (s *session) placeButton(ctx context.Context, key, _ string) (bool, error) {
	place := s.conv.Place
	switch {
	case key == cbStartElse && place.For == placeDest && !place.Change:
		s.dropPrompt(ctx)
		return true, s.askPlace(ctx, placeStart)
	case key == cbStartHome && place.For == placeStart && place.Change:
		if err := s.answer(ctx, textFromHome); err != nil {
			return true, err
		}
		s.conv.Plan.From = nil
		return true, s.replan(ctx)
	default:
		return false, nil
	}
}

// placeInput looks up text or a shared location (UC07 2). The new place
// replaces any candidates or confirmation on show.
func (s *session) placeInput(ctx context.Context, text string, loc *core.LatLng) error {
	s.dropPrompt(ctx)
	if loc != nil {
		return s.resolveLocation(ctx, *loc)
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return s.sayWithoutButtons(ctx, Message{Text: textSendPlace})
	}
	m, err := core.FindPlaces(ctx, s.b.Places, s.b.Stations, text)
	if err != nil {
		s.b.log().WarnContext(ctx, "place search", "user", s.user.TelegramID, "err", err)
		return s.sayWithoutButtons(ctx, Message{Text: textSearchDown})
	}
	cands := m.Candidates
	switch {
	case len(cands) == 0:
		return s.sayWithoutButtons(ctx, Message{Text: noMatchText(text)}) // 2a
	case m.Exact || len(cands) == 1 && !m.More:
		return s.confirmPlace(ctx, cands[0]) // 3
	case len(cands) > maxCandidates || m.More:
		return s.offerCandidates(ctx, cands[:min(len(cands), maxCandidates)], true) // 2c
	default:
		return s.offerCandidates(ctx, cands, false) // 2b
	}
}

// resolveLocation keeps the shared coordinates and names them with the
// nearest address (UC07 2d).
func (s *session) resolveLocation(ctx context.Context, ll core.LatLng) error {
	p, ok, err := s.b.Places.Reverse(ctx, ll)
	if err != nil {
		s.b.log().WarnContext(ctx, "reverse geocode", "user", s.user.TelegramID, "err", err)
	}
	if err != nil || !ok {
		p = core.Place{Name: "Shared location"}
	}
	p.LatLng = ll
	return s.confirmPlace(ctx, p)
}

// confirmPlace shows one place and asks whether it is right (UC07 3). For a
// user who has a home, it also asks whether to replace it (UC08 4).
func (s *session) confirmPlace(ctx context.Context, p core.Place) error {
	s.conv.Place.Candidates = nil
	s.conv.Place.Pending = &p
	return s.showNextStep(ctx, stepPlaceConfirm)
}

func (s *session) confirmButton(ctx context.Context, key, _ string) (bool, error) {
	p := s.conv.Place.Pending
	if p == nil {
		return false, nil
	}
	switch key {
	case cbYes:
		if err := s.answer(ctx, chosenPlaceText(*p)); err != nil {
			return true, err
		}
		return true, s.placeResolved(ctx, *p)
	case cbNo:
		if err := s.answer(ctx, rejectedPlaceText(s.conv.Place.For, *p)); err != nil {
			return true, err
		}
		return true, s.retryPlace(ctx)
	default:
		return false, nil
	}
}

// offerCandidates shows up to 5 places as buttons (UC07 2b). more says that
// others matched too (2c).
func (s *session) offerCandidates(ctx context.Context, cands []core.Place, more bool) error {
	s.conv.Place.Candidates = cands
	s.conv.Place.More = more
	s.conv.Place.Pending = nil
	return s.showNextStep(ctx, stepPlacePick)
}

func candidatesView(s *session) Message {
	place := s.conv.Place
	rows := numberRows(len(place.Candidates), func(i int) string { return cbPick + ":" + strconv.Itoa(i) })
	rows = append(rows, []Button{{Text: "None of these", Data: cbPick + ":" + cbPickNone}})
	return Message{Text: candidatesText(place.For, place.Candidates, place.More), Buttons: rows}
}

func (s *session) pickButton(ctx context.Context, key, value string) (bool, error) {
	if key != cbPick {
		return false, nil
	}
	if value == cbPickNone {
		if err := s.answer(ctx, textNoneOfThese); err != nil {
			return true, err
		}
		return true, s.retryPlace(ctx)
	}
	cands := s.conv.Place.Candidates
	i, err := strconv.Atoi(value)
	if err != nil || i < 0 || i >= len(cands) {
		return false, nil
	}
	p := cands[i]
	if err := s.answer(ctx, chosenPlaceText(p)); err != nil {
		return true, err
	}
	if s.conv.Place.For == placeHome && s.user.Home != nil {
		return true, s.confirmPlace(ctx, p) // UC08 4: replace the current home?
	}
	return true, s.placeResolved(ctx, p)
}

// retryPlace asks for another place (UC07 2b2a, 4a).
func (s *session) retryPlace(ctx context.Context) error {
	s.conv.Place.Candidates = nil
	s.conv.Place.Pending = nil
	s.conv.Place.Retry = true
	return s.showNextStep(ctx, stepPlace)
}

// placeResolved records the place and moves the flow on (UC07 5).
func (s *session) placeResolved(ctx context.Context, p core.Place) error {
	switch s.conv.Place.For {
	case placeHome:
		s.user.Home = &p
		if err := s.saveUser(ctx); err != nil {
			return err
		}
		if s.conv.Flow == flowPlaces {
			return s.showPlace(ctx, 0, homeSetText(p, true))
		}
		planning := s.conv.Flow == flowPlan
		if err := s.sayWithoutButtons(ctx, Message{Text: homeSetText(p, planning)}); err != nil {
			return err
		}
		if planning {
			return s.askPlace(ctx, placeDest) // UC01 1a: resume from step 2
		}
		s.end()
		return nil
	case placeStart:
		s.conv.Plan.From = &p
		if s.conv.Place.Change {
			return s.replan(ctx)
		}
		return s.askPlace(ctx, placeDest)
	case placeSave:
		if s.conv.Place.SavedID != 0 {
			return s.movePlace(ctx, p)
		}
		s.conv.Place.Pending = &p
		return s.showNextStep(ctx, stepPlaceLabel)
	default: // placeDest
		s.conv.Plan.To = &p
		if s.conv.Place.Change {
			return s.replan(ctx)
		}
		return s.askDay(ctx)
	}
}

// numbersPerRow is how many numbered buttons fit side by side on a phone.
const numbersPerRow = 5

// numberRows are buttons "1" to "n" for a list numbered in the message, the
// button of item i carrying data(i). Telegram cuts long button text in the
// middle, so names and times go in the message.
func numberRows(n int, data func(i int) string) [][]Button {
	return lo.Chunk(lo.Times(n, func(i int) Button { return Button{Text: strconv.Itoa(i + 1), Data: data(i)} }), numbersPerRow)
}

func yesNo() [][]Button {
	return [][]Button{{{Text: "Yes", Data: cbYes}, {Text: "No", Data: cbNo}}}
}
