package bot

import (
	"context"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// stepBehaviour is everything that differs between steps. Shared code
// (dispatching taps and typed input, showing a step) looks the step up with
// behaviourOf and calls these fields, so one entry describes one step.
type stepBehaviour struct {
	// view is the step's message, built from the session alone: whatever it
	// needs is found before the step is shown. Every step has one.
	view func(*session) Message
	// onButton handles a tap on the step's message, whose callback data is
	// key:value. It returns false for data that is not one of the step's
	// buttons, which is then refused as expired. nil means the step has no
	// buttons, and must have onInput.
	onButton func(s *session, ctx context.Context, key, value string) (handled bool, err error)
	// onInput handles typed text, or a shared location if loc is not nil.
	// nil means the step is answered by its buttons only, and the user is
	// told so.
	onInput func(s *session, ctx context.Context, text string, loc *core.LatLng) error
}

// behaviourOf returns a step's behaviour, built by a function in the file of
// the step's flow. It is a switch and not a package-level map because the
// handlers show other steps, which would make the map's initialisation
// circular.
//
// An unknown step, such as one saved by an older version, gets an empty
// behaviour: its buttons have expired and it takes no input.
func behaviourOf(step string) stepBehaviour {
	switch step {
	case stepMenu:
		return menuBehaviour()
	case stepMenuPlan:
		return menuPlanBehaviour()
	case stepMenuTrips:
		return menuTripsBehaviour()
	case stepPlaceChoose:
		return placeChooseBehaviour()
	case stepPlaceSimilar:
		return placeSimilarBehaviour()
	case stepPlaceSave:
		return placeSaveBehaviour()
	case stepPlace:
		return placeBehaviour()
	case stepPlacePick:
		return placePickBehaviour()
	case stepPlaceConfirm:
		return placeConfirmBehaviour()
	case stepPlaces:
		return placesBehaviour()
	case stepSavedPlace:
		return savedPlaceBehaviour()
	case stepPlaceLabel:
		return placeLabelBehaviour()
	case stepDay:
		return dayBehaviour()
	case stepHour:
		return hourBehaviour()
	case stepMinute:
		return minuteBehaviour()
	case stepRelax:
		return relaxBehaviour()
	case stepOptions:
		return optionsBehaviour()
	case stepRoute:
		return routeBehaviour()
	case stepAlertConfirm:
		return alertConfirmBehaviour()
	case stepRecurring:
		return recurringBehaviour()
	case stepRecurringOpen:
		return recurringOpenBehaviour()
	case stepRecurringDelete:
		return recurringDeleteBehaviour()
	case stepDays:
		return daysBehaviour()
	case stepRecurringConfirm:
		return recurringConfirmBehaviour()
	case stepPrefs:
		return prefsBehaviour()
	case stepPrefsPick:
		return prefsPickBehaviour()
	default:
		return stepBehaviour{}
	}
}

// showNextStep moves the conversation to step and says its message, as say does.
// showNextStep and redoStep are the only ways to change step, so the step always
// matches the message the user sees.
func (s *session) showNextStep(ctx context.Context, newStep string) error {
	s.conv.Step = newStep
	m := behaviourOf(newStep).view(s)
	if m.Buttons == nil {
		return s.sayWithoutButtons(ctx, m)
	}
	return s.prompt(ctx, m)
}

// redoStep moves the conversation to step and turns message id into its
// message, as replace does, under an optional note.
func (s *session) redoStep(ctx context.Context, id int, newStep, note string) error {
	s.conv.Step = newStep
	m := behaviourOf(newStep).view(s)
	if note != "" {
		m.Text = note + "\n\n" + m.Text
	}
	return s.replace(ctx, id, m)
}
