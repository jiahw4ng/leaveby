package bot

import (
	"fmt"
	"strings"
	"time"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
)

// What the bot and the PlanRecurring job say about recurring trips (UC11).

const (
	textRecurringNone     = "You have no recurring trips. Add one, and I'll plan it and alert you on the days you choose."
	textRecurringList     = "Your recurring trips. Tap a number to see or delete one."
	textRecurringGone     = "That recurring trip was deleted."
	textRecurringDeleted  = "Recurring trip deleted."
	textRecurringNotSaved = "OK, not saved."
	textNoDays            = "Pick at least one day."
	textOnlyRecurring     = "You have no ad-hoc trips scheduled. Go back to see your recurring trips."
)

var dayNames = [core.DaysPerWeek]string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}

// daysText lists days: "Mon, Wed, Fri".
func daysText(days core.Days) string {
	if days == core.EveryDay {
		return "Every day"
	}
	return strings.Join(lo.Filter(dayNames[:], func(_ string, i int) bool { return days.Has(i) }), ", ")
}

func minuteText(minute int) string {
	return fmt.Sprintf("%02d:%02d", minute/minsPerHour, minute%minsPerHour)
}

func weeklyText(w core.Weekly) string { return daysText(w.Days) + " " + minuteText(w.Minute) }

// dateText is "Mon 5 Jan".
func dateText(t time.Time) string { return t.In(clock.SGT).Format("Mon 2 Jan") }

// homeOrName is "Home" for home, or the place's name.
func homeOrName(p core.Place, home *core.Place) string {
	if home != nil && p.LatLng == home.LatLng {
		return homeLabel
	}
	return placeName(p)
}

func recurringListText(all []RecurringTrip, home *core.Place) string {
	if len(all) == 0 {
		return textRecurringNone
	}
	out := textRecurringList
	for i, r := range all {
		out += fmt.Sprintf("\n\n%s %s", keycap(i+1), recurringBlock(r, home))
	}
	return out
}

// recurringBlock is a recurring trip's days, time, start and destination.
func recurringBlock(r RecurringTrip, home *core.Place) string {
	return fmt.Sprintf("<b>%s</b>\n<b>Start:</b> %s\n<b>Dest:</b> %s",
		weeklyText(r.Weekly), homeOrName(r.From, home), homeOrName(r.To, home))
}

// recurringText is one recurring trip, with its next trip: t if it is planned.
func recurringText(r RecurringTrip, t *Trip, u User, now time.Time) string {
	out := "🔁 " + recurringBlock(r, u.Home) + "\n\n"
	if t != nil {
		return out + fmt.Sprintf("Next trip: %s, leave by <b>%s</b>\n%s\n🔔 Alert at <b>%s</b>",
			dayPhrase(t.ArriveBy, now), hhmm(t.Plan.LatestDeparture), keyRides(t.Plan.RouteKey), hhmm(t.AlertAt))
	}
	at := r.Next.Add(-core.PlanAhead(u.Lead()))
	return out + fmt.Sprintf("Next trip: %s\nI'll plan it at %s, %s.", dayPhrase(r.Next, now), hhmm(at), dayPhrase(at, now))
}

func deleteRecurringText(r RecurringTrip, t *Trip, home *core.Place) string {
	out := "Delete this recurring trip?\n\n" + recurringBlock(r, home)
	if t != nil {
		out += fmt.Sprintf("\n\nThis also cancels its trip %s, and that trip's alert.", "on "+dateText(t.ArriveBy))
	}
	return out
}

func askDaysText(from core.Place, plan planData, w core.Weekly) string {
	return tripEndsText(from, plan) + "\n\nArrive by <b>" + minuteText(w.Minute) + "</b>. On which days?"
}

func confirmRecurringText(r RecurringTrip, plan planData, u User, now time.Time) string {
	return fmt.Sprintf("Save this recurring trip?\n\n%s\n\n🔁 <b>%s</b>, arriving by <b>%s</b>\n\n"+
		"On each of these days I'll take the route that leaves latest, and alert you %d min before you need to leave. %s",
		tripEndsText(r.From, plan), daysText(r.Weekly.Days), minuteText(r.Weekly.Minute), u.LeadMin, firstTripText(r, now))
}

func recurringSavedText(r RecurringTrip, now time.Time) string {
	return "🔁 Recurring trip saved. " + firstTripText(r, now)
}

// firstTripText says when a new recurring trip starts, and what to do about
// an earlier arrival today that is too close to plan ahead.
func firstTripText(r RecurringTrip, now time.Time) string {
	out := "The first trip is " + dayPhrase(r.Next, now) + "."
	if today := r.Weekly.Next(now); today.Before(r.Next) {
		out += " For the one " + dayPhrase(today, now) + ", plan an ad-hoc trip with /start."
	}
	return out
}

func tooManyRecurringText() string {
	return fmt.Sprintf("You already have %d recurring trips, the most I can keep. Delete one first.", MaxRecurringTrips)
}

// PlanFailure is why a recurring trip's trip could not be planned.
type PlanFailure string

const (
	PlanNoneOnTime   PlanFailure = "no route on time"
	PlanRoutingDown  PlanFailure = "routing down"
	PlanTooManyTrips PlanFailure = "too many trips"
	PlanSamePlace    PlanFailure = "same place"
)

// RecurringFailedMessage says that r's trip for r.Next was not planned, and
// when the one after is.
func RecurringFailedMessage(r RecurringTrip, why PlanFailure, next, now time.Time) Message {
	reason := map[PlanFailure]string{
		PlanNoneOnTime:   "No public transport arrives on time.",
		PlanRoutingDown:  "I couldn't reach the routing service. You can still try an ad-hoc trip with /start.",
		PlanTooManyTrips: fmt.Sprintf("You already have %d scheduled trips, the most I can keep.", MaxScheduledTrips),
		PlanSamePlace:    "It starts and ends at the same place.",
	}[why]
	return Message{Text: fmt.Sprintf("⚠️ <b>I couldn't plan your recurring trip %s</b>\nfrom <b>%s</b> to <b>%s</b> by %s.\n\n%s\n\nI'll try again for the next one, %s. To change your recurring trips, go to /start › Manage trips.",
		dayPhrase(r.Next, now), placeName(r.From), placeName(r.To), hhmm(r.Next), reason, dayPhrase(next, now))}
}

// RecurringRelaxedMessage says that t, a recurring trip's, was planned outside
// the user's preferences, since nothing within them arrives on time.
func RecurringRelaxedMessage(t Trip, now time.Time) Message {
	return Message{Text: fmt.Sprintf("ℹ️ Your recurring trip to %s by %s %s uses a route outside your /prefs (modes or walking distance), as nothing else arrives on time:\n%s\nLeave by <b>%s</b>",
		destFromStart(t), hhmm(t.ArriveBy), dayPhrase(t.ArriveBy, now), keyRides(t.Plan.RouteKey), hhmm(t.Plan.LatestDeparture))}
}
