package core_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/core/coretest"
)

// Two routes from Bartley to Oasis, as in the bot's tests. Bus 158 then the
// NE line boards every 10 min from 06:00 and takes 35 min stop to stop; for
// 13:00 its latest run boards 12:20 (leave 12:17, 3 min walk) and arrives
// 12:55. Bus 146 boards every 15 min and takes 40 min; its latest boards
// 12:15 (leave 12:10).
func recheckRoutes(t *testing.T) (busTrain, bus coretest.Route) {
	busTrain = coretest.Route{
		Legs: []coretest.Leg{
			{Mode: core.LegBus, Service: "158", From: "62071", To: "62139", Ride: 10 * time.Minute, Dist: 3200},
			{Mode: core.LegMRT, Service: "NE", From: "NE12", To: "NE17", Via: []string{"NE13", "NE14", "NE15", "NE16"}, Ride: 20 * time.Minute, Dist: 5300},
		},
		First: at(t, "06:00"), Every: 10 * time.Minute,
		WalkTo: 3 * time.Minute, WalkFrom: 2 * time.Minute, Transfer: 3 * time.Minute, Walk: 500,
	}
	bus = coretest.Route{
		Legs:  []coretest.Leg{{Mode: core.LegBus, Service: "146", From: "62101", To: "65009", Ride: 35 * time.Minute, Dist: 9000}},
		First: at(t, "06:00"), Every: 15 * time.Minute,
		WalkTo: 5 * time.Minute, WalkFrom: 5 * time.Minute, Walk: 300,
	}
	return busTrain, bus
}

type recheckHarness struct {
	t      *testing.T
	router *coretest.Router
	buses  *fakeBuses
	trains *fakeTrains
	in     core.RecheckInput
	now    time.Time
}

// newRecheck is a trip on bus 158 and the NE line, arriving by 13:00, saved
// from its latest run: leave 12:17, board 12:20.
func newRecheck(t *testing.T, now string) *recheckHarness {
	busTrain, bus := recheckRoutes(t)
	run, ok := busTrain.LatestRun(at(t, "13:00"))
	require.True(t, ok)
	plan := core.NewTripPlan(run, core.RouteKey(run), at(t, "13:00"), time.Time{})
	require.True(t, at(t, "12:17").Equal(plan.LatestDeparture))
	return &recheckHarness{
		t:      t,
		router: coretest.NewRouter(busTrain, bus),
		buses:  &fakeBuses{},
		trains: &fakeTrains{},
		in:     core.RecheckInput{Plan: plan, From: home, To: dest, ArriveBy: at(t, "13:00"), Prefs: core.DefaultPrefs()},
		now:    at(t, now),
	}
}

func (h *recheckHarness) recheck() core.RecheckResult {
	r := core.Rechecker{Planner: planner(h.router, h.now), Buses: h.buses, Trains: h.trains}
	return r.Recheck(context.Background(), h.in)
}

func (h *recheckHarness) etas(hhmmss ...string) {
	h.buses.etas = nil
	for _, s := range hhmmss {
		h.buses.etas = append(h.buses.etas, core.BusETA{At: at(h.t, s), Live: true})
	}
}

func TestRecheck_BoardDeadlineHasNoSlack(t *testing.T) {
	// The 158 arrives 12:30 and the 12:33 train is a 3 min walk away: no
	// later bus keeps the connection.
	h := newRecheck(t, "11:50")
	assert.True(t, at(t, "12:20").Equal(h.in.Plan.BoardDeadline))
}

func TestRecheck_LiveBusMovesTheDeparture(t *testing.T) {
	tests := []struct {
		name    string
		etas    []string
		outcome core.RecheckOutcome
		leave   string
	}{
		{"earlier by 6 min", []string{"12:14", "12:24", "12:38"}, core.MovedEarlier, "12:11"},
		{"earlier by 30 s", []string{"12:19:30", "12:31"}, core.MovedEarlierSlightly, "12:16:30"},
		{"just 2 min earlier", []string{"12:18", "12:31"}, core.MovedEarlier, "12:15"},
		{"exactly on plan", []string{"12:20", "12:31"}, core.Unchanged, "12:17"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := newRecheck(t, "11:50")
			h.etas(tc.etas...)
			res := h.recheck()
			assert.Equal(t, tc.outcome, res.Outcome)
			assert.True(t, at(t, tc.leave).Equal(res.Plan.LatestDeparture), res.Plan.LatestDeparture)
			assert.True(t, res.Plan.LatestDeparture.Add(3*time.Minute).Equal(res.Plan.FirstBoardAt), "the walk stays 3 min")
			assert.True(t, res.Live)
			assert.False(t, res.Full)
			assert.Empty(t, h.router.Calls(), "a cheap recheck never asks the router")
		})
	}
}

func TestRecheck_LiveDataNotCoveringTheDeadlineKeepsTheTimetable(t *testing.T) {
	for name, etas := range map[string][]string{
		"no data":                 nil,
		"all before the deadline": {"11:55", "12:05", "12:15"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newRecheck(t, "11:50")
			h.etas(etas...)
			res := h.recheck()
			assert.Equal(t, core.Unchanged, res.Outcome)
			assert.Equal(t, h.in.Plan, res.Plan)
			assert.False(t, res.Live, "timetable times are marked not live")
		})
	}
}

func TestRecheck_ScheduledETAIsNotLive(t *testing.T) {
	h := newRecheck(t, "11:50")
	h.buses.etas = []core.BusETA{{At: at(t, "12:14")}, {At: at(t, "12:30")}} // Monitored 0
	res := h.recheck()
	assert.Equal(t, core.MovedEarlier, res.Outcome)
	assert.False(t, res.Live)
}

func TestRecheck_LateBusReroutes(t *testing.T) {
	h := newRecheck(t, "11:50")
	h.etas("12:22", "12:35", "12:48")
	res := h.recheck()
	require.Equal(t, core.Rerouted, res.Outcome)
	assert.Equal(t, core.BusLate, res.Reason)
	assert.True(t, res.Full)
	assert.Equal(t, "BUS:146:62101>65009", res.Plan.RouteKey, "the planned route is dropped")
	assert.True(t, at(t, "12:10").Equal(res.Plan.LatestDeparture))
	assert.Equal(t, res.Plan.RouteKey, core.RouteKey(res.Itinerary))
	assert.NotEmpty(t, h.router.Calls())
}

func TestRecheck_UnreachableBusDoesNotCount(t *testing.T) {
	// The 12:10 bus is in time, but leaving now (12:08) reaches the stop
	// at 12:11. Bus 146, leaving 12:10, is still catchable.
	h := newRecheck(t, "12:08")
	h.etas("12:10", "12:30")
	res := h.recheck()
	assert.Equal(t, core.Rerouted, res.Outcome)
	assert.Equal(t, core.BusLate, res.Reason)
}

func TestRecheck_DisruptionOnTheRouteReroutes(t *testing.T) {
	h := newRecheck(t, "11:50")
	h.trains.status.Disruptions = []core.TrainDisruption{{Line: "NEL", Stations: []string{"NE14", "NE15"}}}
	res := h.recheck()
	require.Equal(t, core.Rerouted, res.Outcome)
	assert.Equal(t, core.Disrupted, res.Reason)
	assert.Equal(t, "NEL", res.Disruption.Line)
	assert.Equal(t, "BUS:146:62101>65009", res.Plan.RouteKey)
	assert.Empty(t, h.buses.calls, "no need for bus times once the route is broken")
}

func TestRecheck_DisruptionsElsewhereChangeNothing(t *testing.T) {
	for name, d := range map[string]core.TrainDisruption{
		"another stretch of the line": {Line: "NEL", Stations: []string{"NE1", "NE3"}},
		"another line":                {Line: "CCL", Stations: []string{"CC13", "NE12"}},
	} {
		t.Run(name, func(t *testing.T) {
			h := newRecheck(t, "11:50")
			h.trains.status.Disruptions = []core.TrainDisruption{d}
			res := h.recheck()
			assert.Equal(t, core.Unchanged, res.Outcome)
			assert.Empty(t, h.router.Calls())
		})
	}
}

func TestRecheck_NoOnTimeOptionGivesTheNextOne(t *testing.T) {
	// Only the 158 and NE route exists, and the NE line is down: the next
	// option is bus 146, which is late.
	h := newRecheck(t, "12:12")
	busTrain, bus := recheckRoutes(t)
	h.router = coretest.NewRouter(busTrain, bus)
	h.trains.status.Disruptions = []core.TrainDisruption{{Line: "NEL", Stations: []string{"NE14"}}}
	res := h.recheck()
	require.Equal(t, core.NoOnTime, res.Outcome)
	require.True(t, res.Fallback.Found)
	assert.Equal(t, "BUS:146:62101>65009", core.RouteKey(res.Fallback.Itinerary), "the disrupted route is not offered")
	assert.Equal(t, 10*time.Minute, res.Fallback.Late, "boards 12:30, arrives 13:10")
	assert.Equal(t, h.in.Plan, res.Plan, "the plan is kept")
}

func TestRecheck_NoPublicTransportLeft(t *testing.T) {
	h := newRecheck(t, "11:50")
	busTrain, _ := recheckRoutes(t)
	h.router = coretest.NewRouter(busTrain)
	h.etas("12:22", "12:35")
	res := h.recheck()
	require.Equal(t, core.NoOnTime, res.Outcome)
	assert.False(t, res.Fallback.Found, "the only route is the late one")
	assert.False(t, res.FallbackFailed)
}

func TestRecheck_FailedLookupsKeepTheStoredPlan(t *testing.T) {
	t.Run("LTA down", func(t *testing.T) {
		h := newRecheck(t, "11:50")
		h.buses.err = errors.New("datamall down")
		h.trains.err = errors.New("datamall down")
		res := h.recheck()
		assert.Equal(t, core.Unchanged, res.Outcome)
		assert.Equal(t, h.in.Plan, res.Plan)
		assert.False(t, res.Live)
		assert.Len(t, res.Problems, 2)
	})
	t.Run("routing down during a re-route", func(t *testing.T) {
		h := newRecheck(t, "11:50")
		h.etas("12:22", "12:35")
		h.router.FailAll()
		res := h.recheck()
		assert.Equal(t, core.Unchanged, res.Outcome, "kept, rather than a fallback on no data")
		assert.Equal(t, h.in.Plan, res.Plan)
		assert.Zero(t, res.Reason)
		assert.Len(t, res.Problems, 1)
	})
}

func TestRecheck_TrainFirstLegKeepsTheTimetable(t *testing.T) {
	h := newRecheck(t, "11:50")
	h.in.Plan.RouteKey = "MRT:NE:NE12>NE17"
	h.in.Plan.BoardDeadline = time.Time{}
	h.etas("12:14", "12:30")
	res := h.recheck()
	assert.Equal(t, core.Unchanged, res.Outcome)
	assert.Empty(t, h.buses.calls, "LTA has no live train arrivals")
}

func TestRecheck_NotesNameTheRoutesLines(t *testing.T) {
	h := newRecheck(t, "11:50")
	h.trains.status.Messages = []string{
		"1710hrs: NEL - Additional travel time of 10 mins between Serangoon and Punggol",
		"1712hrs: CCL - Train services are running normally",
	}
	res := h.recheck()
	assert.Equal(t, []string{h.trains.status.Messages[0]}, res.Notes)
	assert.Equal(t, core.Unchanged, res.Outcome, "a note is never a reason to re-route")
}

type fakeBuses struct {
	etas  []core.BusETA
	err   error
	calls []string
}

func (f *fakeBuses) Next(_ context.Context, stop, service string) ([]core.BusETA, error) {
	f.calls = append(f.calls, stop+"/"+service)
	return f.etas, f.err
}

type fakeTrains struct {
	status core.TrainStatus
	err    error
}

func (f *fakeTrains) Status(context.Context) (core.TrainStatus, error) {
	if f.err != nil {
		return core.TrainStatus{}, f.err
	}
	return f.status, nil
}
