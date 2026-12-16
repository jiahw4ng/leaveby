package transitdata_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/core/coretest"
	"github.com/jiahw4ng/leaveby/internal/transitdata"
)

// Router stop locations below are LTA's.
var (
	wlandsOut  = stop("W'lands Checkpt", 1.446160, 103.768541) // 46101, before the Causeway
	wlandsBack = stop("W'lands Checkpt", 1.445706, 103.768683) // 46109, after it, 53 m away
	jbSentral  = stop("JB Sentral Bus Ter", 1.463486, 103.764977)
)

func inSingapore(t *testing.T, legs ...core.Leg) bool {
	t.Helper()
	d := load(t)
	return d.InSingapore(d.Enrich(core.Itinerary{Legs: legs}))
}

func bus(service string, from, to core.Stop, stopCount int) core.Leg {
	return core.Leg{Mode: core.LegBus, Transit: true, RouteShortName: service, From: from, To: to, StopCount: stopCount}
}

func TestInSingapore(t *testing.T) {
	cases := []struct {
		name string
		legs []core.Leg
		want bool
	}{
		{
			"Causeway Link CW6 from Tuas Checkpoint is not an LTA service",
			[]core.Leg{bus("CW6", stop("Tuas Checkpoint Out", 1.347772, 103.637469), stop("AEON Bukit Indah", 1.481, 103.656), 8)},
			false,
		},
		{"170X from JB Sentral boards in Malaysia", []core.Leg{bus("170X", jbSentral, wlandsBack, 2)}, false},
		{"170X to JB Sentral alights in Malaysia", []core.Leg{bus("170X", stop("Opp Kranji Stn", 1.425136, 103.761038), jbSentral, 7)}, false},
		{"170X from Kranji to Woodlands Checkpoint stays", []core.Leg{bus("170X", stop("Opp Kranji Stn", 1.425136, 103.761038), wlandsOut, 5)}, true},
		{
			"160 from Marsiling to Kranji passes through Johor Bahru",
			[]core.Leg{bus("160", stop("Marsiling Pk", 1.43819, 103.770872), stop("Kranji Stn", 1.42526, 103.761781), 10)},
			false,
		},
		{
			"RTS Link: Bukit Chagar is not an LTA station",
			[]core.Leg{{Mode: core.LegMRT, Transit: true, RouteShortName: "RTS", From: core.Stop{Name: "Woodlands North"}, To: core.Stop{Name: "Bukit Chagar"}, StopCount: 1}},
			false,
		},
		{
			"NE stays",
			[]core.Leg{{Mode: core.LegMRT, Transit: true, RouteShortName: "NE", From: core.Stop{Name: "Serangoon"}, To: core.Stop{Name: "Punggol"}, StopCount: 5}},
			true,
		},
		{"walk only", []core.Leg{{Mode: core.LegWalk, Distance: 300}}, true},
		{"a ferry is not known to stay", []core.Leg{{Mode: "FERRY", Transit: true}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			require.Equal(t, c.want, inSingapore(t, c.legs...))
		})
	}
}

// 160 calls at W'lands Checkpt twice: 46101 (stop 38) on its way into
// Johor Bahru and 46109 (stop 42) on its way back. Google's location for
// the stop it alights at can be nearer 46109; its stop count says 46101.
func TestEnrich_BusSameNameStopsUseStopCount(t *testing.T) {
	d := load(t)
	aftPIE := stop("Aft PIE", 1.348087, 103.738075) // 43459, stop 7

	got := enrichLeg(d, bus("160", aftPIE, wlandsBack, 31))
	require.Equal(t, "46101", got.To.Code, "38 - 7 = 31 stops")
	require.Len(t, got.Intermediate, 30)
	require.InDelta(t, 13900.0, got.Distance, 0.001, "16.8 - 2.9 km, not 30.8 km through Johor Bahru")
	require.True(t, d.InSingapore(core.Itinerary{Legs: []core.Leg{got}}))

	got = enrichLeg(d, bus("160", aftPIE, wlandsBack, 0))
	require.Equal(t, "46109", got.To.Code, "without a stop count, the nearer stop wins")
	require.False(t, d.InSingapore(core.Itinerary{Legs: []core.Leg{got}}), "and that ride passes through Johor Bahru")
}

func TestRouter_DropsRoutesLeavingSingapore(t *testing.T) {
	d := load(t)
	first := mustSGT(t)
	local := coretest.Route{Legs: []coretest.Leg{{Mode: core.LegBus, Service: "975", From: "x", To: "y"}}, First: first}
	johor := coretest.Route{Legs: []coretest.Leg{{Mode: core.LegBus, Service: "CW6", From: "x", To: "y"}}, First: first}
	r := transitdata.Router(coretest.NewRouter(local, johor), d)
	its, err := r.Plan(context.Background(), core.Query{DepartAt: first.Add(-1), Modes: core.Modes{Bus: true}})
	require.NoError(t, err)
	require.Len(t, its, 1)
	require.Equal(t, "975", its[0].Legs[0].RouteShortName)
}
