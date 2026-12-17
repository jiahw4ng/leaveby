package core

import (
	"context"
	"fmt"
	"time"

	"github.com/samber/lo"
)

// A recheck (UC03; design: Rechecks) is cheap by default: it uses only what
// the trip stored and LTA's live data, never the router. Only when the plan
// breaks, a major disruption on the route or a planned bus that no longer
// arrives in time, does it search again, from now.

// RecheckOutcome is what a recheck found.
type RecheckOutcome int

const (
	// Unchanged: the latest departure stands.
	Unchanged RecheckOutcome = iota
	// MovedLater: live bus times let the user leave later.
	MovedLater
	// MovedEarlierSlightly: earlier by less than NoticeableEarlier.
	MovedEarlierSlightly
	// MovedEarlier: earlier by NoticeableEarlier or more, worth a message
	// with sound (UC03 *b).
	MovedEarlier
	// Rerouted: the route broke and another one arrives on time (UC03 *c).
	Rerouted
	// NoOnTime: the route broke and nothing arrives on time any more
	// (UC03 *d). Fallback holds the next option.
	NoOnTime
)

func (o RecheckOutcome) String() string {
	return [...]string{"unchanged", "moved_later", "moved_earlier_slightly", "moved_earlier", "rerouted", "no_on_time"}[o]
}

// NoticeableEarlier is how much earlier the latest departure must move for
// the user to be told with sound; smaller moves edit the alert silently.
const NoticeableEarlier = 2 * time.Minute

// RerouteReason is why the route broke.
type RerouteReason int

const (
	// BusLate: no live ETA of the planned first bus is in time.
	BusLate RerouteReason = iota + 1
	// Disrupted: a major train disruption is on the route.
	Disrupted
)

// RecheckInput is the trip being rechecked.
type RecheckInput struct {
	Plan     TripPlan
	From, To LatLng
	ArriveBy time.Time
	Prefs    Prefs
}

// RecheckResult is what a recheck found, and the trip's plan after it.
type RecheckResult struct {
	Outcome RecheckOutcome
	// Plan is the plan to keep: the input's, with the latest departure and
	// first boarding moved, or a new route's.
	Plan TripPlan
	// Full is true when the recheck searched again (trip_checks.kind).
	Full bool
	// Live is true when Plan's latest departure comes from a bus's live
	// location (Bus Arrival's Monitored); otherwise it is the timetable's.
	Live bool
	// Reason and Disruption say why the route broke, for Rerouted and
	// NoOnTime. Disruption is set for Disrupted.
	Reason     RerouteReason
	Disruption TrainDisruption
	// Itinerary is the new route's run, for Rerouted, to show the user. It
	// is not to be stored (design: Storing trips).
	Itinerary Itinerary
	// Fallback is the next option, for NoOnTime. FallbackFailed means it
	// could not be looked up.
	Fallback       FallbackResult
	FallbackFailed bool
	// Notes are train advisories naming a line on the route (UC03 *i).
	Notes []string
	// Problems are lookups that failed. The recheck carries on without
	// them, keeping the stored times (UC03 *e).
	Problems []error
}

// Rechecker runs rechecks.
type Rechecker struct {
	Planner Planner // searches again when the route breaks; its Clock is now
	Buses   BusArrivals
	Trains  TrainAlerts
}

// Recheck rechecks a trip against live data. It returns no error: a failed
// lookup keeps the stored times, and is reported in Problems.
func (r Rechecker) Recheck(ctx context.Context, in RecheckInput) RecheckResult {
	now := r.Planner.Clock.Now()
	res := RecheckResult{Outcome: Unchanged, Plan: in.Plan}
	railLegs := planRailLegs(in.Plan)

	status, err := r.Trains.Status(ctx)
	if err != nil {
		res.Problems = append(res.Problems, fmt.Errorf("train alerts: %w", err))
	}
	res.Notes = lineNotes(status, railLegs)
	if d, ok := affectedBy(status, railLegs); ok {
		res.Reason, res.Disruption = Disrupted, d
		return r.reroute(ctx, in, status, res, now)
	}

	first, ok := lo.First(ParseRouteKey(in.Plan.RouteKey))
	if !ok || first.Mode != LegBus || first.From == "" || in.Plan.BoardDeadline.IsZero() {
		return res // no live data for a train or an unmatched stop: keep the timetable's
	}
	etas, err := r.Buses.Next(ctx, first.From, first.Line)
	if err != nil {
		res.Problems = append(res.Problems, fmt.Errorf("bus arrivals: %w", err))
		return res
	}
	switch eta, verdict := busVerdict(etas, in.Plan, now); verdict {
	case busInTime:
		walk := in.Plan.FirstBoardAt.Sub(in.Plan.LatestDeparture)
		res.Plan.LatestDeparture = eta.At.Add(-walk)
		res.Plan.FirstBoardAt = eta.At
		res.Live = eta.Live
		res.Outcome = moved(res.Plan.LatestDeparture.Sub(in.Plan.LatestDeparture))
	case busLate:
		res.Reason = BusLate
		return r.reroute(ctx, in, status, res, now)
	}
	return res
}

type verdict int

const (
	busNotCovered verdict = iota // live data does not reach the deadline yet
	busInTime
	busLate
)

// busVerdict compares the first bus's live ETAs with the boarding deadline
// (design: Rechecks). Buses the user can no longer walk to in time do not
// count. With some reachable bus in time and some after the deadline, the
// live data covers the deadline, and the latest bus in time is the one to
// catch. With every bus after it, none is in time. Otherwise the live data
// does not reach the deadline yet, and the timetable's time stands.
func busVerdict(etas []BusETA, p TripPlan, now time.Time) (BusETA, verdict) {
	walk := p.FirstBoardAt.Sub(p.LatestDeparture)
	reachable := lo.Filter(etas, func(e BusETA, _ int) bool { return !e.At.Add(-walk).Before(now) })
	inTime := lo.Filter(reachable, func(e BusETA, _ int) bool { return !e.At.After(p.BoardDeadline) })
	late := lo.Filter(etas, func(e BusETA, _ int) bool { return e.At.After(p.BoardDeadline) })
	switch {
	case len(inTime) > 0 && len(late) > 0:
		return lo.MaxBy(inTime, func(a, b BusETA) bool { return a.At.After(b.At) }), busInTime
	case len(inTime) == 0 && len(late) > 0:
		return BusETA{}, busLate
	default:
		return BusETA{}, busNotCovered
	}
}

func moved(d time.Duration) RecheckOutcome {
	switch {
	case d == 0:
		return Unchanged
	case d > 0:
		return MovedLater
	case d > -NoticeableEarlier:
		return MovedEarlierSlightly
	default:
		return MovedEarlier
	}
}

// reroute searches again from now (UC03 *c), dropping routes the current
// disruptions affect and, when the planned bus is late, the planned route,
// and takes the route that leaves latest. With none left, it finds the
// earliest arrival from now under the same rule (UC03 *d), reusing the
// search's from-now answer when it has one. A failed search keeps the stored
// plan.
func (r Rechecker) reroute(ctx context.Context, in RecheckInput, status TrainStatus, res RecheckResult, now time.Time) RecheckResult {
	res.Full = true
	search, err := r.Planner.LatestDeparture(ctx, in.From, in.To, in.ArriveBy, in.Prefs)
	if err != nil {
		res.Problems = append(res.Problems, fmt.Errorf("re-route: %w", err))
		res.Reason, res.Disruption = 0, TrainDisruption{}
		return res
	}
	broken := func(it Itinerary, _ int) bool {
		if _, hit := affectedBy(status, itineraryRailLegs(it)); hit {
			return true
		}
		return res.Reason == BusLate && RouteKey(it) == in.Plan.RouteKey
	}
	if routes := lo.Reject(search.Routes, broken); len(routes) > 0 {
		return rerouted(res, latestLeaving(routes), in.ArriveBy)
	}

	t := newTrip(in.From, in.To, in.Prefs)
	fromNow := r.Planner.reuseOrFetch(ctx, t, t.departAt(now), search.Answers)
	if fromNow.err != nil {
		res.Outcome, res.FallbackFailed = NoOnTime, true
		res.Problems = append(res.Problems, fmt.Errorf("fallback: %w", fromNow.err))
		return res
	}
	next, ok := earliestArrival(lo.Reject(fromNow.itineraries, broken))
	if ok && next.ArrivesBy(in.ArriveBy) {
		return rerouted(res, next, in.ArriveBy) // a run the arrive-by search missed
	}
	res.Outcome = NoOnTime
	if ok {
		res.Fallback = FallbackResult{Found: true, Itinerary: next, Late: next.End.Sub(in.ArriveBy)}
	}
	return res
}

func rerouted(res RecheckResult, it Itinerary, arriveBy time.Time) RecheckResult {
	res.Outcome = Rerouted
	res.Itinerary = it
	res.Plan = NewTripPlan(it, RouteKey(it), arriveBy, time.Time{})
	return res
}

// latestLeaving is the route that leaves latest; ties go to the lower route
// key, so the choice never depends on order.
func latestLeaving(routes []Itinerary) Itinerary {
	return lo.MaxBy(routes, func(a, b Itinerary) bool {
		return a.Start.After(b.Start) || a.Start.Equal(b.Start) && RouteKey(a) < RouteKey(b)
	})
}
