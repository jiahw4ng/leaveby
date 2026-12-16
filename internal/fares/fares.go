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
//
// The files: fares.go works out a journey's fare, tables.go loads the
// embedded tables, and morning.go applies the morning discounts.
package fares

import (
	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// FareTypes are the fare types, as users.fare_type stores them.
var FareTypes = []string{"adult", "student", "senior", "workfare", "disability"}

// BusServices categories (bus_services.csv); the rest are TRUNK.
const (
	catFeeder   = "FEEDER"
	catExpress  = "EXPRESS"
	catCityLink = "CITY_LINK" // City Direct, charged express fares
)

// Calculator holds the loaded tables. It is read-only, so one Calculator can
// serve every request concurrently.
type Calculator struct {
	basic, express table
	feeder         map[string]int    // flat fare by fare type
	categories     map[string]string // by bus service
	holidays       map[string]bool   // by date, 2006-01-02
	holidaysUntil  int               // the last year holidays.csv lists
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
func (c *Calculator) Fare(it core.Itinerary, fareType string) (core.Fare, bool) {
	if _, known := c.basic.cents[fareType]; !known {
		return core.Fare{}, false
	}
	rides := it.TransitLegs()
	if len(rides) == 0 {
		return core.Fare{}, true
	}
	j, ok := c.journeyOf(rides)
	if !ok {
		return core.Fare{}, false
	}
	if j.feederOnly {
		return core.Fare{Cents: c.feeder[fareType], Approx: j.approx}, true
	}

	t := lo.Ternary(j.express, c.express, c.basic)
	full := t.fare(fareType, lo.Sum(j.tenths))
	off, approx := c.railDiscount(rides, j.tenths, t, fareType)
	return core.Fare{Cents: full - off, Approx: j.approx || approx}, true
}

// journey is what decides which fare applies to a list of rides.
type journey struct {
	tenths     []int // each ride's distance, in tenths of a kilometre
	feederOnly bool  // every ride is on a feeder bus
	express    bool  // some ride is on an express or City Direct bus
	approx     bool  // see Fare
}

// journeyOf classifies rides; ok is false if one cannot be charged.
func (c *Calculator) journeyOf(rides []core.Leg) (j journey, ok bool) {
	j.feederOnly = true
	for _, l := range rides {
		if l.Distance <= 0 {
			return journey{}, false
		}
		j.tenths = append(j.tenths, toTenthsKm(l.Distance))
		switch l.Mode {
		case core.LegMRT, core.LegLRT:
			j.feederOnly = false
		case core.LegBus:
			c.addBusRide(&j, l)
		default:
			return journey{}, false
		}
	}
	return j, true
}

func (c *Calculator) addBusRide(j *journey, l core.Leg) {
	cat, listed := c.categories[l.RouteShortName]
	matched := l.From.Code != "" && l.To.Code != "" // else charged on the router's distance
	express := cat == catExpress || cat == catCityLink
	j.feederOnly = j.feederOnly && cat == catFeeder
	j.express = j.express || express
	j.approx = j.approx || !listed || !matched || express
}
