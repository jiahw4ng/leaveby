package core

import (
	"cmp"

	"github.com/samber/lo"
)

// Option is one of the route options /plan offers (US5). Preferences differ
// from trip to trip, so instead of a stored sort order the user sees the best
// route for each option and picks one.
type Option string

const (
	OptLeaveLatest     Option = "leave_latest"
	OptCheapest        Option = "cheapest"
	OptLeastWalking    Option = "least_walking"
	OptFewestTransfers Option = "fewest_transfers"
)

// Options lists the route options in display order.
var Options = []Option{OptLeaveLatest, OptCheapest, OptLeastWalking, OptFewestTransfers}

// Fare is a computed journey fare.
type Fare struct {
	Cents  int  `json:"cents"`
	Approx bool `json:"approx"` // e.g. journeys that include an express bus
}

// FareFunc computes an itinerary's fare for the user's fare type at its
// departure time. ok is false when no fare can be computed. The fares
// package provides the real one; tests pass small lookup tables.
type FareFunc func(it Itinerary) (f Fare, ok bool)

// RouteOption is one distinct route on offer, with every option it wins.
type RouteOption struct {
	Itinerary Itinerary `json:"itinerary"`
	RouteKey  string    `json:"route_key"`
	Labels    []Option  `json:"labels"`
	Fare      Fare      `json:"fare"`
	HasFare   bool      `json:"has_fare"`
}

// RouteOptions picks the best route for each option from routes, each route's
// latest on-time run (SearchResult.Routes).
//
// A route that wins several options appears once, labelled with each, and
// the result follows the order of Options. fares may be nil, in which case
// every route ties on cheapest.
func RouteOptions(routes []Itinerary, fares FareFunc) []RouteOption {
	if len(routes) == 0 {
		return nil
	}
	cands := lo.Map(routes, func(it Itinerary, _ int) RouteOption { return newRouteOption(it, fares) })

	var out []RouteOption
	for _, opt := range Options {
		win := lo.MaxBy(cands, func(a, b RouteOption) bool { return compareFor(opt, a, b) > 0 })
		out = addLabel(out, win, opt)
	}
	return out
}

func newRouteOption(it Itinerary, fares FareFunc) RouteOption {
	o := RouteOption{Itinerary: it, RouteKey: RouteKey(it)}
	if fares != nil {
		o.Fare, o.HasFare = fares(it)
	}
	return o
}

// addLabel records that win is the best route for opt: as a new entry, or as
// one more label on its existing entry.
func addLabel(out []RouteOption, win RouteOption, opt Option) []RouteOption {
	if _, i, ok := lo.FindIndexOf(out, func(o RouteOption) bool { return o.RouteKey == win.RouteKey }); ok {
		out[i].Labels = append(out[i].Labels, opt)
		return out
	}
	win.Labels = []Option{opt}
	return append(out, win)
}

// compareFor ranks a against b for opt: positive when a is better. Ties on
// the option go to the later departure, then to route key, so the winner
// never depends on input order.
func compareFor(opt Option, a, b RouteOption) int {
	return cmp.Or(
		compareOn(opt, a, b),
		a.Itinerary.Start.Compare(b.Itinerary.Start),
		cmp.Compare(b.RouteKey, a.RouteKey),
	)
}

// compareOn ranks a against b on opt alone: positive when a is better.
func compareOn(opt Option, a, b RouteOption) int {
	switch opt {
	case OptCheapest:
		return compareFares(a, b)
	case OptLeastWalking:
		return cmp.Compare(b.Itinerary.WalkDistance, a.Itinerary.WalkDistance)
	case OptFewestTransfers:
		return cmp.Compare(b.Itinerary.Transfers, a.Itinerary.Transfers)
	default: // OptLeaveLatest: decided by the departure tie-break
		return 0
	}
}

// compareFares prefers the lower fare. A route without a fare ranks below
// every route with one.
func compareFares(a, b RouteOption) int {
	switch {
	case a.HasFare && b.HasFare:
		return cmp.Compare(b.Fare.Cents, a.Fare.Cents)
	case a.HasFare != b.HasFare:
		return lo.Ternary(a.HasFare, 1, -1)
	default:
		return 0
	}
}
