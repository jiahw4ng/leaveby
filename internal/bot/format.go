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
		"/home – change your home\n" +
		"/cancel – stop what you're doing"
	textCancelled       = "Cancelled."
	textNothingToCancel = "Nothing to cancel."
	textExpired         = "This button has expired."
	textSomethingWrong  = "Sorry, something went wrong. Please start again with /plan."
	textUseButtons      = "Please use the buttons above, or /cancel to start over."

	textNeedHome    = "First, I need your home: trips start there unless you say otherwise."
	textAskStart    = "Where are you starting from? Send a place name, postal code or address, or share a location."
	textSendPlace   = "Send a place name, postal code or address, or share a location."
	textSearchDown  = "Place search isn't working right now. Try again in a moment, or share a location."
	textTryPostal   = "OK. Send a postal code, or share a location (📎 › Location), instead."
	textNoneOfThese = "None of these."

	textTimePassed    = "That time has passed. Pick a later one."
	textSearching     = "Searching for routes…"
	textRoutingDown   = "I couldn't reach the routing service. Please try again later."
	textNoRoutesShown = "OK. Use /plan to try another time or place."
	textFallbackDown  = "I couldn't check the next option right now. Please try again."
	textRideHailing   = "Consider a taxi or ride-hailing."

	// shareLocation is the hint for sharing a location, the most accurate
	// way to give a place.
	shareLocation = "share your location (📎 › Location)"
	// maxButtonName is the most characters of a place name a button shows.
	maxButtonName = 40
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
		"/plan – find the latest time to leave\n/home – change your home"
}

func askHomeText(home *core.Place) string {
	if home == nil {
		return "Where is home? Send a postal code, address or place name, or " + shareLocation + " for the most accurate start."
	}
	return "Your home is <b>" + placeName(*home) + "</b>.\n\n" +
		"Send your new home: a postal code, address or place name, or " + shareLocation + "."
}

func askDestText(from core.Place, isHome bool) string {
	start := lo.Ternary(isHome, "Starting from home: ", "Starting from ")
	return "Where to? Send a place name, postal code or address, or share a location.\n\n" +
		start + "<b>" + placeName(from) + "</b>"
}

func noMatchText(query string) string {
	return "I couldn't find “" + esc(query) + "”. Check the spelling, or send a postal code or share a location instead."
}

func tooManyText(query string) string {
	return "“" + esc(query) + "” matches too many places. Add a block number, street name or postal code."
}

// confirmPlaceText asks whether p is the place meant (UC07 3), and for a
// home that would replace another, whether to replace it (UC08 4).
func confirmPlaceText(purpose string, p core.Place, home *core.Place) string {
	var q string
	switch {
	case purpose == placeHome && home != nil:
		q = "Replace your home, <b>" + placeName(*home) + "</b>, with this place?"
	case purpose == placeHome:
		q = "Set this as your home?"
	case purpose == placeStart:
		q = "Start from here?"
	default:
		q = "Is this where you're going?"
	}
	return q + "\n\n" + placeBlock(p)
}

func chosenPlaceText(p core.Place) string { return "📍 " + placeBlock(p) }

func rejectedPlaceText(purpose string, p core.Place) string {
	if purpose == placeHome {
		return "Not setting <b>" + placeName(p) + "</b> as home."
	}
	return "Not <b>" + placeName(p) + "</b>."
}

func candidatesText(cands []core.Place) string {
	var b strings.Builder
	b.WriteString("Which one?\n")
	for i, c := range cands {
		fmt.Fprintf(&b, "\n%d. %s", i+1, placeBlock(c))
	}
	return b.String()
}

// candidateLabel is a candidate's button: plain text, not HTML.
func candidateLabel(i int, c core.Place) string {
	name := c.Name
	if r := []rune(name); len(r) > maxButtonName {
		name = string(r[:maxButtonName-1]) + "…"
	}
	return fmt.Sprintf("%d. %s", i+1, name)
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
func optionsText(p planData, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Routes to <b>%s</b>, arriving by <b>%s</b> %s:\n", placeName(*p.To), hhmm(p.ArriveBy), dayPhrase(p.ArriveBy, now))
	for i, o := range p.Options {
		it := o.Itinerary
		fmt.Fprintf(&b, "\n<b>%d. %s</b>\nLeave <b>%s</b>, arrive %s\n%s\n%s\n",
			i+1, optionLabels(o.Labels), hhmm(it.Start), hhmm(it.End), rides(it), facts(it, o.Fare, o.HasFare))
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

func optionLabels(opts []core.Option) string {
	return strings.Join(lo.Map(opts, func(o core.Option, _ int) string { return optionNames[o] }), " · ")
}

// routeText shows the chosen route, its latest and safe departures, and its
// legs (UC01 10).
func routeText(p planData, from core.Place, home *core.Place, safe safeDeparture, prefs core.Prefs, now time.Time) string {
	chosen := p.Options[p.Chosen]
	it := chosen.Itinerary
	var b strings.Builder
	fmt.Fprintf(&b, "<b>Leave by %s</b> to reach <b>%s</b> by %s %s.\n",
		hhmm(it.Start), placeName(*p.To), hhmm(p.ArriveBy), dayPhrase(p.ArriveBy, now))
	b.WriteString(safeText(safe, chosen.RouteKey, prefs.BufferMin))

	isHome := home != nil && from.LatLng == home.LatLng
	fmt.Fprintf(&b, "\n\n%s<b>%s</b>\n", lo.Ternary(isHome, "From home: ", "From "), placeName(from))
	for _, l := range it.Legs {
		if line := legLine(l); line != "" {
			b.WriteString(line + "\n")
		}
	}
	fmt.Fprintf(&b, "%s  Arrive\n\n%s", hhmm(it.End), facts(it, chosen.Fare, chosen.HasFare))
	return b.String()
}

// safeText is the safe departure line: the latest run arriving with the
// buffer to spare.
func safeText(safe safeDeparture, routeKey string, bufferMin int) string {
	switch {
	case safe.failed:
		return "Safe departure: I couldn't check right now."
	case !safe.ok:
		return fmt.Sprintf("No run arrives with your %d min buffer to spare.", bufferMin)
	}
	out := fmt.Sprintf("Safe departure: <b>%s</b>, arriving %s (%d min buffer).", hhmm(safe.it.Start), hhmm(safe.it.End), bufferMin)
	if core.RouteKey(safe.it) != routeKey {
		out += "\nThat run takes another route: " + rides(safe.it)
	}
	return out
}

// legLine is one line of the route: when the leg starts and what it is.
// Walks of no distance (a transfer within a station) are left out.
func legLine(l core.Leg) string {
	if !l.Transit {
		if l.Distance < 1 {
			return ""
		}
		return fmt.Sprintf("%s  Walk %s", hhmm(l.Start), metres(l.Distance))
	}
	line := fmt.Sprintf("%s  %s: %s › %s", hhmm(l.Start), esc(rideName(l)), stopText(l.From), stopText(l.To))
	if l.StopCount > 0 {
		line += fmt.Sprintf(" (%d %s)", l.StopCount, lo.Ternary(l.StopCount == 1, "stop", "stops"))
	}
	return line
}

// stopText is a stop's name with its LTA code, if known.
func stopText(st core.Stop) string {
	name := lo.CoalesceOrEmpty(st.Name, st.Code, "a stop")
	if st.Code == "" || st.Code == name {
		return esc(name)
	}
	return esc(name) + " (" + esc(st.Code) + ")"
}

// rides lists an itinerary's rides: "Bus 158 › NE line › PE LRT".
func rides(it core.Itinerary) string {
	legs := it.TransitLegs()
	if len(legs) == 0 {
		return "Walk only"
	}
	return esc(strings.Join(lo.Map(legs, func(l core.Leg, _ int) string { return rideName(l) }), " › "))
}

func rideName(l core.Leg) string {
	switch l.Mode {
	case core.LegBus:
		return "Bus " + l.RouteShortName
	case core.LegMRT:
		return l.RouteShortName + " line"
	case core.LegLRT:
		return l.RouteShortName + " LRT"
	default:
		return l.RouteShortName
	}
}

// facts is a route's walking, transfers and fare (US5).
func facts(it core.Itinerary, f core.Fare, hasFare bool) string {
	transfers := "no transfers"
	if it.Transfers > 0 {
		transfers = fmt.Sprintf("%d %s", it.Transfers, lo.Ternary(it.Transfers == 1, "transfer", "transfers"))
	}
	return "Walk " + metres(it.WalkDistance) + " · " + transfers + " · " + fareText(f, hasFare)
}

// fallbackText is UC04: the next option after the latest departure, or
// that none is left.
func fallbackText(fb core.FallbackResult, chosen core.Itinerary) string {
	missed := "If you miss the <b>" + hhmm(chosen.Start) + "</b> departure, "
	it := fb.Itinerary
	switch {
	case !fb.Found:
		return missed + "no public transport gets you there. " + textRideHailing
	case fb.Late <= 0:
		return fmt.Sprintf("%sthe next option leaves at <b>%s</b> and still arrives on time, at %s:\n%s",
			missed, hhmm(it.Start), hhmm(it.End), rides(it))
	default:
		return fmt.Sprintf("%sthe next option leaves at <b>%s</b> and arrives at <b>%s</b>, <b>%s late</b>:\n%s",
			missed, hhmm(it.Start), hhmm(it.End), minutesText(fb.Late), rides(it))
	}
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
