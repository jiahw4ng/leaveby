package core_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/core/coretest"
)

func TestRouteKey(t *testing.T) {
	r158, r146, _ := bartleyOasis(t)
	require.Equal(t, "BUS:158:62071>62139|SUBWAY:NE:NE12>NE17|TRAM:PE:PTC>PE6", r158.Key())
	require.NotEqual(t, r158.Key(), r146.Key())

	// Same route, different runs: same key.
	run1 := mustRun(t, r158, "12:00")
	run2 := mustRun(t, r158, "12:20")
	require.NotEqual(t, run1.Start, run2.Start)
	require.Equal(t, core.RouteKey(run1), core.RouteKey(run2))

	// Walk legs do not count.
	stripped := run1
	stripped.Legs = run1.TransitLegs()
	require.Equal(t, core.RouteKey(run1), core.RouteKey(stripped))

	// Opposite side of the road: different stop code, different key.
	opposite := r158
	opposite.Legs = append([]coretest.Leg(nil), r158.Legs...)
	opposite.Legs[0].From = "62079"
	require.NotEqual(t, r158.Key(), opposite.Key())

	require.Equal(t, core.WalkOnlyKey, core.RouteKey(itin(500)))
}

func TestItineraryJSONRoundTrip(t *testing.T) {
	r158, _, _ := bartleyOasis(t)
	run := mustRun(t, r158, "12:00")
	b, err := json.Marshal(run)
	require.NoError(t, err)
	var back core.Itinerary
	require.NoError(t, json.Unmarshal(b, &back))
	require.Equal(t, core.RouteKey(run), core.RouteKey(back))
	require.True(t, run.Start.Equal(back.Start))
	require.Equal(t, run.Duration, back.Duration)
	require.Equal(t, run.Legs[1].Intermediate, back.Legs[1].Intermediate)
}
