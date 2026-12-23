package bot

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/rivo/uniseg"
	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

const (
	// maxLabel is the most characters of a saved place's label, as the user
	// sees them: 👨‍👩‍👧 is one.
	maxLabel = 20
	// maxLabelRunes bounds what one seen character may be made of. Twenty of
	// the longest emoji fit.
	maxLabelRunes = 200
	// homeLabel is what home is called, so no saved place may be.
	homeLabel = "Home"
)

// placesPage is what stepPlaces shows, found before it is shown.
type placesPage struct {
	saved []core.SavedPlace
	note  string // said above the places; empty for none
}

// placesBehaviour is stepPlaces: home and the saved places, to change, add to
// or delete from (UC10).
func placesBehaviour() stepBehaviour {
	return stepBehaviour{view: placesView, onButton: (*session).placesButton}
}

// placeLabelBehaviour is stepPlaceLabel: it waits for the label to save a
// place under.
func placeLabelBehaviour() stepBehaviour {
	return stepBehaviour{
		view:    func(s *session) Message { return Message{Text: askLabelText(*s.conv.Place.Pending)} },
		onInput: (*session).labelInput,
	}
}

// startPlaces is /places (UC10), and /home, its older name.
func (s *session) startPlaces(ctx context.Context) error { return s.showPlaces(ctx, "") }

// showPlaces starts the flow over, at the places as they are now.
func (s *session) showPlaces(ctx context.Context, note string) error {
	saved, err := s.b.Store.SavedPlaces(ctx, s.user.TelegramID)
	if err != nil {
		return err
	}
	s.conv = Conversation{Flow: flowPlaces}
	s.places = placesPage{saved: saved, note: note}
	return s.showNextStep(ctx, stepPlaces)
}

func placesView(s *session) Message {
	rows := [][]Button{
		{{Text: lo.Ternary(s.user.Home == nil, "🏠 Set home", "🏠 Change home"), Data: cbPlaceHome}},
		{{Text: "➕ Add place", Data: cbPlaceAdd}},
	}
	for _, p := range s.places.saved {
		rows = append(rows, []Button{{Text: "🗑 " + p.Label, Data: cbPlaceDelete + ":" + strconv.FormatInt(p.ID, 10)}})
	}
	return Message{Text: placesText(s.user.Home, s.places), Buttons: rows}
}

func (s *session) placesButton(ctx context.Context, key, value string) (bool, error) {
	switch key {
	case cbPlaceHome:
		return true, s.startHome(ctx)
	case cbPlaceAdd:
		saved, err := s.b.Store.SavedPlaces(ctx, s.user.TelegramID)
		if err != nil {
			return true, err
		}
		if len(saved) >= MaxSavedPlaces {
			return true, s.showPlaces(ctx, tooManyPlacesText())
		}
		return true, s.askPlace(ctx, placeSave)
	case cbPlaceDelete:
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return false, nil
		}
		return true, s.deletePlace(ctx, id)
	default:
		return false, nil
	}
}

// deletePlace deletes a saved place, unless a trip still uses it, and shows
// the places again.
func (s *session) deletePlace(ctx context.Context, id int64) error {
	saved, err := s.b.Store.SavedPlaces(ctx, s.user.TelegramID)
	if err != nil {
		return err
	}
	p, ok := lo.Find(saved, func(p core.SavedPlace) bool { return p.ID == id })
	if !ok {
		s.tap.notice = textPlaceGone
		return s.showPlaces(ctx, "")
	}
	inUse, err := s.b.Store.DeletePlace(ctx, s.user.TelegramID, id, s.now())
	if err != nil {
		return err
	}
	if len(inUse) > 0 {
		return s.showPlaces(ctx, placeInUseText(p, inUse, s.now()))
	}
	s.tap.notice = "Deleted " + p.Label + "."
	return s.showPlaces(ctx, "")
}

// labelInput saves the pending place under the label typed. A label that
// cannot be used gets the same question again.
func (s *session) labelInput(ctx context.Context, text string, _ *core.LatLng) error {
	p := *s.conv.Place.Pending
	label := strings.Join(strings.Fields(text), " ")
	if label == "" || uniseg.GraphemeClusterCount(label) > maxLabel || utf8.RuneCountInString(label) > maxLabelRunes {
		return s.showNextStep(ctx, stepPlaceLabel)
	}
	err := ErrLabelTaken
	if !strings.EqualFold(label, homeLabel) {
		_, err = s.b.Store.SavePlace(ctx, s.user.TelegramID, label, p)
	}
	switch {
	case errors.Is(err, ErrLabelTaken):
		return s.sayWithoutButtons(ctx, Message{Text: labelTakenText(label) + "\n\n" + askLabelText(p)})
	case errors.Is(err, ErrTooManyPlaces):
		return s.showPlaces(ctx, tooManyPlacesText())
	case err != nil:
		return err
	}
	return s.showPlaces(ctx, placeSavedText(label))
}
