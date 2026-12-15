package core

// Option is one of the route options /plan offers.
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

// FareFunc computes the fare of an itinerary for the user's fare type and the
// itinerary's departure time. ok is false when no fare can be computed. The
// fares package provides the real one.
type FareFunc func(it Itinerary) (f Fare, ok bool)

// RouteOption is one distinct route on offer, with every option it wins.
type RouteOption struct {
	Itinerary Itinerary `json:"itinerary"`
	RouteKey  string    `json:"route_key"`
	Labels    []Option  `json:"labels"`
	Fare      Fare      `json:"fare"`
	HasFare   bool      `json:"has_fare"`
}

// RouteOptions picks the best route for each option from routes (each
// route's latest on-time run, as SearchResult.Routes holds them). Ties go to
// the later departure. A route that wins several options appears once,
// labelled with each, in the order of Options. fares may be nil, in which
// case every route ranks equal on cheapest.
func RouteOptions(routes []Itinerary, fares FareFunc) []RouteOption {
	if len(routes) == 0 {
		return nil
	}
	cands := make([]RouteOption, len(routes))
	for i, it := range routes {
		cands[i] = RouteOption{Itinerary: it, RouteKey: RouteKey(it)}
		if fares != nil {
			cands[i].Fare, cands[i].HasFare = fares(it)
		}
	}

	// better reports whether a beats b on opt, falling back to later departure
	// and then route key so the result does not depend on input order.
	better := func(opt Option, a, b RouteOption) bool {
		switch opt {
		case OptCheapest:
			if a.HasFare != b.HasFare {
				return a.HasFare
			}
			if a.HasFare && a.Fare.Cents != b.Fare.Cents {
				return a.Fare.Cents < b.Fare.Cents
			}
		case OptLeastWalking:
			if a.Itinerary.WalkDistance != b.Itinerary.WalkDistance {
				return a.Itinerary.WalkDistance < b.Itinerary.WalkDistance
			}
		case OptFewestTransfers:
			if a.Itinerary.Transfers != b.Itinerary.Transfers {
				return a.Itinerary.Transfers < b.Itinerary.Transfers
			}
		}
		if !a.Itinerary.Start.Equal(b.Itinerary.Start) {
			return a.Itinerary.Start.After(b.Itinerary.Start)
		}
		return a.RouteKey < b.RouteKey
	}

	var out []RouteOption
	index := map[string]int{} // route key -> position in out
	for _, opt := range Options {
		win := 0
		for i := 1; i < len(cands); i++ {
			if better(opt, cands[i], cands[win]) {
				win = i
			}
		}
		c := cands[win]
		if pos, ok := index[c.RouteKey]; ok {
			out[pos].Labels = append(out[pos].Labels, opt)
			continue
		}
		c.Labels = []Option{opt}
		index[c.RouteKey] = len(out)
		out = append(out, c)
	}
	return out
}
