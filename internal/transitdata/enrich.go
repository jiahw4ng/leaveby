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

// WithCodes wraps a router so every itinerary it returns is enriched.
func WithCodes(next core.Router, d *Data) core.Router { return codedRouter{next: next, data: d} }

type codedRouter struct {
	next core.Router
	data *Data
}

func (r codedRouter) Plan(ctx context.Context, q core.Query) ([]core.Itinerary, error) {
	its, err := r.next.Plan(ctx, q)
	return lo.Map(its, func(it core.Itinerary, _ int) core.Itinerary { return r.data.Enrich(it) }), err
}
