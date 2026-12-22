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
// it (see legBuilder). The route's own duration is not used: it was 12
// minutes longer than its steps on every Sungei Gedong route tested.
//
// ok is false for a route with a transit step that has no times.
func toItinerary(r *routingpb.Route, q core.Query) (core.Itinerary, bool) {
	var b legBuilder
	for _, s := range lo.FlatMap(r.GetLegs(), func(l *routingpb.RouteLeg, _ int) []*routingpb.RouteLegStep { return l.GetSteps() }) {
		td := s.GetTransitDetails()
		if td == nil {
			b.addWalkStep(s)
			continue
		}
		if !b.addRide(s, td) {
			return core.Itinerary{}, false
		}
	}
	b.finish(q)
	if len(b.legs) == 0 {
		return core.Itinerary{}, false
	}
	return b.itinerary(), true
}

// legBuilder turns a route's steps into legs, in order.
//
// A walk is placed once the next ride, or the route's end, is known: a walk
// before the first ride ends as that ride departs, so the user reaches the
// stop just in time; any later walk starts as the ride before it arrives.
// Waits at stops fall between legs.
type legBuilder struct {
	legs        []core.Leg
	walk        *walkLeg // walk steps not yet placed
	rides       int
	lastArrival time.Time // of the last ride
}

func (b *legBuilder) addWalkStep(s *routingpb.RouteLegStep) { b.walk = b.walk.add(s) }

// addRide adds a transit step; false if it has no times.
func (b *legBuilder) addRide(s *routingpb.RouteLegStep, td *routingpb.RouteLegStepTransitDetails) bool {
	ride, ok := rideLeg(s, td)
	if !ok {
		return false
	}
	if b.walk != nil {
		b.placeWalk(lo.Ternary(b.rides == 0, ride.Start.Add(-b.walk.dur), b.lastArrival))
	}
	b.legs = append(b.legs, ride)
	b.rides++
	b.lastArrival = ride.End
	return true
}

// finish places the last walk: from the last ride's arrival, or, for a
// walk-only route, from the query's own time.
func (b *legBuilder) finish(q core.Query) {
	if b.walk == nil {
		return
	}
	switch {
	case b.rides > 0:
		b.placeWalk(b.lastArrival)
	case !q.ArriveBy.IsZero():
		b.placeWalk(q.ArriveBy.Add(-b.walk.dur))
	default:
		b.placeWalk(q.DepartAt)
	}
}

func (b *legBuilder) placeWalk(start time.Time) {
	b.legs = append(b.legs, b.walk.leg(start))
	b.walk = nil
}

func (b *legBuilder) itinerary() core.Itinerary {
	start, end := b.legs[0].Start, b.legs[len(b.legs)-1].End
	return core.Itinerary{
		Start:        start,
		End:          end,
		Duration:     end.Sub(start),
		WalkDistance: lo.SumBy(b.legs, func(l core.Leg) float64 { return lo.Ternary(l.Transit, 0, l.Distance) }),
		Transfers:    max(b.rides-1, 0),
		Legs:         b.legs,
	}
}

// walkLeg accumulates consecutive walk steps.
type walkLeg struct {
	from, to core.LatLng
	dist     float64
	dur      time.Duration
	path     []string
}

// add merges a walk step into w, starting a new walk if w is nil.
func (w *walkLeg) add(s *routingpb.RouteLegStep) *walkLeg {
	if w == nil {
		w = &walkLeg{from: latLng(s.GetStartLocation())}
	}
	w.to = latLng(s.GetEndLocation())
	w.dist += float64(s.GetDistanceMeters())
	w.dur += s.GetStaticDuration().AsDuration()
	w.path = append(w.path, path(s)...)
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
		Path:     w.path,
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
		Path:           path(s),
	}, true
}

// path is the step's encoded polyline, if Google sent one.
func path(s *routingpb.RouteLegStep) []string {
	if p := s.GetPolyline().GetEncodedPolyline(); p != "" {
		return []string{p}
	}
	return nil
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
