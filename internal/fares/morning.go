package fares

import (
	"slices"
	"time"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
)

// preDiscountCents is the most the pre-peak discount takes off.
const preDiscountCents = 50

// timeOfDay is a wall-clock time in Singapore.
type timeOfDay struct{ hour, minute int }

// on returns the time of day on t's date.
func (d timeOfDay) on(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), d.hour, d.minute, 0, 0, clock.SGT)
}

// The schemes' tap-in windows: pre-peak before 7.45am; free rides before
// 7.30am, or from 9.00am to before 9.45am.
var (
	preDiscountUntil  = timeOfDay{7, 45}
	freeEarlyUntil    = timeOfDay{7, 30}
	freeLateFrom      = timeOfDay{9, 0}
	freeLateUntil     = timeOfDay{9, 45}
	freeRidesStartDay = time.Date(2025, 12, 27, 0, 0, 0, 0, clock.SGT) // no end date announced
)

// freeNELStations are the NEL stations whose tap-ins ride free: Kovan to
// Punggol Coast. Every Sengkang and Punggol LRT station counts too.
var freeNELStations = []string{"NE13", "NE14", "NE15", "NE16", "NE17", "NE18"}

// railDiscount is what the morning schemes take off the journey's first
// rail trip, charged on table t: its share of the fare, what it adds to the
// fare up to its end over the fare before it.
func (c *Calculator) railDiscount(rides []core.Leg, tenths []int, t table, fareType string) (cents int, approx bool) {
	first, end, found := firstRailTrip(rides)
	if !found {
		return 0, false
	}
	before, through := lo.Sum(tenths[:first]), lo.Sum(tenths[:end])
	tripFare := t.fare(fareType, through) - t.fare(fareType, before)
	return c.morningDiscount(rides[first], tripFare)
}

// firstRailTrip returns the index range [first, end) of the first run of
// train rides. Walks are already gone from rides, so a transfer that walks
// between lines stays in the run.
func firstRailTrip(rides []core.Leg) (first, end int, found bool) {
	first = slices.IndexFunc(rides, isRail)
	if first < 0 {
		return 0, 0, false
	}
	end = first + 1
	for end < len(rides) && isRail(rides[end]) {
		end++
	}
	return first, end, true
}

func isRail(l core.Leg) bool { return l.Mode == core.LegMRT || l.Mode == core.LegLRT }

// morningDiscount is what the morning schemes take off a rail trip whose
// first ride is tapIn and whose fare is tripFare. The tap-in is taken to be
// the train's departure: the user taps in a few minutes earlier, so a
// boarding just after a cut-off can still get the discount, which is not
// shown.
//
// approx is true when the discount assumes a working day in a year whose
// holidays are not out yet.
func (c *Calculator) morningDiscount(tapIn core.Leg, tripFare int) (cents int, approx bool) {
	t := tapIn.Start.In(clock.SGT)
	if !c.workingDay(t) {
		return 0, false
	}
	switch {
	case freeRideAt(tapIn, t):
		cents = tripFare
	case t.Before(preDiscountUntil.on(t)):
		cents = min(preDiscountCents, tripFare)
	}
	return cents, cents > 0 && t.Year() > c.holidaysUntil
}

// workingDay reports whether t falls on a weekday that is not a public
// holiday. Days in years holidays.csv does not cover count as working.
func (c *Calculator) workingDay(t time.Time) bool {
	weekend := t.Weekday() == time.Saturday || t.Weekday() == time.Sunday
	return !weekend && !c.holidays[t.Format(time.DateOnly)]
}

// freeRideAt reports whether a rail ride tapped in at t rides free.
func freeRideAt(ride core.Leg, t time.Time) bool {
	inWindow := t.Before(freeEarlyUntil.on(t)) || (!t.Before(freeLateFrom.on(t)) && t.Before(freeLateUntil.on(t)))
	return inWindow && !t.Before(freeRidesStartDay) && freeStation(ride)
}

// freeStation reports whether a rail ride boards at a station with free
// morning off-peak rides.
func freeStation(l core.Leg) bool {
	if l.Mode == core.LegLRT {
		return l.RouteShortName == "SK" || l.RouteShortName == "PG"
	}
	return slices.Contains(freeNELStations, l.From.Code)
}
