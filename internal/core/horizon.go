package core

import (
	"errors"
	"time"
)

var (
	// ErrArrivalPassed means the arrival time is not in the future. The time
	// picker can let this through because the clock moves while the user
	// picks (UC01 6a).
	ErrArrivalPassed = errors.New("arrival time has passed")
	// ErrBeyondHorizon means the arrival is not today or tomorrow.
	ErrBeyondHorizon = errors.New("arrival must be today or tomorrow")
)

// horizonDays is how many days ahead an arrival may be: today and tomorrow.
const horizonDays = 2

// CheckHorizon is itinerary filter 1, applied before any routing call: the
// arrival must be in the future and fall today or tomorrow in now's zone.
//
// The design keeps planning to today and tomorrow (US1). Routers do accept
// later dates (Google up to 100 days ahead), but OneMap answered those with
// today's timetable, and timetables far ahead are least reliable.
func CheckHorizon(now, arriveBy time.Time) error {
	if !arriveBy.After(now) {
		return ErrArrivalPassed
	}
	if !arriveBy.Before(startOfDay(now, horizonDays)) {
		return ErrBeyondHorizon
	}
	return nil
}

// startOfDay returns midnight at the start of the day `days` after t's day,
// in t's zone.
func startOfDay(t time.Time, days int) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d+days, 0, 0, 0, 0, t.Location())
}
