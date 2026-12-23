package core

import "time"

// Days is a set of days of the week, a bit each: 64 for Monday down to 1 for
// Sunday, so Monday and Thursday is 1001000.
type Days uint8

const (
	// DaysPerWeek is how many days Days has, numbered 0 for Monday to 6 for
	// Sunday.
	DaysPerWeek = 7
	// EveryDay is all of them.
	EveryDay Days = 1<<DaysPerWeek - 1
)

// Has reports whether day i is in d.
func (d Days) Has(i int) bool { return d&dayBit(i) != 0 }

// Toggle adds day i to d, or takes it out.
func (d Days) Toggle(i int) Days { return d ^ dayBit(i) }

func dayBit(i int) Days { return 1 << (DaysPerWeek - 1 - i) }

// Weekly is the arrival times of a recurring trip (UC11): at Minute minutes
// after midnight on each of Days.
type Weekly struct {
	Days   Days
	Minute int
}

// Next is the first arrival after t, in t's zone. It is zero if no day is set.
func (w Weekly) Next(t time.Time) time.Time {
	y, m, d := t.Date()
	for i := range DaysPerWeek + 1 { // today's may have passed, so to the same day next week
		at := time.Date(y, m, d+i, 0, w.Minute, 0, 0, t.Location())
		if monday0 := (int(at.Weekday()) + DaysPerWeek - 1) % DaysPerWeek; w.Days.Has(monday0) && at.After(t) {
			return at
		}
	}
	return time.Time{}
}

// PlanAhead is how long before its arrival a recurring trip is planned, for a
// user whose alerts go lead before the latest departure. It is late enough
// for that day's timetable, and leaves up to 2 hours for the trip itself.
func PlanAhead(lead time.Duration) time.Duration { return 2*time.Hour + lead }
