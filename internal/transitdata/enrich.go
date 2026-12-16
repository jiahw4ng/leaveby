package transitdata

import (
	"context"

	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// Enrich returns it with LTA codes filled in on every transit leg that can
// be matched. Legs that cannot keep their router stops, which the route key
// then writes as locations.
func (d *Data) Enrich(it core.Itinerary) core.Itinerary {
	it.Legs = lo.Map(it.Legs, func(l core.Leg, _ int) core.Leg {
		switch l.Mode {
		case core.LegBus:
			l, _ = d.matchBus(l)
		case core.LegMRT, core.LegLRT:
			l, _ = d.matchStations(l)
		}
		return l
	})
	return it
}

// Router wraps a router so every itinerary it returns is enriched, and
// those that leave Singapore are dropped (see InSingapore). LeaveBy plans
// trips within Singapore, but Google happily routes them through Johor
// Bahru: from Tuas Checkpoint to Woodlands Checkpoint, for one, by
// Causeway Link buses CW6 and J33 and then 170X back across.
func Router(next core.Router, d *Data) core.Router { return ltaRouter{next: next, data: d} }

type ltaRouter struct {
	next core.Router
	data *Data
}

func (r ltaRouter) Plan(ctx context.Context, q core.Query) ([]core.Itinerary, error) {
	its, err := r.next.Plan(ctx, q)
	its = lo.Map(its, func(it core.Itinerary, _ int) core.Itinerary { return r.data.Enrich(it) })
	return lo.Filter(its, func(it core.Itinerary, _ int) bool { return r.data.InSingapore(it) }), err
}
