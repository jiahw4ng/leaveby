// Package fares computes an itinerary's card fare. Google gives no fares in
// Singapore, so they come from PTC's fare tables (data.gov.sg), embedded in
// the binary and refreshed by cmd/ltasnapshot (make lta-data). No I/O at
// runtime.
//
// The rules, from PTC's fare pages:
//
//   - Distance fares: a journey is charged once, on the total distance of
//     its rides, not per ride. Bus distances are LTA's route distances (see
//     core.Leg.Distance); train distances are the router's.
//   - Trunk bus, MRT and LRT share one table ("basic"). A feeder bus counts
//     its distance like any other ride; a journey on feeder buses alone pays
//     the feeder flat fare.
//   - A journey that includes an express or City Direct bus is charged on
//     the express table for its whole distance. That is the basic fare plus
//     the express premium, but whether a premium applies once per journey or
//     per express ride is not published, so the fare is marked approximate.
//   - Morning pre-peak: tapping in at a rail station before 7.45am on a
//     weekday that is not a public holiday takes up to 50 cents off the rail
//     part of the journey.
//   - Free morning off-peak rides (from 27 Dec 2025): tapping in at Punggol
//     Coast to Kovan on the NEL, or at any Sengkang or Punggol LRT station,
//     before 7.30am or from 9.00am to 9.45am on such a weekday makes the
//     journey's first rail trip free.
//
// The rail part, or rail trip, is the journey's first run of train rides
// without a bus between them. Its fare is what it adds to the journey: the
// fare up to the end of it less the fare before it. That reproduces PTC's
// worked examples, where a bus ride before or after keeps its own share.
package fares

import (
	"bytes"
	"embed"
	"encoding/csv"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
)

//go:embed data/fares.csv data/bus_services.csv data/holidays.csv
var files embed.FS

// Fare types, as users.fare_type stores them.
var FareTypes = []string{"adult", "student", "senior", "workfare", "disability"}

// BusServices categories (bus_services.csv); the rest are TRUNK.
const (
	catFeeder   = "FEEDER"
	catExpress  = "EXPRESS"
	catCityLink = "CITY_LINK" // City Direct, charged express fares
)

const preDiscountCents = 50

// freeRidesFrom is when the free morning off-peak rides began. No end date
// has been announced.
var freeRidesFrom = time.Date(2025, 12, 27, 0, 0, 0, 0, clock.SGT)

// freeNELStations are the NEL stations whose tap-ins ride free: Kovan to
// Punggol Coast. Every Sengkang and Punggol LRT station counts too.
var freeNELStations = []string{"NE13", "NE14", "NE15", "NE16", "NE17", "NE18"}

// Calculator holds the loaded tables. It is read-only, so one Calculator can
// serve every request concurrently.
type Calculator struct {
	basic, express table
	feeder         map[string]int    // flat fare by fare type
	categories     map[string]string // by bus service
	holidays       map[string]bool   // by date, 2006-01-02
	holidaysUntil  int               // the last year holidays.csv lists
}

// table is a distance fare table: cents[fareType][i] for distances up to
// upto[i] tenths of a kilometre. The last band has no upper limit.
type table struct {
	upto  []int
	cents map[string][]int
}

// Load parses the embedded tables.
func Load() (*Calculator, error) {
	c := &Calculator{
		basic:      table{cents: map[string][]int{}},
		express:    table{cents: map[string][]int{}},
		feeder:     map[string]int{},
		categories: map[string]string{},
		holidays:   map[string]bool{},
	}
	if err := c.loadFares(); err != nil {
		return nil, err
	}
	if err := eachRecord("bus_services.csv", func(r []string) error {
		c.categories[r[0]] = r[1]
		return nil
	}); err != nil {
		return nil, err
	}
	if err := eachRecord("holidays.csv", func(r []string) error {
		d, err := time.Parse(time.DateOnly, r[0])
		if err != nil {
			return err
		}
		c.holidays[r[0]] = true
		c.holidaysUntil = max(c.holidaysUntil, d.Year())
		return nil
	}); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Calculator) loadFares() error {
	err := eachRecord("fares.csv", func(r []string) error {
		if len(r) != 2+len(FareTypes) {
			return fmt.Errorf("want %d columns, got %d", 2+len(FareTypes), len(r))
		}
		cents := make([]int, len(FareTypes))
		for i := range FareTypes {
			n, err := strconv.Atoi(r[2+i])
			if err != nil {
				return fmt.Errorf("bad fare %q", r[2+i])
			}
			cents[i] = n
		}
		if r[0] == "feeder" {
			for i, ft := range FareTypes {
				c.feeder[ft] = cents[i]
			}
			return nil
		}
		t := map[string]*table{"basic": &c.basic, "express": &c.express}[r[0]]
		if t == nil {
			return fmt.Errorf("unknown table %q", r[0])
		}
		upto := math.MaxInt
		if r[1] != "" {
			km, err := strconv.ParseFloat(r[1], 64)
			if err != nil {
				return fmt.Errorf("bad distance %q", r[1])
			}
			upto = int(math.Round(km * 10))
		}
		t.upto = append(t.upto, upto)
		for i, ft := range FareTypes {
			t.cents[ft] = append(t.cents[ft], cents[i])
		}
		return nil
	})
	if err != nil {
		return err
	}
	for name, t := range map[string]table{"basic": c.basic, "express": c.express} {
		if len(t.upto) == 0 || !slices.IsSorted(t.upto) || t.upto[len(t.upto)-1] != math.MaxInt {
			return fmt.Errorf("fares.csv: %s bands are not in order or lack the last band", name)
		}
	}
	if len(c.feeder) == 0 {
		return fmt.Errorf("fares.csv: no feeder fare")
	}
	return nil
}

// fare is the fare for a journey of tenths of a kilometre; 0 for none.
func (t table) fare(fareType string, tenths int) int {
	if tenths <= 0 {
		return 0
	}
	i, _ := slices.BinarySearch(t.upto, tenths)
	return t.cents[fareType][i]
}

// For returns core's fare function for a fare type.
func (c *Calculator) For(fareType string) core.FareFunc {
	return func(it core.Itinerary) (core.Fare, bool) { return c.Fare(it, fareType) }
}

// Fare is the itinerary's card fare for fareType. ok is false for an
// unknown fare type, a ride other than bus, MRT or LRT, or a ride without a
// distance. A walk-only itinerary is free.
//
// The fare is approximate when it includes an express bus, a bus not
// matched to LTA's stops (so charged on the router's distance) or a service
// LTA does not list, or when a morning discount depends on holidays not yet
// published.
func (c *Calculator) Fare(it core.Itinerary, fareType string) (f core.Fare, ok bool) {
	if _, known := c.basic.cents[fareType]; !known {
		return core.Fare{}, false
	}
	rides := it.TransitLegs()
	if len(rides) == 0 {
		return core.Fare{}, true
	}
	tenths := make([]int, len(rides)) // each ride's distance
	feederOnly, express := true, false
	for i, l := range rides {
		if l.Distance <= 0 {
			return core.Fare{}, false
		}
		tenths[i] = int(math.Round(l.Distance / 100))
		switch l.Mode {
		case core.LegMRT, core.LegLRT:
			feederOnly = false
		case core.LegBus:
			cat, listed := c.categories[l.RouteShortName]
			if !listed || l.From.Code == "" || l.To.Code == "" {
				f.Approx = true
			}
			if cat == catExpress || cat == catCityLink {
				express, f.Approx = true, true
			}
			feederOnly = feederOnly && cat == catFeeder
		default:
			return core.Fare{}, false
		}
	}
	if feederOnly {
		f.Cents = c.feeder[fareType]
		return f, true
	}

	t := lo.Ternary(express, c.express, c.basic)
	f.Cents = t.fare(fareType, lo.Sum(tenths))
	if first, end, found := firstRailTrip(rides); found {
		before, through := lo.Sum(tenths[:first]), lo.Sum(tenths[:end])
		tripFare := t.fare(fareType, through) - t.fare(fareType, before)
		off, approx := c.morningDiscount(rides[first], tripFare)
		f.Cents -= off
		f.Approx = f.Approx || approx
	}
	return f, true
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

// morningDiscount is what the morning schemes take off a rail trip boarded
// on tapIn's leg, whose fare is tripFare. The tap-in is taken to be the
// train's departure: the user taps in a few minutes earlier, so a boarding
// just after a cut-off can still get the discount, which is not shown.
//
// approx is true when the discount assumes a working day in a year whose
// holidays are not out yet.
func (c *Calculator) morningDiscount(tapIn core.Leg, tripFare int) (cents int, approx bool) {
	t := tapIn.Start.In(clock.SGT)
	if wd := t.Weekday(); wd == time.Saturday || wd == time.Sunday || c.holidays[t.Format(time.DateOnly)] {
		return 0, false
	}
	at := func(h, m int) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), h, m, 0, 0, clock.SGT) }
	switch {
	case freeStation(tapIn) && !t.Before(freeRidesFrom) &&
		(t.Before(at(7, 30)) || (!t.Before(at(9, 0)) && t.Before(at(9, 45)))):
		cents = tripFare
	case t.Before(at(7, 45)):
		cents = min(preDiscountCents, tripFare)
	}
	return cents, cents > 0 && t.Year() > c.holidaysUntil
}

// freeStation reports whether a rail ride boards at a station with free
// morning off-peak rides.
func freeStation(l core.Leg) bool {
	if l.Mode == core.LegLRT {
		return l.RouteShortName == "SK" || l.RouteShortName == "PG"
	}
	return slices.Contains(freeNELStations, l.From.Code)
}

// eachRecord calls fn for every record of an embedded CSV, header skipped.
func eachRecord(name string, fn func([]string) error) error {
	raw, err := files.ReadFile("data/" + name)
	if err != nil {
		return err
	}
	records, err := csv.NewReader(bytes.NewReader(raw)).ReadAll()
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	for _, r := range records[1:] {
		if err := fn(r); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}
