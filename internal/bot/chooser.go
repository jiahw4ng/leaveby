package bot

import (
	"context"
	"strconv"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// The chooser asks for the start or destination of a trip: home, a saved
// place, or another location looked up by UC07, which it then offers to save.

// placeChooseBehaviour is stepPlaceChoose: home and the saved places as
// buttons, and one for any other location. A place typed or shared here is
// looked up at once.
func placeChooseBehaviour() stepBehaviour {
	return stepBehaviour{view: chooseView, onButton: (*session).chooseButton, onInput: (*session).placeInput}
}

// placeSimilarBehaviour is stepPlaceSimilar: whether to use the saved place
// that the location found is at, Yes or No.
func placeSimilarBehaviour() stepBehaviour {
	return stepBehaviour{
		view: func(s *session) Message {
			return Message{Text: similarPlaceText(s.conv.Place.Similar.Label), Buttons: yesNo()}
		},
		onButton: (*session).similarButton,
	}
}

// placeSaveBehaviour is stepPlaceSave: whether to save the location found,
// Yes or No.
func placeSaveBehaviour() stepBehaviour {
	return stepBehaviour{
		view:     func(*session) Message { return Message{Text: textSaveThis, Buttons: yesNo()} },
		onButton: (*session).saveButton,
	}
}

// choosePlace asks for the start or destination, under an optional note.
// change is placeData.Change.
func (s *session) choosePlace(ctx context.Context, purpose string, change bool, note string) error {
	places, err := s.homeAndSaved(ctx)
	if err != nil {
		return err
	}
	s.conv.Place = placeData{For: purpose, Change: change}
	s.places = placesPage{saved: places, note: note}
	return s.showNextStep(ctx, stepPlaceChoose)
}

// chooseAgain shows the chooser again for the same end of the trip.
func (s *session) chooseAgain(ctx context.Context, note string) error {
	return s.choosePlace(ctx, s.conv.Place.For, s.conv.Place.Change, note)
}

// homeAndSaved are the user's places, home first. Home has no ID.
func (s *session) homeAndSaved(ctx context.Context) ([]core.SavedPlace, error) {
	saved, err := s.b.Store.SavedPlaces(ctx, s.user.TelegramID)
	if err != nil || s.user.Home == nil {
		return saved, err
	}
	return append([]core.SavedPlace{{Label: homeLabel, Place: *s.user.Home}}, saved...), nil
}

// chooseView leaves out the place at the other end of the trip.
func chooseView(s *session) Message {
	var rows [][]Button
	for _, p := range s.places.saved {
		if !s.isOtherEnd(p.Place) {
			rows = append(rows, savedPlaceRow(p))
		}
	}
	rows = append(rows, []Button{{Text: "Other location", Data: cbPlaceOther}})
	if s.canLeaveChooser() {
		rows = s.withMenuBack(rows)
	}
	return Message{Text: under(s.places.note, choosePlaceText(s.conv.Place, s.conv.Plan, s.from())), Buttons: rows}
}

// canLeaveChooser reports whether the chooser is the flow's first screen.
func (s *session) canLeaveChooser() bool {
	return s.conv.Place.For == placeStart && !s.conv.Place.Change
}

func (s *session) chooseButton(ctx context.Context, key, value string) (bool, error) {
	switch key {
	case cbBack:
		if !s.canLeaveChooser() {
			return false, nil
		}
		return s.backToMenu(ctx)
	case cbPlaceOther:
		return true, s.showNextStep(ctx, stepPlace)
	case cbPlace:
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return false, nil
		}
		places, err := s.homeAndSaved(ctx)
		if err != nil {
			return true, err
		}
		p, ok := lo.Find(places, func(p core.SavedPlace) bool { return p.ID == id })
		if !ok {
			return true, s.chooseAgain(ctx, textPlaceGone)
		}
		return true, s.usePlace(ctx, p.Place, p.Label)
	default:
		return false, nil
	}
}

// isOtherEnd reports whether p is where the trip already starts or ends: the
// destination when choosing the start, and the start otherwise.
func (s *session) isOtherEnd(p core.Place) bool {
	if s.conv.Place.For == placeStart {
		return s.conv.Plan.To != nil && core.SamePlace(p, *s.conv.Plan.To)
	}
	return core.SamePlace(p, s.from())
}

// placeFound takes a location that UC07 resolved. One at home or a saved
// place may be meant as that place; any other may be worth saving.
func (s *session) placeFound(ctx context.Context, p core.Place) error {
	if s.isOtherEnd(p) {
		return s.chooseAgain(ctx, textSameEnds)
	}
	places, err := s.homeAndSaved(ctx)
	if err != nil {
		return err
	}
	s.conv.Place.Pending = &p
	if similar, ok := lo.Find(places, func(o core.SavedPlace) bool { return core.SamePlace(o.Place, p) }); ok {
		s.conv.Place.Similar = &similar
		return s.showNextStep(ctx, stepPlaceSimilar)
	}
	return s.offerSave(ctx)
}

func (s *session) similarButton(ctx context.Context, key, _ string) (bool, error) {
	switch key {
	case cbYes:
		return true, s.usePlace(ctx, s.conv.Place.Similar.Place, s.conv.Place.Similar.Label)
	case cbNo:
		if err := s.answer(ctx, chosenPlaceText(*s.conv.Place.Pending)); err != nil {
			return true, err
		}
		return true, s.offerSave(ctx)
	default:
		return false, nil
	}
}

// offerSave asks whether to save the pending place, unless the user has no
// room for another.
func (s *session) offerSave(ctx context.Context) error {
	saved, err := s.b.Store.SavedPlaces(ctx, s.user.TelegramID)
	if err != nil {
		return err
	}
	if len(saved) >= MaxSavedPlaces {
		s.tap.msg = nil // the next question names the place, so do not say it twice
		return s.usePlace(ctx, *s.conv.Place.Pending, "")
	}
	return s.showNextStep(ctx, stepPlaceSave)
}

func (s *session) saveButton(ctx context.Context, key, _ string) (bool, error) {
	switch key {
	case cbYes:
		return true, s.showNextStep(ctx, stepPlaceLabel)
	case cbNo:
		return true, s.usePlace(ctx, *s.conv.Place.Pending, "")
	default:
		return false, nil
	}
}

// usePlace makes p, with its label if it has one, the start or destination and moves the flow on: from the
// start to the destination, then to the arrival time. A changed place
// searches again instead.
func (s *session) usePlace(ctx context.Context, p core.Place, label string) error {
	if s.isOtherEnd(p) {
		return s.chooseAgain(ctx, textSameEnds)
	}
	place := s.conv.Place
	if place.For == placeStart {
		s.conv.Plan.From, s.conv.Plan.FromLabel = &p, label
	} else {
		s.conv.Plan.To, s.conv.Plan.ToLabel = &p, label
	}
	switch {
	case place.Change:
		return s.replan(ctx)
	case place.For == placeStart:
		return s.choosePlace(ctx, placeDest, false, "")
	case s.conv.Flow == flowRecurring:
		return s.showNextStep(ctx, stepHour) // no day: it repeats
	default:
		return s.askDay(ctx)
	}
}
