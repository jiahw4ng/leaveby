// Command try runs the core planner against real data, for checking latest
// departures by hand before the bot exists: OneMap finds the places, Google
// Routes plans the routes.
//
//	go run ./cmd/try -from "Bartley MRT" -to "Oasis LRT" -arrive 13:00 -tomorrow
//
// Places can be search text or "lat,lng". Credentials come from .env:
// ONEMAP_EMAIL, ONEMAP_PASSWORD and GOOGLE_MAPS_API_KEY.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/fares"
	"github.com/jiahw4ng/leaveby/internal/google"
	"github.com/jiahw4ng/leaveby/internal/onemap"
	"github.com/jiahw4ng/leaveby/internal/transitdata"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		from     = flag.String("from", "", "start: search text or lat,lng")
		to       = flag.String("to", "", "destination: search text or lat,lng")
		arrive   = flag.String("arrive", "", "arrival time HH:MM")
		tomorrow = flag.Bool("tomorrow", false, "arrive tomorrow instead of today")
		noBus    = flag.Bool("nobus", false, "turn bus off")
		noMRT    = flag.Bool("nomrt", false, "turn MRT off")
		noLRT    = flag.Bool("nolrt", false, "turn LRT off")
		maxWalk  = flag.Int("maxwalk", 1000, "maximum walking distance, metres")
		buffer   = flag.Int("buffer", 10, "buffer, minutes")
		fareType = flag.String("fare", "adult", "fare type: "+strings.Join(fares.FareTypes, ", "))
		record   = flag.String("record", "", "directory to save raw OneMap search responses in")
		envFile  = flag.String("env", ".env", "file with ONEMAP_EMAIL, ONEMAP_PASSWORD and GOOGLE_MAPS_API_KEY")
	)
	flag.Parse()
	if *from == "" || *to == "" || *arrive == "" {
		flag.Usage()
		return errors.New("-from, -to and -arrive are required")
	}
	if err := loadEnv(*envFile); err != nil {
		return err
	}
	email, password := os.Getenv("ONEMAP_EMAIL"), os.Getenv("ONEMAP_PASSWORD")
	if email == "" || password == "" {
		return errors.New("ONEMAP_EMAIL and ONEMAP_PASSWORD must be set")
	}
	apiKey := os.Getenv("GOOGLE_MAPS_API_KEY")
	if apiKey == "" {
		return errors.New("GOOGLE_MAPS_API_KEY must be set")
	}

	now := clock.Real{}.Now()
	hm, err := time.ParseInLocation("15:04", *arrive, clock.SGT)
	if err != nil {
		return fmt.Errorf("-arrive: %w", err)
	}
	day := 0
	if *tomorrow {
		day = 1
	}
	arriveBy := time.Date(now.Year(), now.Month(), now.Day()+day, hm.Hour(), hm.Minute(), 0, 0, clock.SGT)

	om := onemap.New(email, password, nil)
	if *record != "" {
		if err := os.MkdirAll(*record, 0o755); err != nil {
			return err
		}
		om.Record = func(kind string, q url.Values, body []byte) {
			name := kind + "-" + strings.NewReplacer(" ", "_", "/", "_").Replace(q.Get("searchVal"))
			if err := os.WriteFile(filepath.Join(*record, name+".json"), body, 0o644); err != nil {
				fmt.Fprintln(os.Stderr, "record:", err)
			}
		}
	}

	ctx := context.Background()
	gc, err := google.New(ctx, apiKey)
	if err != nil {
		return err
	}
	defer gc.Close()
	lta, err := transitdata.Load()
	if err != nil {
		return err
	}
	router := transitdata.WithCodes(gc, lta)
	fc, err := fares.Load()
	if err != nil {
		return err
	}
	start, err := resolve(ctx, om, *from)
	if err != nil {
		return fmt.Errorf("-from: %w", err)
	}
	end, err := resolve(ctx, om, *to)
	if err != nil {
		return fmt.Errorf("-to: %w", err)
	}

	p := core.DefaultPrefs()
	p.BusOn, p.MRTOn, p.LRTOn = !*noBus, !*noMRT, !*noLRT
	p.MaxWalkM, p.BufferMin, p.FareType = *maxWalk, *buffer, *fareType
	if !p.BusOn && !p.MRTOn && !p.LRTOn {
		return errors.New("at least one mode must stay on")
	}

	fmt.Printf("From      %s  (%.6f, %.6f)\n", start.Name, start.LatLng.Lat, start.LatLng.Lng)
	fmt.Printf("To        %s  (%.6f, %.6f)\n", end.Name, end.LatLng.Lat, end.LatLng.Lng)
	fmt.Printf("Arrive by %s   (now %s)\n", arriveBy.Format("Mon 2 Jan 15:04"), now.Format("15:04:05"))
	fmt.Printf("Prefs     bus %v, MRT %v, LRT %v, max walk %d m, buffer %d min, %s fares\n\n", p.BusOn, p.MRTOn, p.LRTOn, p.MaxWalkM, p.BufferMin, p.FareType)

	pl := core.Planner{Router: router, Clock: clock.Real{}}
	t0 := time.Now()
	res, err := pl.Plan(ctx, start.LatLng, end.LatLng, arriveBy, p)
	if err != nil {
		return err
	}
	fmt.Printf("Search took %s, %d Google routing requests, %d distinct itineraries pooled\n\n", time.Since(t0).Round(time.Millisecond), gc.Calls(), len(res.Search.Pool))

	switch res.Kind {
	case core.PlanNoRoute:
		fmt.Println("No public transport route arrives on time (7a).")
		if res.HasEarliest {
			fmt.Printf("Earliest arrival: leave %s, arrive %s (%s late), walk %.0f m. Consider ride-hailing.\n",
				hhmm(res.Earliest.Start), hhmm(res.Earliest.End), res.Earliest.End.Sub(arriveBy).Round(time.Minute), res.Earliest.WalkDistance)
			fmt.Println("   ", describe(res.Earliest))
		}
		return nil
	case core.PlanFiltersExclude:
		fmt.Println("Your mode filters exclude every on-time route (7b). With all modes on:")
	case core.PlanWalkExceeds:
		fmt.Printf("Every on-time route walks more than your %d m limit. These walk up to %d m:\n", p.MaxWalkM, res.Prefs.MaxWalkM)
		if !p.AllModesOn() && res.Prefs.AllModesOn() {
			fmt.Println("(and need a mode you turned off)")
		}
	}
	p = res.Prefs // safe departure and fallback search under the same rules as the offered routes

	fareOf := fc.For(p.FareType)
	opts := core.RouteOptions(res.Search.Routes, fareOf)
	fmt.Println("Route options:")
	for i, o := range opts {
		it := o.Itinerary
		labels := make([]string, len(o.Labels))
		for j, l := range o.Labels {
			labels[j] = strings.ReplaceAll(string(l), "_", " ")
		}
		fmt.Printf(" %d. [%s]\n    leave %s, arrive %s, %s, walk %.0f m, %d transfer(s), %s\n    %s\n",
			i+1, strings.Join(labels, ", "), hhmmss(it.Start), hhmmss(it.End), it.Duration.Round(time.Minute), it.WalkDistance, it.Transfers, fareText(o.Fare, o.HasFare), describe(it))
	}

	fmt.Println("\nAll on-time routes (latest run of each):")
	for _, it := range res.Search.Routes {
		f, ok := fareOf(it)
		fmt.Printf("    leave %s, arrive %s, walk %4.0f m, %-6s  %s\n", hhmmss(it.Start), hhmmss(it.End), it.WalkDistance, fareText(f, ok), describe(it))
	}

	chosen := opts[0].Itinerary // leave latest
	fmt.Printf("\nFor option 1 (leave latest %s):\n", hhmmss(chosen.Start))
	safe, ok, err := pl.SafeDeparture(ctx, res.Search, core.RouteKey(chosen), start.LatLng, end.LatLng, p)
	switch {
	case err != nil:
		fmt.Println("  safe departure: error:", err)
	case !ok:
		fmt.Printf("  safe departure: none (arriving %d min early is not possible)\n", p.BufferMin)
	default:
		fmt.Printf("  safe departure: leave %s, arrive %s  %s\n", hhmmss(safe.Start), hhmmss(safe.End), describe(safe))
	}

	fb, err := pl.Fallback(ctx, res.Search, start.LatLng, end.LatLng, core.MissedDepartAt(chosen.Start), arriveBy, p)
	switch {
	case err != nil:
		fmt.Println("  if missed: error:", err)
	case !fb.Found:
		fmt.Println("  if missed: no public transport left; only ride-hailing")
	case fb.Late <= 0:
		fmt.Printf("  if missed: next option leaves %s, arrives %s, still on time\n", hhmmss(fb.Itinerary.Start), hhmmss(fb.Itinerary.End))
	default:
		fmt.Printf("  if missed: next option leaves %s, arrives %s, %s late  %s\n", hhmmss(fb.Itinerary.Start), hhmmss(fb.Itinerary.End), fb.Late.Round(time.Second), describe(fb.Itinerary))
	}
	fmt.Printf("\nTotal Google routing requests: %d\nRoutes: Google Maps\n", gc.Calls())
	return nil
}

// resolve turns "lat,lng" or search text into a place, taking the top match.
func resolve(ctx context.Context, om *onemap.Client, s string) (core.Place, error) {
	if lat, lng, ok := strings.Cut(s, ","); ok {
		// s has the format lat,lng
		la, err1 := strconv.ParseFloat(strings.TrimSpace(lat), 64)
		lo, err2 := strconv.ParseFloat(strings.TrimSpace(lng), 64)
		if err1 == nil && err2 == nil {
			ll := core.LatLng{Lat: la, Lng: lo}
			// reverse geocode the coordinates
			p, found, err := om.Reverse(ctx, ll)
			if err != nil || !found {
				// if reverse geocoding fails, still return the coordinates as a place
				return core.Place{Name: "Shared location", LatLng: ll}, nil
			}
			p.LatLng = ll // always route from the user's own pin
			return p, nil
		}
	}
	// else, s is search text
	matches, found, err := om.Search(ctx, s)
	if err != nil {
		return core.Place{}, err
	}
	cands, exact := core.NarrowPlaces(s, matches)
	if len(cands) == 0 {
		return core.Place{}, fmt.Errorf("no match for %q", s)
	}
	if !exact && len(cands) > 1 {
		fmt.Fprintf(os.Stderr, "note: %q has %d candidates (from %d OneMap matches), using the first; be more specific to pick another:\n", s, len(cands), found)
		for i, c := range cands {
			if i == 5 {
				fmt.Fprintf(os.Stderr, "      ... and %d more\n", len(cands)-5)
				break
			}
			fmt.Fprintf(os.Stderr, "      %s\n", c.Name)
		}
	}
	return cands[0], nil
}

func describe(it core.Itinerary) string {
	var parts []string
	for _, l := range it.TransitLegs() {
		name := l.RouteShortName
		switch l.Mode {
		case core.LegBus:
			name = "Bus " + name
		case core.LegLRT:
			name += " (LRT)"
		}
		parts = append(parts, fmt.Sprintf("%s %s > %s", name, stopName(l.From), stopName(l.To)))
	}
	if len(parts) == 0 {
		return "walk only"
	}
	return strings.Join(parts, " | ")
}

// fareText shows a fare as "$1.86", "~$2.49" when approximate, or "fare ?".
func fareText(f core.Fare, ok bool) string {
	if !ok {
		return "fare ?"
	}
	return fmt.Sprintf("%s$%d.%02d", lo.Ternary(f.Approx, "~", ""), f.Cents/100, f.Cents%100)
}

// stopName shows a stop's name with its LTA code, or "?" when it had no
// match in LTA's data.
func stopName(s core.Stop) string {
	return fmt.Sprintf("%s (%s)", s.Name, lo.CoalesceOrEmpty(s.Code, "?"))
}

func hhmm(t time.Time) string   { return t.In(clock.SGT).Format("15:04") }
func hhmmss(t time.Time) string { return t.In(clock.SGT).Format("15:04:05") }

// loadEnv sets variables from a KEY=VALUE file without overriding ones
// already set. Values may be wrapped in single or double quotes.
func loadEnv(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(strings.TrimPrefix(k, "export ")), strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		if _, set := os.LookupEnv(k); !set {
			os.Setenv(k, v)
		}
	}
	return sc.Err()
}
