package google

import (
	"time"

	"cloud.google.com/go/maps/routing/apiv2/routingpb"
	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
)

// toItineraries converts every route of resp it can time. q supplies the
// times of a walk-only route, which has none of its own.
func toItineraries(resp *routingpb.ComputeRoutesResponse, q core.Query) []core.Itinerary {
	return lo.FilterMap(resp.GetRoutes(), func(r *routingpb.Route, _ int) (core.Itinerary, bool) {
		return toItinerary(r, q)
	})
}

// toItinerary converts one route.
//
// Only transit steps carry times. A walk step has just a distance and a
// duration, and Google splits one walk into several steps, so consecutive
// walk steps are merged into one walk leg and timed from the rides around
// it: a walk before the first ride ends as it departs, so the user reaches
// the stop just in time; any later walk starts as the ride before it
// arrives. Waits at stops fall between legs. The route's own duration is not
// used: it was 12 minutes longer than its steps on every Sungei Gedong route
// tested.
//
// ok is false for a route with a transit step that has no times.
func toItinerary(r *routingpb.Route, q core.Query) (core.Itinerary, bool) {
	steps := lo.FlatMap(r.GetLegs(), func(l *routingpb.RouteLeg, _ int) []*routingpb.RouteLegStep { return l.GetSteps() })
	var (
		legs    []core.Leg
		walk    *walkLeg
		lastArr time.Time
		rides   int
	)
	for _, s := range steps {
		td := s.GetTransitDetails()
		if td == nil {
			walk = walk.add(s)
			continue
		}
		ride, ok := rideLeg(s, td)
		if !ok {
			return core.Itinerary{}, false
		}
		if walk != nil {
			legs = append(legs, walk.leg(lo.Ternary(rides == 0, ride.Start.Add(-walk.dur), lastArr)))
			walk = nil
		}
		legs = append(legs, ride)
		lastArr, rides = ride.End, rides+1
	}
	if walk != nil {
		legs = append(legs, walk.leg(trailingWalkStart(walk, rides, lastArr, q)))
	}
	if len(legs) == 0 {
		return core.Itinerary{}, false
	}
	start, end := legs[0].Start, legs[len(legs)-1].End
	return core.Itinerary{
		Start:        start,
		End:          end,
		Duration:     end.Sub(start),
		WalkDistance: lo.SumBy(legs, func(l core.Leg) float64 { return lo.Ternary(l.Transit, 0, l.Distance) }),
		Transfers:    max(rides-1, 0),
		Legs:         legs,
	}, true
}

// trailingWalkStart times the last walk: from the last ride's arrival, or,
// for a walk-only route, from the query's own time.
func trailingWalkStart(w *walkLeg, rides int, lastArr time.Time, q core.Query) time.Time {
	switch {
	case rides > 0:
		return lastArr
	case !q.ArriveBy.IsZero():
		return q.ArriveBy.Add(-w.dur)
	default:
		return q.DepartAt
	}
}

// walkLeg accumulates consecutive walk steps.
type walkLeg struct {
	from, to core.LatLng
	dist     float64
	dur      time.Duration
}

// add merges a walk step into w, starting a new walk if w is nil.
func (w *walkLeg) add(s *routingpb.RouteLegStep) *walkLeg {
	if w == nil {
		w = &walkLeg{from: latLng(s.GetStartLocation())}
	}
	w.to = latLng(s.GetEndLocation())
	w.dist += float64(s.GetDistanceMeters())
	w.dur += s.GetStaticDuration().AsDuration()
	return w
}

func (w *walkLeg) leg(start time.Time) core.Leg {
	return core.Leg{
		Mode:     core.LegWalk,
		From:     core.Stop{LatLng: w.from},
		To:       core.Stop{LatLng: w.to},
		Start:    start,
		End:      start.Add(w.dur),
		Distance: w.dist,
	}
}

// rideLeg converts a transit step. The line is nameShort ("NE", "975"), or
// the line's full name when Google has no short one.
func rideLeg(s *routingpb.RouteLegStep, td *routingpb.RouteLegStepTransitDetails) (core.Leg, bool) {
	sd := td.GetStopDetails()
	if sd.GetDepartureTime() == nil || sd.GetArrivalTime() == nil {
		return core.Leg{}, false
	}
	line := td.GetTransitLine()
	return core.Leg{
		Mode:           legMode(line.GetVehicle().GetType()),
		Transit:        true,
		RouteShortName: lo.CoalesceOrEmpty(line.GetNameShort(), line.GetName()),
		From:           stop(sd.GetDepartureStop()),
		To:             stop(sd.GetArrivalStop()),
		StopCount:      int(td.GetStopCount()),
		Start:          sd.GetDepartureTime().AsTime().In(clock.SGT),
		End:            sd.GetArrivalTime().AsTime().In(clock.SGT),
		Distance:       float64(s.GetDistanceMeters()),
	}, true
}

// legMode maps Google's vehicle type to core's leg mode. In Singapore every
// MRT line is SUBWAY and every LRT line TRAM. METRO_RAIL ("light rail
// transit") counts as LRT too. Anything else keeps Google's name, so the
// mode filter drops it: LeaveBy plans bus, MRT and LRT only.
func legMode(t routingpb.TransitVehicle_TransitVehicleType) string {
	switch t {
	case routingpb.TransitVehicle_BUS, routingpb.TransitVehicle_INTERCITY_BUS, routingpb.TransitVehicle_TROLLEYBUS:
		return core.LegBus
	case routingpb.TransitVehicle_SUBWAY:
		return core.LegMRT
	case routingpb.TransitVehicle_TRAM, routingpb.TransitVehicle_METRO_RAIL:
		return core.LegLRT
	default:
		return t.String()
	}
}

func stop(s *routingpb.TransitStop) core.Stop {
	return core.Stop{Name: s.GetName(), LatLng: latLng(s.GetLocation())}
}

func latLng(l *routingpb.Location) core.LatLng {
	return core.LatLng{Lat: l.GetLatLng().GetLatitude(), Lng: l.GetLatLng().GetLongitude()}
}
