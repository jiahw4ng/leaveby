package core

import (
	"errors"
	"time"
)

var (
	// ErrArrivalPassed means the arrival time is not in the future (UC01 6a).
	ErrArrivalPassed = errors.New("arrival time has passed")
	// ErrBeyondHorizon means the arrival is not today or tomorrow.
	ErrBeyondHorizon = errors.New("arrival must be today or tomorrow")
)

// CheckHorizon is itinerary filter 1: the arrival must be in the future and
// fall today or tomorrow, in SGT. It runs before any routing call, because
// OneMap answers far-future dates with today's timetable.
func CheckHorizon(now, arriveBy time.Time) error {
	if !arriveBy.After(now) {
		return ErrArrivalPassed
	}
	loc := now.Location()
	y, m, d := now.Date()
	dayAfterTomorrow := time.Date(y, m, d+2, 0, 0, 0, 0, loc)
	if !arriveBy.In(loc).Before(dayAfterTomorrow) {
		return ErrBeyondHorizon
	}
	return nil
}

// PassesFilters applies itinerary filters 2-4: walk-only routes, maximum
// walking distance and mode filters. OneMap enforces none of them reliably.
func PassesFilters(it Itinerary, p Prefs) bool {
	maxWalk := float64(p.MaxWalkM)
	hasTransit := false
	for _, l := range it.Legs {
		if !l.Transit {
			continue
		}
		hasTransit = true
		if !modeAllowed(l.Mode, p) {
			return false // filter 4
		}
	}
	if !hasTransit && it.WalkDistance > maxWalk {
		return false // filter 2: long walk-only route, e.g. after the last train
	}
	return it.WalkDistance <= maxWalk // filter 3
}

// PassesModeFilter applies filter 4 alone.
func PassesModeFilter(it Itinerary, p Prefs) bool {
	for _, l := range it.Legs {
		if l.Transit && !modeAllowed(l.Mode, p) {
			return false
		}
	}
	return true
}

func modeAllowed(legMode string, p Prefs) bool {
	switch legMode {
	case LegBus:
		return p.BusOn
	case LegSubway:
		return p.MRTOn
	case LegTram:
		return p.LRTOn
	default:
		// Unknown transit modes (ferry, cable car) are not bus, MRT or LRT.
		return false
	}
}
