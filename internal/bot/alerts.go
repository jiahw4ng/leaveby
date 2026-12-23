package bot

import (
	"fmt"
	"strings"
	"time"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// The messages the RecheckTrip job sends about a scheduled trip (UC03). The
// alert is edited in place as rechecks move it, so it gives times, not
// "in 5 min", which would go stale between edits.

// AlertInfo is what the latest recheck found, for the alert.
type AlertInfo struct {
	// Live is true when the latest departure comes from the first bus's
	// live location; otherwise the times are the timetable's (UC03 *e).
	Live bool
	// Notes are train advisories naming a line on the route (UC03 *i).
	Notes []string
}

// AlertMessage is a trip's alert (UC03 2): when to leave, by which route,
// the first bus or train and whether its time is live.
func AlertMessage(t Trip, info AlertInfo, now time.Time) Message {
	p := t.Plan
	out := fmt.Sprintf("⏰ <b>Leave by %s</b>\nto reach %s by %s %s\n%s",
		hhmm(p.LatestDeparture), destFromStart(t), hhmm(t.ArriveBy), dayPhrase(t.ArriveBy, now), keyRides(p.RouteKey))
	if line := firstRideText(p); line != "" {
		out += "\n" + line + lo.Ternary(info.Live, " · 📡 live", " · 🗓 timetable")
	}
	if !p.SafeDeparture.IsZero() && p.SafeDeparture.After(now) {
		out += fmt.Sprintf("\nTo be safe, leave <b>%s</b>", hhmm(p.SafeDeparture))
	}
	return Message{Text: out + notesText(info.Notes)}
}

// EarlierMessage tells the user, with sound, that they must leave earlier
// than the alert said (UC03 *b2).
func EarlierMessage(t Trip, was time.Time) Message {
	return Message{Text: fmt.Sprintf("⚠️ <b>Leave earlier: by %s</b>, not %s\nto reach %s by %s. The first bus is coming sooner than planned.",
		hhmm(t.Plan.LatestDeparture), hhmm(was), destFromStart(t), hhmm(t.ArriveBy))}
}

// RerouteMessage gives the new route after the planned one broke (UC03
// *c2), leg by leg: it is a fresh search, so its run can be shown.
func RerouteMessage(t Trip, r core.RecheckResult, fromHome bool, now time.Time) Message {
	return Message{Text: fmt.Sprintf("🔀 <b>New route</b>: %s\n⏰ <b>Leave by %s</b> to reach %s by %s %s\n\n%s",
		breakText(r), hhmm(t.Plan.LatestDeparture), destFromStart(t), hhmm(t.ArriveBy), dayPhrase(t.ArriveBy, now),
		legsText(r.Itinerary, t.From, t.To, fromHome))}
}

// FallbackMessage says nothing arrives on time any more, with the next
// option and ride-hailing (UC03 *d1, UC04). It is the trip's last message.
func FallbackMessage(t Trip, r core.RecheckResult) Message {
	out := fmt.Sprintf("❗ <b>No public transport gets you to %s from %s by %s now</b>: %s\n\n",
		placeName(t.To), placeName(t.From), hhmm(t.ArriveBy), breakText(r))
	fb := r.Fallback
	switch {
	case r.FallbackFailed:
		out += "I couldn't check the next option right now."
	case !fb.Found:
		out += "No public transport is left."
	default:
		it := fb.Itinerary
		out += fmt.Sprintf("Next: leave <b>%s</b> → arrive %s, <b>%s late</b>\n%s",
			hhmm(it.Start), hhmm(it.End), minutesText(max(fb.Late, time.Minute)), rides(it))
	}
	return Message{Text: out + "\n\n" + textRideHailing}
}

// LeaveNowMessage goes 2 minutes before the latest departure (UC03 4).
func LeaveNowMessage(t Trip) Message {
	out := fmt.Sprintf("🚶 <b>Leave now</b> to reach %s by %s.", destFromStart(t), hhmm(t.ArriveBy))
	if line := firstRideText(t.Plan); line != "" {
		out += "\n" + line
	}
	return Message{Text: out}
}

// destFromStart names both ends of a trip, "<dest> from <start>". An alert
// comes long after the trip was planned, and may be one of several.
func destFromStart(t Trip) string {
	return "<b>" + placeName(t.To) + "</b> from <b>" + placeName(t.From) + "</b>"
}

// firstRideText is the first bus or train and when it is boarded; empty for
// a walk-only route.
func firstRideText(p core.TripPlan) string {
	first, ok := lo.First(core.ParseRouteKey(p.RouteKey))
	if !ok {
		return ""
	}
	leg := core.Leg{Mode: first.Mode, Transit: true, RouteShortName: first.Line}
	ride := lo.Ternary(first.Mode == core.LegBus, "bus "+esc(first.Line), "the "+esc(first.Line)+" line")
	return fmt.Sprintf("%s Catch %s at <b>%s</b>", rideIcon(leg), ride, hhmm(p.FirstBoardAt))
}

// breakText says why the planned route broke.
func breakText(r core.RecheckResult) string {
	if r.Reason == core.Disrupted {
		return "a disruption on the " + lo.CoalesceOrEmpty(alertLineNames[r.Disruption.Line], esc(r.Disruption.Line)) + "."
	}
	return "the planned bus won't reach the stop in time."
}

// alertLineNames are Train Service Alerts' line codes' names.
var alertLineNames = map[string]string{
	"EWL": "East-West Line", "NSL": "North-South Line", "NEL": "North East Line",
	"CCL": "Circle Line", "DTL": "Downtown Line", "TEL": "Thomson-East Coast Line",
	"BPL": "Bukit Panjang LRT", "STL": "Sengkang LRT", "PTL": "Punggol LRT",
}

func notesText(notes []string) string {
	return strings.Join(lo.Map(notes, func(n string, _ int) string { return "\nℹ️ " + esc(n) }), "")
}

// keyRides lists the rides of a route key, as rides does for an itinerary:
// "🚌 158 › 🟣 NE".
func keyRides(key string) string {
	legs := lo.Map(core.ParseRouteKey(key), func(k core.KeyLeg, _ int) core.Leg {
		return core.Leg{Mode: k.Mode, Transit: true, RouteShortName: k.Line}
	})
	return rides(core.Itinerary{Legs: legs})
}
