package bot

import (
	"fmt"
	"html"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
)

// Messages are Telegram HTML. Every value not written here (place names,
// stop names, services) goes through esc.

const (
	textWelcome = "Hi! I'm LeaveBy. I tell you the latest time you can leave and still arrive on time by bus, MRT or LRT."
	textHelp    = "I tell you the latest time you can leave and still arrive on time by public transport.\n\n" +
		"/plan – find the latest time to leave\n" +
		"/trips – see or cancel your scheduled trips\n" +
		"/recurring – trips that repeat every week\n" +
		"/places – your home and saved places\n" +
		"/prefs – change your route and alert settings\n" +
		"/cancel – stop what you're doing"
	textCancelled       = "Cancelled."
	textNothingToCancel = "Nothing to cancel."
	textExpired         = "This button has expired."
	textSomethingWrong  = "Sorry, something went wrong. Please start again with /plan."
	textUseButtons      = "Please use the buttons above, or /cancel to start over."

	textNeedHome    = "First, I need your home, so you can pick it as a start or destination."
	textEnterPlace  = "Enter a place name, postal code or address, or share a location."
	textSendPlace   = "Send a place name, postal code or address, or share a location."
	textSearchDown  = "Place search isn't working right now. Try again in a moment, or share a location."
	textTryAgain    = "OK. Send another place name, postal code or address, or " + shareLocation + "."
	textNoneOfThese = "None of these."
	textSaveThis    = "Would you like to save this location?"
	textSameEnds    = "Your trip can't start and end at the same place. Pick another."

	textTimePassed    = "That time has passed. Pick a later one."
	textReplanning    = "Planning your trips again…"
	textSearching     = "Searching for routes…"
	textRoutingDown   = "I couldn't reach the routing service. Please try again later."
	textNoRoutesShown = "OK. Use /plan to try another time or place."
	textRideHailing   = "Consider a taxi or ride-hailing."

	textDeparturePassed = "That departure has passed. Use /plan to plan again."
	textNoAlert         = "OK, no alert set."
	textNoTrip          = "You have no scheduled trips. Use /plan to plan one, then set an alert."
	textSamePlace       = "That trip starts and ends at the same place. Use /plan to plan another."
	textTripOver        = "This trip is no longer scheduled."

	textAskSave   = "Which place do you want to save? Send a place name, postal code or address, or share a location."
	textPlaces    = "Your places. Tap one to see or change it."
	textPlaceGone = "That place was removed."

	textPrefsUnchanged = "OK, your preferences are unchanged."
	textOneModeOn      = "At least one mode must stay on."
	textAskFare        = "Which fare do you pay? I use it to show each route's fare."

	// shareLocation is the hint for sharing a location, the most accurate
	// way to give a place.
	shareLocation = "share your location (📎 › Location)"
)

func esc(s string) string { return html.EscapeString(s) }

// placeName is a place's name, escaped.
func placeName(p core.Place) string { return esc(p.Name) }

// placeBlock is a place's name in bold, with its address below if it adds
// anything.
func placeBlock(p core.Place) string {
	out := "<b>" + placeName(p) + "</b>"
	if p.Address != "" && !strings.EqualFold(p.Address, p.Name) {
		out += "\n" + esc(p.Address)
	}
	return out
}

func welcomeBackText(home core.Place) string {
	return "Welcome back. Your home is <b>" + placeName(home) + "</b>.\n\n" +
		"/plan – find the latest time to leave\n/trips – see or cancel your trips\n/recurring – trips that repeat every week\n/places – your home and saved places\n/prefs – change your settings"
}

func askHomeText(home *core.Place) string {
	if home == nil {
		return "Where is home? Send a postal code, address or place name, or " + shareLocation + " for the most accurate start."
	}
	return "Your home is <b>" + placeName(*home) + "</b>.\n\n" +
		"Send your new home: a postal code, address or place name, or " + shareLocation + ".\n\n" + moveWarning(homeLabel)
}

// startText and tripEndsText show what has been picked so far, above the next
// question.
func startText(from core.Place, label string) string {
	return "<b>Start:</b> " + labelledPlace(from, label)
}

func tripEndsText(from core.Place, plan planData) string {
	return startText(from, plan.FromLabel) + "\n\nTo\n\n<b>Destination:</b> " + labelledPlace(*plan.To, plan.ToLabel)
}

// labelledPlace is p with the label it was picked by, if any, on a new line.
func labelledPlace(p core.Place, label string) string {
	if label == "" {
		return placeName(p)
	}
	return placeName(p) + "\n(" + esc(label) + ")"
}

// choosePlaceText asks for the start or destination, naming the one that a
// change would replace. A first destination is asked for under the start.
func choosePlaceText(place placeData, plan planData, from core.Place) string {
	what, now := "destination", plan.To
	if place.For == placeStart {
		what, now = "starting location", plan.From
	}
	if place.Change && now != nil {
		return "What is your new " + what + ", instead of <b>" + placeName(*now) + "</b>?"
	}
	ask := "What is your " + what + "?"
	if place.For == placeDest {
		return under(startText(from, plan.FromLabel), ask)
	}
	return ask
}

func similarPlaceText(label string) string {
	return "This location is similar to your existing saved place <b>" + esc(label) + "</b>. Use that instead?"
}

func noMatchText(query string) string {
	return "I couldn't find “" + esc(query) + "”. Try its full name, a building or street name, or a nearby MRT station. " +
		"You can also send a postal code or share a location."
}

// confirmPlaceText asks whether the pending place is the one meant (UC07 3),
// and for one that would replace another, whether to (UC08 4, UC10).
func confirmPlaceText(place placeData, home *core.Place) string {
	var q string
	switch {
	case place.For == placeHome && home != nil:
		q = "Replace your home, <b>" + placeName(*home) + "</b>, with this place?"
	case place.For == placeHome:
		q = "Set this as your home?"
	case place.For == placeStart:
		q = "Start from here?"
	case place.For == placeSave && place.SavedID != 0:
		q = "Change the location of <b>" + esc(place.Label) + "</b> to this place?"
	case place.For == placeSave:
		q = "Save this place?"
	default:
		q = "Is this where you're going?"
	}
	return q + "\n\n" + placeBlock(*place.Pending)
}

func chosenPlaceText(p core.Place) string { return "📍 " + placeBlock(p) }

// savedIcon marks home apart from the saved places.
func savedIcon(p core.SavedPlace) string { return lo.Ternary(p.ID == 0, "🏠", "📍") }

func rejectedPlaceText(purpose string, p core.Place) string {
	if purpose == placeHome {
		return "Not setting <b>" + placeName(p) + "</b> as home."
	}
	return "Not <b>" + placeName(p) + "</b>."
}

// candidatesText lists the places to pick from, for purpose (placeHome,
// placeStart, placeDest or placeSave). more says that others matched too, so the place
// meant may be missing.
func candidatesText(purpose string, cands []core.Place, more bool) string {
	var b strings.Builder
	b.WriteString("Multiple matches found. Which one exactly?")
	for i, c := range cands {
		fmt.Fprintf(&b, "\n\n%s %s", keycap(i+1), placeBlock(c))
	}
	if more {
		meant := "Intended destination"
		switch purpose {
		case placeHome:
			meant = "Your home"
		case placeStart:
			meant = "Your starting point"
		case placeSave:
			meant = "Your place"
		}
		b.WriteString("\n\n")
		b.WriteString(meant)
		b.WriteString(" not here? Send a fuller name, a street name or a postal code.")
	}
	return b.String()
}

// savedPlaceText shows home or one saved place (UC10 4).
func savedPlaceText(p core.SavedPlace, note string) string {
	return under(note, savedIcon(p)+" <b>"+esc(p.Label)+"</b>\n\n"+placeBlock(p.Place))
}

// under puts text under an optional note.
func under(note, text string) string {
	if note == "" {
		return text
	}
	return note + "\n\n" + text
}

func askMoveText(label string) string {
	return "What is the new location of <b>" + esc(label) + "</b>? Send a place name, postal code or address, or share a location." +
		"\n\n" + moveWarning(label)
}

// moveWarning says what editing a place's location does to trips.
func moveWarning(label string) string {
	return "⚠️ Any trip from or to <b>" + esc(label) + "</b> that you haven't left for yet will use the new location too, and so will recurring trips. " +
		"I'll plan it again, so its route and leave time may change."
}

// movedPlaceText confirms a place's new location, with the trips planned
// again for it.
func movedPlaceText(label string, trips []Trip, now time.Time) string {
	out := "Changed the location of <b>" + esc(label) + "</b>."
	if len(trips) > 0 {
		out += " I planned " + lo.Ternary(len(trips) == 1, "this trip", "these trips") + " again:"
	}
	for _, t := range trips {
		out += fmt.Sprintf("\n\n<b>%s</b> by %s %s\nLeave by <b>%s</b> · %s",
			placeName(t.To), hhmm(t.ArriveBy), dayPhrase(t.ArriveBy, now), hhmm(t.Plan.LatestDeparture), keyRides(t.Plan.RouteKey))
	}
	return out
}

// placeNotMovedText refuses a new location that trip t cannot follow.
func placeNotMovedText(label string, t Trip, now time.Time) string {
	return fmt.Sprintf("I didn't change <b>%s</b>: with that location, your trip to <b>%s</b> by %s %s would no longer work. "+
		"%s first, or pick another location.",
		esc(label), placeName(t.To), hhmm(t.ArriveBy), dayPhrase(t.ArriveBy, now),
		lo.Ternary(t.SeriesID == 0, "Cancel it with /trips", "Delete its recurring trip with /recurring"))
}

func recurringBlocksMoveText(label string, r RecurringTrip) string {
	return fmt.Sprintf("I didn't change <b>%s</b>: your recurring trip to <b>%s</b> (%s) would start and end at the same place. "+
		"Delete it with /recurring first, or pick another location.", esc(label), placeName(r.To), weeklyText(r.Weekly))
}

func cannotReplanText(label string) string {
	return "I didn't change <b>" + esc(label) + "</b>, because I couldn't plan your trips again right now. Please try again later."
}

// askLabelText asks for the label to save the pending place under, or a new
// one for the saved place being edited.
func askLabelText(place placeData) string {
	ask := "Enter a new label for <b>" + esc(place.Label) + "</b>."
	if place.SavedID == 0 {
		ask = "Enter a label for this location: <b>" + placeName(*place.Pending) + "</b>."
	}
	return fmt.Sprintf("%s Keep it within %d characters (emojis allowed).", ask, maxLabel)
}

func labelTakenText(label string) string {
	return "You already have a place called <b>" + esc(label) + "</b>."
}

func placeSavedText(label string) string { return "Saved <b>" + esc(label) + "</b>." }

func tooManyPlacesText() string {
	return fmt.Sprintf("You already have %d saved places, the most I can keep. Delete one first.", MaxSavedPlaces)
}

// placeInUseText refuses to delete a saved place, naming what uses it: a
// recurring trip first, whose own trips go with it.
func placeInUseText(label string, use PlaceUse, now time.Time) string {
	listed := lo.SliceToMap(use.Series, func(r RecurringTrip) (int64, bool) { return r.ID, true })
	trips := lo.Reject(use.Trips, func(t Trip, _ int) bool { return listed[t.SeriesID] })
	out, n := "", len(use.Series)+len(trips)-1
	if len(use.Series) > 0 {
		out = "your recurring trip to <b>" + placeName(use.Series[0].To) + "</b> (" + weeklyText(use.Series[0].Weekly) + ")"
	} else {
		t := trips[0]
		out = fmt.Sprintf("your trip to <b>%s</b> by %s %s", placeName(t.To), hhmm(t.ArriveBy), dayPhrase(t.ArriveBy, now))
	}
	if n > 0 {
		out += fmt.Sprintf(" and %d other %s", n, lo.Ternary(n == 1, "trip", "trips"))
	}
	them := lo.Ternary(n > 0, "them", "it")
	var fix string
	switch {
	case len(trips) == 0:
		fix = "Delete " + them + " with /recurring first."
	case len(use.Series) == 0:
		fix = "Cancel " + them + " with /trips first, or wait until the arrival time."
	default:
		fix = "Delete them with /recurring and /trips first."
	}
	return fmt.Sprintf("<b>%s</b> is used by %s. %s", esc(label), out, fix)
}

func homeSetText(p core.Place, planning bool) string {
	out := "Home set to <b>" + placeName(p) + "</b>."
	if !planning {
		out += "\n\nUse /plan to find the latest time to leave."
	}
	return out
}

// dayLabel is "Today", "Tomorrow" or a date, for the day of date.
func dayLabel(date, now time.Time) string {
	switch {
	case sameDay(date, now):
		return "Today"
	case sameDay(date, dayStart(now, 1)):
		return "Tomorrow"
	default:
		return date.In(clock.SGT).Format("Mon 2 Jan")
	}
}

// dayPhrase is "today (Wed 16 Dec)", "tomorrow (Thu 17 Dec)" or a date.
func dayPhrase(date, now time.Time) string {
	d := date.In(clock.SGT).Format("Mon 2 Jan")
	switch label := dayLabel(date, now); label {
	case "Today", "Tomorrow":
		return strings.ToLower(label) + " (" + d + ")"
	default:
		return "on " + d
	}
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.In(clock.SGT).Date()
	by, bm, bd := b.In(clock.SGT).Date()
	return ay == by && am == bm && ad == bd
}

func arrivalText(p planData, now time.Time) string {
	return "🕐 Arrive at <b>" + placeName(*p.To) + "</b> by <b>" + hhmm(p.ArriveBy) + "</b> " + dayPhrase(p.ArriveBy, now)
}

// noRouteText is UC01 7a: the earliest arrival, if any, and ride-hailing.
func noRouteText(res core.PlanResult, p planData, now time.Time) string {
	out := "No public transport gets you to <b>" + placeName(*p.To) + "</b> by <b>" + hhmm(p.ArriveBy) + "</b> " + dayPhrase(p.ArriveBy, now) + "."
	if res.HasEarliest {
		e := res.Earliest
		out += fmt.Sprintf("\n\nThe earliest you can arrive is <b>%s</b> (%s late), leaving at %s:\n%s",
			hhmm(e.End), minutesText(e.End.Sub(p.ArriveBy)), hhmm(e.Start), rides(e))
	}
	return out + "\n\n" + textRideHailing
}

// relaxText offers routes outside the user's filters (UC01 7b; US4: say so
// rather than silently ignore them).
func relaxText(res core.PlanResult, asked core.Prefs) string {
	if res.Kind == core.PlanFiltersExclude {
		return "No route using only " + modesText(asked) + " arrives on time. Some do if I include every mode. Show them?"
	}
	out := fmt.Sprintf("Every on-time route walks more than your %s limit. Show routes walking up to %s?",
		metres(float64(asked.MaxWalkM)), metres(float64(res.Prefs.MaxWalkM)))
	if !asked.AllModesOn() && res.Prefs.AllModesOn() {
		out += " Some also use modes you turned off."
	}
	return out
}

// modesText lists the modes the user has on: "bus and MRT".
func modesText(p core.Prefs) string {
	var on []string
	if p.BusOn {
		on = append(on, "bus")
	}
	if p.MRTOn {
		on = append(on, "MRT")
	}
	if p.LRTOn {
		on = append(on, "LRT")
	}
	if len(on) <= 1 {
		return strings.Join(on, "")
	}
	return strings.Join(on[:len(on)-1], ", ") + " and " + on[len(on)-1]
}

// optionsText lists the route options (UC01 8, US5).
func optionsText(p planData, from core.Place, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Routes from <b>%s</b> to <b>%s</b>, arriving by <b>%s</b> %s:\n", placeName(from), placeName(*p.To), hhmm(p.ArriveBy), dayPhrase(p.ArriveBy, now))
	for i, o := range p.Options {
		it := o.Itinerary
		fmt.Fprintf(&b, "\n%s <b>%s</b>\nLeave <b>%s</b> → arrive %s\n%s\n%s\n",
			keycap(i+1), optionLabels(o.Labels), hhmm(it.Start), hhmm(it.End), rides(it), facts(it, o.Fare, o.HasFare))
	}
	b.WriteString("\nPick a route:")
	return b.String()
}

var optionNames = map[core.Option]string{
	core.OptLeaveLatest:     "Leave latest",
	core.OptCheapest:        "Cheapest",
	core.OptLeastWalking:    "Least walking",
	core.OptFewestTransfers: "Fewest transfers",
}

// keycap is n as a keycap emoji, "1️⃣", matching the option's button; plain
// digits from 10.
func keycap(n int) string {
	if n < 0 || n > 9 {
		return strconv.Itoa(n) + "."
	}
	return strconv.Itoa(n) + "\uFE0F\u20E3"
}

func optionLabels(opts []core.Option) string {
	return strings.Join(lo.Map(opts, func(o core.Option, _ int) string { return optionNames[o] }), " · ")
}

// routeText shows the chosen route, its latest and safe departures, its legs
// (UC01 10), and the next option if the latest departure is missed (UC04).
// fb is nil if that could not be checked.
func routeText(p planData, from core.Place, home *core.Place, safe safeDeparture, fb *core.FallbackResult, prefs core.Prefs, now time.Time) string {
	chosen := p.Options[p.Chosen]
	it := chosen.Itinerary
	var b strings.Builder
	fmt.Fprintf(&b, "🕐 <b>Leave by %s</b>\nto reach <b>%s</b> by %s %s\n",
		hhmm(it.Start), placeName(*p.To), hhmm(p.ArriveBy), dayPhrase(p.ArriveBy, now))
	b.WriteString(safeText(safe, chosen.RouteKey, prefs.BufferMin))

	isHome := home != nil && from.LatLng == home.LatLng
	b.WriteString("\n\n")
	b.WriteString(legsText(it, from, *p.To, isHome))
	b.WriteString("\n\n")
	b.WriteString(facts(it, chosen.Fare, chosen.HasFare))
	b.WriteString("\n\n")
	b.WriteString(missedText(fb, it))
	return b.String()
}

// legBar starts every line between the start and the destination, drawing
// the route as a timeline. Telegram's font is proportional, so only a
// character at the start of each line lines up.
const legBar = "┃ "

// legsText is the route step by step, as a timeline: the start, each leg on
// the bar, and the destination.
func legsText(it core.Itinerary, from, to core.Place, fromHome bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s <b>%s</b>\n", lo.Ternary(fromHome, "🏠", "📍"), placeName(from))
	for _, l := range it.Legs {
		if line := legLine(l); line != "" {
			b.WriteString(legBar)
			b.WriteString(strings.ReplaceAll(line, "\n", "\n"+legBar))
			b.WriteString("\n")
		}
	}
	fmt.Fprintf(&b, "🏁 %s  <b>%s</b>", hhmm(it.End), placeName(to))
	return b.String()
}

// safeText is the safe departure line: the latest run arriving with the
// buffer to spare.
func safeText(safe safeDeparture, routeKey string, bufferMin int) string {
	switch {
	case safe.failed:
		return "I couldn't check for a safe departure right now."
	case !safe.ok:
		return fmt.Sprintf("No run arrives with your %d min buffer to spare.", bufferMin)
	}
	out := fmt.Sprintf("To be safe, leave <b>%s</b>, arrive %s (%d min buffer)", hhmm(safe.it.Start), hhmm(safe.it.End), bufferMin)
	if core.RouteKey(safe.it) != routeKey {
		out += "\nThat run takes another route: " + rides(safe.it)
	}
	return out
}

// legLine is one step of the route: when it starts and what it is, with a
// ride's stops on a second, indented line. Walks of no distance (a change
// of line within a station) are left out: the next ride shows the change.
func legLine(l core.Leg) string {
	if !l.Transit {
		if l.Distance < 1 {
			return ""
		}
		return fmt.Sprintf("🚶 %s  Walk %s", hhmm(l.Start), metres(l.Distance))
	}
	line := fmt.Sprintf("%s %s  <b>%s</b>", rideIcon(l), hhmm(l.Start), esc(rideName(l)))
	if l.StopCount > 0 {
		line += fmt.Sprintf(" · %d %s", l.StopCount, lo.Ternary(l.StopCount == 1, "stop", "stops"))
	}
	return line + "\n      " + stopText(l, l.From) + " → " + stopText(l, l.To)
}

// stopText names a ride's stop. Stations lead with their code, as on
// signs ("DT1 Bukit Panjang"); bus stops show their name only, or their code
// if the name is unknown.
func stopText(l core.Leg, st core.Stop) string {
	switch {
	case st.Name == "":
		return esc(lo.CoalesceOrEmpty(st.Code, "a stop"))
	case l.Mode != core.LegBus && st.Code != "" && st.Code != st.Name:
		return esc(st.Code + " " + st.Name)
	default:
		return esc(st.Name)
	}
}

// rides lists an itinerary's rides: "🚌 158 › 🟣 NE › ⚪ PG".
func rides(it core.Itinerary) string {
	legs := it.TransitLegs()
	if len(legs) == 0 {
		return "🚶 Walk only"
	}
	return strings.Join(lo.Map(legs, func(l core.Leg, _ int) string {
		return rideIcon(l) + " " + esc(l.RouteShortName)
	}), " › ")
}

// lineColours are the rail lines' colours, as on the system map. Google
// names the Changi Airport branch "CG" and the Circle Line extension "CE".
var lineColours = map[string]string{
	"NS": "🔴",
	"EW": "🟢", "CG": "🟢",
	"NE": "🟣",
	"CC": "🟡", "CE": "🟡",
	"DT": "🔵",
	"TE": "🟤",
}

// lineNames are the rail lines' full names. Google names the LRT systems
// BP, SK and PG.
var lineNames = map[string]string{
	"NS": "North-South Line",
	"EW": "East-West Line", "CG": "East-West Line",
	"NE": "North East Line",
	"CC": "Circle Line", "CE": "Circle Line",
	"DT": "Downtown Line",
	"TE": "Thomson-East Coast Line",
	"BP": "Bukit Panjang LRT",
	"SK": "Sengkang LRT",
	"PG": "Punggol LRT",
}

// rideIcon is a ride's mode, or its line's colour.
func rideIcon(l core.Leg) string {
	switch l.Mode {
	case core.LegBus:
		return "🚌"
	case core.LegLRT:
		return "⚪"
	case core.LegMRT:
		return lo.CoalesceOrEmpty(lineColours[l.RouteShortName], "🚇")
	default:
		return "🚆"
	}
}

func rideName(l core.Leg) string {
	if name, ok := lineNames[l.RouteShortName]; ok && l.Mode != core.LegBus {
		return name
	}
	switch l.Mode {
	case core.LegBus:
		return "Bus " + l.RouteShortName
	case core.LegMRT:
		return l.RouteShortName + " Line"
	case core.LegLRT:
		return l.RouteShortName + " LRT"
	default:
		return l.RouteShortName
	}
}

// facts is a route's walking and fare (US5). The rides shown with it make the
// transfers clear.
func facts(it core.Itinerary, f core.Fare, hasFare bool) string {
	return "🚶 " + metres(it.WalkDistance) + " · 💳 " + fareText(f, hasFare)
}

// tripSummary is a trip's latest departure and arrival, as UC02 shows it.
func tripSummary(t Trip, now time.Time) string {
	return fmt.Sprintf("🕐 Leave by <b>%s</b> to reach <b>%s</b> by %s %s",
		hhmm(t.Plan.LatestDeparture), placeName(t.To), hhmm(t.ArriveBy), dayPhrase(t.ArriveBy, now))
}

// tooManyTripsText refuses another trip (UC02 1a).
func tooManyTripsText() string {
	return fmt.Sprintf("You already have %d scheduled trips, the most I can keep. Cancel one with /trips, or delete a recurring trip with /recurring, then use /plan again.", MaxScheduledTrips)
}

// tripsText lists the user's trips, numbered as their buttons are (UC09 2).
func tripsText(trips []Trip, home *core.Place, now time.Time) string {
	name := func(p core.Place) string { return homeOrName(p, home) }
	var b strings.Builder
	b.WriteString("Your trips. Tap a number to see or cancel one.")
	for i, t := range trips {
		leave := "🚶 under way"
		if t.Plan.LatestDeparture.After(now) {
			leave = "leave by " + hhmm(t.Plan.LatestDeparture)
		}
		fmt.Fprintf(&b, "\n\n%s <b>%s</b> · %s\n<b>Start:</b> %s\n<b>Dest:</b> %s",
			keycap(i+1), t.ArriveBy.In(clock.SGT).Format("Mon 2 Jan, 15:04"), leave, name(t.From), name(t.To))
	}
	return b.String()
}

// confirmAlertText shows the trip and its alert time, or that the alert
// time has passed (UC02 2, 2a).
func confirmAlertText(t Trip, leadMin int, now time.Time) string {
	out := "Set an alert for this trip?\n\n" + tripSummary(t, now) + "\n"
	if !t.AlertAt.After(now) {
		return out + fmt.Sprintf("🔔 The alert time, %s, has passed, so I'll alert you straight away.", hhmm(t.AlertAt))
	}
	return out + fmt.Sprintf("🔔 Alert at <b>%s</b>, %d min before", hhmm(t.AlertAt), leadMin)
}

// alertSetText confirms the saved trip (UC02 4), with the route's legs, so
// they stay in the chat once the route message has become this one.
func alertSetText(t Trip, it core.Itinerary, fromHome bool, now time.Time) string {
	out := "🔔 Alert set.\n" + tripSummary(t, now) + "\n"
	if !t.AlertAt.After(now) {
		out += "I'll alert you straight away."
	} else {
		out += "I'll message you at <b>" + hhmm(t.AlertAt) + "</b>."
	}
	return out + "\n\n" + legsText(it, t.From, t.To, fromHome) + "\n\nUse /trips to see or cancel it."
}

// tripText shows one trip (UC09 2): its ends, when to leave, its route,
// and the few facts to act on. route is its steps (tripLegsText), or only its
// rides if those are not known. Once the latest departure has passed, what no
// longer matters is left out (2d).
func tripText(t Trip, route string, now time.Time) string {
	p := t.Plan
	left := !p.LatestDeparture.After(now)
	arrive := fmt.Sprintf("by <b>%s</b> %s", hhmm(t.ArriveBy), dayPhrase(t.ArriveBy, now))
	out := fmt.Sprintf("Your trip from <b>%s</b> to <b>%s</b>\n\n", placeName(t.From), placeName(t.To))
	if left {
		out += fmt.Sprintf("🕐 Reach %s. Latest departure was %s", arrive, hhmm(p.LatestDeparture))
	} else {
		out += fmt.Sprintf("🕐 Leave by <b>%s</b> to reach %s", hhmm(p.LatestDeparture), arrive)
	}
	out += "\n\nRoute:\n\n" + route

	var tldr []string
	if line := firstRideText(p); line != "" {
		tldr = append(tldr, line)
	}
	if !left && !p.SafeDeparture.IsZero() && p.SafeDeparture.After(now) {
		tldr = append(tldr, "To be safe, leave <b>"+hhmm(p.SafeDeparture)+"</b>")
	}
	if len(tldr) > 0 {
		out += "\n\nTLDR:\n" + strings.Join(tldr, "\n")
	}
	if left {
		return out
	}
	return out + fmt.Sprintf("\n\n🔔 Alert %s <b>%s</b>", lo.Ternary(t.AlertAt.After(now), "will be sent at", "was due at"), hhmm(t.AlertAt))
}

// tripLegsText is the trip's route step by step. Its times are the
// timetable's, which it says if live rechecks have moved the trip off them.
func tripLegsText(t Trip, it core.Itinerary, fromHome bool) string {
	out := legsText(it, t.From, t.To, fromHome)
	if hhmm(it.Start) != hhmm(t.Plan.LatestDeparture) {
		out += "\n\n🗓 The steps show timetable times. The other times are more up to date."
	}
	return out
}

// tripCancelledText replaces a cancelled trip's message (UC09 2b).
func tripCancelledText(t Trip, now time.Time) string {
	return fmt.Sprintf("❌ Trip to <b>%s</b> by %s %s cancelled. I won't message you about it.",
		placeName(t.To), hhmm(t.ArriveBy), dayPhrase(t.ArriveBy, now))
}

// missedText is the route's UC04 section: the next option after the latest
// departure, or that none is left.
func missedText(fb *core.FallbackResult, chosen core.Itinerary) string {
	head := "⏭ <b>If you miss the " + hhmm(chosen.Start) + "</b>\n"
	switch {
	case fb == nil:
		return head + "I couldn't check the next option right now."
	case !fb.Found:
		return head + "No public transport is left. " + textRideHailing
	}
	it := fb.Itinerary
	arrival := lo.Ternary(fb.Late <= 0, "still on time", "<b>"+minutesText(fb.Late)+" late</b>")
	return fmt.Sprintf("%sNext: leave <b>%s</b> → arrive %s, %s\n%s", head, hhmm(it.Start), hhmm(it.End), arrival, rides(it))
}

const centsPerDollar = 100

// fareText shows a fare as "$1.86", "~$2.49" when approximate, or "fare
// unknown".
func fareText(f core.Fare, ok bool) string {
	if !ok {
		return "fare unknown"
	}
	return fmt.Sprintf("%s$%d.%02d", lo.Ternary(f.Approx, "~", ""), f.Cents/centsPerDollar, f.Cents%centsPerDollar)
}

// metres shows a distance as "640 m" or "1,003 m".
func metres(m float64) string {
	s := strconv.Itoa(int(math.Round(m)))
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s + " m"
}

// minutesText shows a lateness as whole minutes, rounded up: "6 min".
func minutesText(d time.Duration) string {
	return fmt.Sprintf("%d min", int(math.Ceil(d.Minutes())))
}

// hhmm shows a time in SGT. Seconds are dropped, so a departure shows
// before it is due, never after.
func hhmm(t time.Time) string { return t.In(clock.SGT).Format("15:04") }

// prefsLines lists the settings, one a line (UC05 2).
func prefsLines(d prefsData) string {
	p := d.Prefs
	return "🚍 Modes: <b>" + modesText(p) + "</b>\n" +
		"⏱ Buffer: <b>" + minText(p.BufferMin) + "</b> before your arrival time\n" +
		"🔔 Alert: <b>" + minText(d.LeadMin) + "</b> before your latest departure\n" +
		"🚶 Max walk: <b>" + metres(float64(p.MaxWalkM)) + "</b>\n" +
		"🎫 Fare: <b>" + fareName(p.FareType) + "</b>"
}

func prefsMenuText(d prefsData) string {
	return "⚙️ <b>Preferences</b>\n\n" + prefsLines(d) + "\n\nTap a setting to change it, then Save."
}

func prefsSavedText(d prefsData) string {
	return "✅ Preferences saved.\n\n" + prefsLines(d)
}

// minText shows a number of minutes: "15 min".
func minText(n int) string { return strconv.Itoa(n) + " min" }
