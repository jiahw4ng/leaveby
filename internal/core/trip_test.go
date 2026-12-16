package core_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/jiahw4ng/leaveby/internal/core"
)

func TestNewTripPlan(t *testing.T) {
	day := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	at := func(hhmm string) time.Time {
		hm, _ := time.Parse("15:04", hhmm)
		return day.Add(time.Duration(hm.Hour())*time.Hour + time.Duration(hm.Minute())*time.Minute)
	}
	walk := func(from, to string) core.Leg { return core.Leg{Mode: core.LegWalk, Start: at(from), End: at(to)} }
	ride := func(mode, from, to string, stops ...string) core.Leg {
		l := core.Leg{Mode: mode, Transit: true, Start: at(from), End: at(to)}
		if len(stops) > 0 {
			l.From, l.To = core.Stop{Code: stops[0]}, core.Stop{Code: stops[len(stops)-1]}
			for _, c := range stops[1 : len(stops)-1] {
				l.Intermediate = append(l.Intermediate, core.Stop{Code: c})
			}
		}
		return l
	}
	itin := func(legs ...core.Leg) core.Itinerary {
		return core.Itinerary{Start: legs[0].Start, End: legs[len(legs)-1].End, Legs: legs}
	}

	t.Run("bus then train: the wait at the station", func(t *testing.T) {
		// Bus 10:05-10:20, walk 4 min, train boards 10:30: 6 min to spare.
		it := itin(walk("10:00", "10:05"), ride(core.LegBus, "10:05", "10:20"), walk("10:20", "10:24"),
			ride(core.LegMRT, "10:30", "10:50", "NE12", "NE13", "NE14"), ride(core.LegMRT, "10:52", "11:00", "NE14", "CC12"), walk("11:00", "11:05"))
		p := core.NewTripPlan(it, "key", at("11:30"), at("09:50"))
		assert.Equal(t, core.TripPlan{
			RouteKey: "key", LatestDeparture: at("10:00"), SafeDeparture: at("09:50"), FirstBoardAt: at("10:05"),
			BoardDeadline: at("10:11"), RailStations: []string{"NE12", "NE13", "NE14", "CC12"},
		}, p)
	})
	t.Run("last ride a bus: the slack before arrival", func(t *testing.T) {
		it := itin(walk("10:00", "10:05"), ride(core.LegBus, "10:05", "10:40"), walk("10:40", "10:45"))
		p := core.NewTripPlan(it, "key", at("10:52"), time.Time{})
		assert.Equal(t, at("10:12"), p.BoardDeadline)
		assert.Empty(t, p.RailStations)
	})
	t.Run("first ride a train: no deadline", func(t *testing.T) {
		it := itin(walk("10:00", "10:05"), ride(core.LegMRT, "10:05", "10:20", "DT1", "DT2"), ride(core.LegBus, "10:25", "10:40"))
		p := core.NewTripPlan(it, "key", at("11:00"), time.Time{})
		assert.True(t, p.BoardDeadline.IsZero())
		assert.Equal(t, at("10:05"), p.FirstBoardAt)
	})
	t.Run("walk only", func(t *testing.T) {
		p := core.NewTripPlan(itin(walk("10:00", "10:20")), core.WalkOnlyKey, at("10:30"), time.Time{})
		assert.Equal(t, at("10:00"), p.FirstBoardAt)
		assert.True(t, p.BoardDeadline.IsZero())
	})
}
