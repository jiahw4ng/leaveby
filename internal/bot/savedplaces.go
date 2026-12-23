package bot

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/rivo/uniseg"
	"github.com/samber/lo"
	lop "github.com/samber/lo/parallel"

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

// placesPage is what stepPlaces, stepSavedPlace and stepPlaceChoose show,
// found before they are shown.
type placesPage struct {
	saved []core.SavedPlace // stepPlaces: all but home; stepPlaceChoose: home too
	open  core.SavedPlace   // stepSavedPlace: the one; home has no ID
	note  string            // said first; empty for none
}

// placesBehaviour is stepPlaces: a button for home and each saved place, and
// one to add another (UC10 2).
func placesBehaviour() stepBehaviour {
	return stepBehaviour{view: placesView, onButton: (*session).placesButton}
}

// savedPlaceBehaviour is stepSavedPlace: home or one saved place, with buttons
// to edit it (UC10 4).
func savedPlaceBehaviour() stepBehaviour {
	return stepBehaviour{view: savedPlaceView, onButton: (*session).savedPlaceButton}
}

// placeLabelBehaviour is stepPlaceLabel: it waits for the label of a place
// being saved, or a new one for a saved place.
func placeLabelBehaviour() stepBehaviour {
	return stepBehaviour{
		view:    func(s *session) Message { return Message{Text: askLabelText(s.conv.Place)} },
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
	s.conv = Conversation{Flow: flowPlaces, Menu: s.conv.Menu}
	s.places = placesPage{saved: saved, note: note}
	return s.showPage(ctx, stepPlaces)
}

// showPlace opens the saved place id, or home if it is 0. A place deleted
// since its button was shown gets the list instead.
func (s *session) showPlace(ctx context.Context, id int64, note string) error {
	open := core.SavedPlace{Label: homeLabel}
	if id == 0 {
		open.Place = *s.user.Home
	} else {
		saved, err := s.b.Store.SavedPlaces(ctx, s.user.TelegramID)
		if err != nil {
			return err
		}
		var ok bool
		if open, ok = lo.Find(saved, func(p core.SavedPlace) bool { return p.ID == id }); !ok {
			return s.placeGone(ctx)
		}
	}
	s.conv = Conversation{Flow: flowPlaces, Menu: s.conv.Menu, Place: placeData{SavedID: id, Label: open.Label}}
	s.places = placesPage{open: open, note: note}
	return s.showPage(ctx, stepSavedPlace)
}

// showPage shows step in the tapped message, over anything already said in
// this tap, or in a new message for typed input.
func (s *session) showPage(ctx context.Context, step string) error {
	if s.tap.id != 0 {
		return s.redoStep(ctx, s.tap.id, step, "")
	}
	return s.showNextStep(ctx, step)
}

func (s *session) placeGone(ctx context.Context) error { return s.showPlaces(ctx, textPlaceGone) }

// savedPlaceRow is the button for home or a saved place.
func savedPlaceRow(p core.SavedPlace) []Button {
	return []Button{{Text: savedIcon(p) + " " + p.Label, Data: cbPlace + ":" + strconv.FormatInt(p.ID, 10)}}
}

func placesView(s *session) Message {
	home := savedPlaceRow(core.SavedPlace{Label: homeLabel})
	if s.user.Home == nil {
		home[0].Text = "🏠 Set home"
	}
	rows := [][]Button{home}
	for _, p := range s.places.saved {
		rows = append(rows, savedPlaceRow(p))
	}
	rows = append(rows, []Button{{Text: "➕ Add place", Data: cbPlaceAdd}})
	return Message{Text: under(s.places.note, textPlaces), Buttons: s.withMenuBack(rows)}
}

func (s *session) placesButton(ctx context.Context, key, value string) (bool, error) {
	switch key {
	case cbBack:
		return s.backToMenu(ctx)
	case cbPlace:
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return false, nil
		}
		if id == 0 && s.user.Home == nil {
			return true, s.askPlace(ctx, placeHome)
		}
		return true, s.showPlace(ctx, id, "")
	case cbPlaceAdd:
		saved, err := s.b.Store.SavedPlaces(ctx, s.user.TelegramID)
		if err != nil {
			return true, err
		}
		if len(saved) >= MaxSavedPlaces {
			return true, s.showPlaces(ctx, tooManyPlacesText())
		}
		return true, s.askPlace(ctx, placeSave)
	default:
		return false, nil
	}
}

// savedPlaceView shows the open place. Home has no label to edit and cannot
// be deleted, since trips need a start.
func savedPlaceView(s *session) Message {
	move := []Button{{Text: "📍 Edit location", Data: cbPlaceMove}}
	back := []Button{{Text: "⬅ Back", Data: cbBack}}
	rows := [][]Button{move, back}
	if s.places.open.ID != 0 {
		rows = [][]Button{
			{{Text: "✏️ Edit label", Data: cbPlaceLabel}},
			move,
			{{Text: "🗑 Delete", Data: cbPlaceDelete}},
			back,
		}
	}
	return Message{Text: savedPlaceText(s.places.open, s.places.note), Buttons: rows}
}

func (s *session) savedPlaceButton(ctx context.Context, key, _ string) (bool, error) {
	open := s.conv.Place
	isHome := open.SavedID == 0
	switch {
	case key == cbBack:
		return true, s.showPlaces(ctx, "")
	case key == cbPlaceMove && isHome:
		return true, s.askPlace(ctx, placeHome)
	case key == cbPlaceMove:
		s.conv.Place = placeData{For: placeSave, SavedID: open.SavedID, Label: open.Label}
		return true, s.showNextStep(ctx, stepPlace)
	case key == cbPlaceLabel && !isHome:
		return true, s.showNextStep(ctx, stepPlaceLabel)
	case key == cbPlaceDelete && !isHome:
		return true, s.deletePlace(ctx, open.SavedID, open.Label)
	default:
		return false, nil
	}
}

// deletePlace deletes a saved place and goes back to the list, unless a trip
// still uses it.
func (s *session) deletePlace(ctx context.Context, id int64, label string) error {
	inUse, err := s.b.Store.DeletePlace(ctx, s.user.TelegramID, id, s.now())
	if err != nil {
		return err
	}
	if inUse.Any() {
		return s.showPlace(ctx, id, placeInUseText(label, inUse, s.now()))
	}
	return s.showPlaces(ctx, "Deleted <b>"+esc(label)+"</b>.")
}

// movePlace makes p the location of the place being edited: home, or a saved
// place. Trips from or to it that are still to leave follow, planned again.
// If one of them cannot be, nothing changes, so no trip is ever left with a
// route from or to somewhere else.
func (s *session) movePlace(ctx context.Context, p core.Place) error {
	old, ok, err := s.editedPlace(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return s.placeGone(ctx)
	}
	p.SavedID = old.ID
	use, err := s.b.Store.PlaceUse(ctx, s.user.TelegramID, old.ID, s.now())
	if err != nil {
		return err
	}
	// Recurring trips follow by themselves, unless they would go nowhere.
	if r, ok := lo.Find(use.Series, func(r RecurringTrip) bool {
		from, to := movedEnds(r.From, r.To, old.Place, p)
		return core.SamePlace(from, to)
	}); ok {
		return s.showPlace(ctx, old.ID, recurringBlocksMoveText(old.Label, r))
	}
	trips := lo.Filter(use.Trips, func(t Trip, _ int) bool { return s.toCome(t) })
	if len(trips) > 0 {
		if err := s.sayWithoutButtons(ctx, Message{Text: textReplanning}); err != nil {
			return err
		}
		if err := s.flush(ctx); err != nil { // show it while the searches run
			return err
		}
		replanned, refusal := s.replanTrips(ctx, trips, old, p)
		if refusal != "" {
			return s.showPlace(ctx, old.ID, refusal)
		}
		trips = replanned
	}
	ok, err = s.b.Store.MovePlace(ctx, s.user.TelegramID, old.ID, p, trips)
	if err != nil {
		return err
	}
	if !ok {
		return s.placeGone(ctx)
	}
	if old.ID == 0 {
		s.user.Home = &p
	}
	return s.showPlace(ctx, old.ID, movedPlaceText(old.Label, trips, s.now()))
}

// editedPlace is home or the saved place being edited, as it is now.
func (s *session) editedPlace(ctx context.Context) (core.SavedPlace, bool, error) {
	places, err := s.homeAndSaved(ctx)
	if err != nil {
		return core.SavedPlace{}, false, err
	}
	p, ok := lo.Find(places, func(p core.SavedPlace) bool { return p.ID == s.conv.Place.SavedID })
	return p, ok, nil
}

// replanTrips plans trips again with old moved to p, all at once, since each
// takes several requests. refusal is what to tell the user if one cannot be
// planned, and is otherwise empty.
func (s *session) replanTrips(ctx context.Context, trips []Trip, old core.SavedPlace, p core.Place) (replanned []Trip, refusal string) {
	type result struct {
		trip Trip
		ok   bool
		err  error
	}
	results := lop.Map(trips, func(t Trip, _ int) result {
		t.From, t.To = movedEnds(t.From, t.To, old.Place, p)
		if core.SamePlace(t.From, t.To) {
			return result{}
		}
		plan, kind, err := s.b.Planner.PlanTrip(ctx, t.From.LatLng, t.To.LatLng, t.ArriveBy, t.Plan.RouteKey, s.user.Prefs)
		t.Plan, t.AlertAt = plan, plan.LatestDeparture.Add(-s.user.Lead())
		return result{trip: t, ok: kind != core.PlanNoRoute, err: err}
	})
	for i, r := range results {
		switch {
		case errors.Is(r.err, core.ErrRoutingUnavailable):
			s.b.log().WarnContext(ctx, "replan trip", "user", s.user.TelegramID, "trip", trips[i].ID, "err", r.err)
			return nil, cannotReplanText(old.Label)
		case r.err != nil || !r.ok:
			return nil, placeNotMovedText(old.Label, trips[i], s.now())
		}
		replanned = append(replanned, r.trip)
	}
	return replanned, ""
}

// movedEnds is a trip's start and destination with the place old, which is one
// of them, moved to p.
func movedEnds(from, to, old, p core.Place) (core.Place, core.Place) {
	if from.LatLng == old.LatLng {
		return p, to
	}
	return from, p
}

// labelInput saves the pending place under the label typed, or gives it to
// the saved place being edited. A label that cannot be used gets the same
// question again.
func (s *session) labelInput(ctx context.Context, text string, _ *core.LatLng) error {
	place := s.conv.Place
	label := strings.Join(strings.Fields(text), " ")
	if label == "" || uniseg.GraphemeClusterCount(label) > maxLabel || utf8.RuneCountInString(label) > maxLabelRunes {
		return s.showNextStep(ctx, stepPlaceLabel)
	}
	var id int64
	err, found := ErrLabelTaken, true
	switch {
	case strings.EqualFold(label, homeLabel):
	case place.SavedID != 0:
		found, err = s.b.Store.RenamePlace(ctx, s.user.TelegramID, place.SavedID, label)
	default:
		id, err = s.b.Store.SavePlace(ctx, s.user.TelegramID, label, *place.Pending)
	}
	switch {
	case errors.Is(err, ErrLabelTaken):
		return s.sayWithoutButtons(ctx, Message{Text: labelTakenText(label) + "\n\n" + askLabelText(place)})
	case place.forTrip() && (err == nil || errors.Is(err, ErrTooManyPlaces)):
		p := *place.Pending
		p.SavedID = id
		note := placeSavedText(label)
		if err != nil {
			note, label = tooManyPlacesText(), ""
		}
		if err := s.sayWithoutButtons(ctx, Message{Text: note}); err != nil {
			return err
		}
		return s.usePlace(ctx, p, label) // saved or not, the trip goes on
	case errors.Is(err, ErrTooManyPlaces):
		return s.showPlaces(ctx, tooManyPlacesText())
	case err != nil:
		return err
	case !found:
		return s.placeGone(ctx)
	case place.SavedID != 0:
		return s.showPlace(ctx, place.SavedID, "Label changed.")
	default:
		return s.showPlaces(ctx, placeSavedText(label))
	}
}
