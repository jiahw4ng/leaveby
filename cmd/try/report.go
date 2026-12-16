package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
)

const centsPerDollar = 100

func printTrip(from, to core.Place, cfg config) {
	p := cfg.prefs
	fmt.Printf("From      %s  (%.6f, %.6f)\n", from.Name, from.LatLng.Lat, from.LatLng.Lng)
	fmt.Printf("To        %s  (%.6f, %.6f)\n", to.Name, to.LatLng.Lat, to.LatLng.Lng)
	fmt.Printf("Arrive by %s   (now %s)\n", cfg.arriveBy.Format("Mon 2 Jan 15:04"), cfg.now.Format("15:04:05"))
	fmt.Printf("Prefs     bus %v, MRT %v, LRT %v, max walk %d m, buffer %d min, %s fares\n\n",
		p.BusOn, p.MRTOn, p.LRTOn, p.MaxWalkM, p.BufferMin, p.FareType)
}

func printSearchStats(took time.Duration, requests int64, res core.PlanResult) {
	fmt.Printf("Search took %s, %d Google routing requests, %d distinct itineraries pooled\n\n",
		took.Round(time.Millisecond), requests, len(res.Search.Pool))
}

// printNoRoute is UC01 7a.
func printNoRoute(res core.PlanResult, arriveBy time.Time) {
	fmt.Println("No public transport route arrives on time (7a).")
	if !res.HasEarliest {
		return
	}
	e := res.Earliest
	fmt.Printf("Earliest arrival: leave %s, arrive %s (%s late), walk %.0f m. Consider ride-hailing.\n",
		hhmm(e.Start), hhmm(e.End), e.End.Sub(arriveBy).Round(time.Minute), e.WalkDistance)
	fmt.Println("   ", describe(e))
}

// printRelaxed says which of the user's filters Plan had to relax, if any.
func printRelaxed(res core.PlanResult, asked core.Prefs) {
	switch res.Kind {
	case core.PlanFiltersExclude:
		fmt.Println("Your mode filters exclude every on-time route (7b). With all modes on:")
	case core.PlanWalkExceeds:
		fmt.Printf("Every on-time route walks more than your %d m limit. These walk up to %d m:\n", asked.MaxWalkM, res.Prefs.MaxWalkM)
		if !asked.AllModesOn() && res.Prefs.AllModesOn() {
			fmt.Println("(and need a mode you turned off)")
		}
	}
}

func printOptions(opts []core.RouteOption) {
	fmt.Println("Route options:")
	for i, o := range opts {
		it := o.Itinerary
		fmt.Printf(" %d. [%s]\n    leave %s, arrive %s, %s, walk %.0f m, %d transfer(s), %s\n    %s\n",
			i+1, labels(o.Labels), hhmmss(it.Start), hhmmss(it.End), it.Duration.Round(time.Minute),
			it.WalkDistance, it.Transfers, fareText(o.Fare, o.HasFare), describe(it))
	}
}

func printRoutes(routes []core.Itinerary, fareOf core.FareFunc) {
	fmt.Println("\nAll on-time routes (latest run of each):")
	for _, it := range routes {
		f, ok := fareOf(it)
		fmt.Printf("    leave %s, arrive %s, walk %4.0f m, %-6s  %s\n",
			hhmmss(it.Start), hhmmss(it.End), it.WalkDistance, fareText(f, ok), describe(it))
	}
}

// printChosen shows what the bot would work out once the user picks the
// leave-latest route: its safe departure (UC01) and the next option if
// they miss it (UC04).
func printChosen(ctx context.Context, pl core.Planner, search core.SearchResult, chosen core.Itinerary, trip tripQuery) {
	fmt.Printf("\nFor option 1 (leave latest %s):\n", hhmmss(chosen.Start))
	safe, ok, err := pl.SafeDeparture(ctx, search, core.RouteKey(chosen), trip.from, trip.to, trip.prefs)
	printSafeDeparture(safe, ok, err, trip.prefs.BufferMin)
	fb, err := pl.Fallback(ctx, search, trip.from, trip.to, core.MissedDepartAt(chosen.Start), trip.arriveBy, trip.prefs)
	printFallback(fb, err)
}

func printSafeDeparture(safe core.Itinerary, ok bool, err error, bufferMin int) {
	switch {
	case err != nil:
		fmt.Println("  safe departure: error:", err)
	case !ok:
		fmt.Printf("  safe departure: none (arriving %d min early is not possible)\n", bufferMin)
	default:
		fmt.Printf("  safe departure: leave %s, arrive %s  %s\n", hhmmss(safe.Start), hhmmss(safe.End), describe(safe))
	}
}

func printFallback(fb core.FallbackResult, err error) {
	it := fb.Itinerary
	switch {
	case err != nil:
		fmt.Println("  if missed: error:", err)
	case !fb.Found:
		fmt.Println("  if missed: no public transport left; only ride-hailing")
	case fb.Late <= 0:
		fmt.Printf("  if missed: next option leaves %s, arrives %s, still on time\n", hhmmss(it.Start), hhmmss(it.End))
	default:
		fmt.Printf("  if missed: next option leaves %s, arrives %s, %s late  %s\n",
			hhmmss(it.Start), hhmmss(it.End), fb.Late.Round(time.Second), describe(it))
	}
}

// describe lists an itinerary's rides: "Bus 158 Bartley Stn (63171) > ...".
func describe(it core.Itinerary) string {
	rides := lo.Map(it.TransitLegs(), func(l core.Leg, _ int) string {
		return fmt.Sprintf("%s %s > %s", rideName(l), stopName(l.From), stopName(l.To))
	})
	if len(rides) == 0 {
		return "walk only"
	}
	return strings.Join(rides, " | ")
}

func rideName(l core.Leg) string {
	switch l.Mode {
	case core.LegBus:
		return "Bus " + l.RouteShortName
	case core.LegLRT:
		return l.RouteShortName + " (LRT)"
	default:
		return l.RouteShortName
	}
}

// stopName shows a stop's name with its LTA code, or "?" when it had no
// match in LTA's data.
func stopName(s core.Stop) string {
	return fmt.Sprintf("%s (%s)", s.Name, lo.CoalesceOrEmpty(s.Code, "?"))
}

func labels(opts []core.Option) string {
	return strings.Join(lo.Map(opts, func(o core.Option, _ int) string { return strings.ReplaceAll(string(o), "_", " ") }), ", ")
}

// fareText shows a fare as "$1.86", "~$2.49" when approximate, or "fare ?".
func fareText(f core.Fare, ok bool) string {
	if !ok {
		return "fare ?"
	}
	return fmt.Sprintf("%s$%d.%02d", lo.Ternary(f.Approx, "~", ""), f.Cents/centsPerDollar, f.Cents%centsPerDollar)
}

func hhmm(t time.Time) string   { return t.In(clock.SGT).Format("15:04") }
func hhmmss(t time.Time) string { return t.In(clock.SGT).Format("15:04:05") }
