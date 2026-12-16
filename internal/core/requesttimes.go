package core

import (
	"time"

	"github.com/samber/lo"
)

const (
	// probeLead is how long before the arrival the probe departs. An hour
	// covers most trips within Singapore.
	probeLead = 60 * time.Minute
	// defaultTripDuration stands in for D when the probe finds nothing usable
	// (or fails).
	defaultTripDuration = 60 * time.Minute
	// requestMargin starts the request window this long before arrival - D,
	// leaving room for waits and slower routes than the probe's fastest.
	requestMargin = 20 * time.Minute
	// requestStep spaces the requests. With 4 requests the window is 21
	// minutes wide, which catches the last runs of routes up to 20 minutes
	// slower than the fastest.
	requestStep  = 7 * time.Minute
	requestCount = 4
)

// tripDuration is D: the shortest duration among the probe's usable
// itineraries.
//
// If none were usable but some failed only on walking distance, those still
// show how long the trip takes, so the shortest of them is used. Assuming 60
// minutes instead would put the request window far too late for long trips:
// NUS to Aviation Park takes 2 hours, so the last on-time runs leave around
// 10:55 for a 13:00 arrival, not 11:40-12:01. Only when the probe found
// nothing at all, or failed, is D defaultTripDuration.
func tripDuration(probe fetchResult) time.Duration {
	its := lo.Ternary(len(probe.itineraries) > 0, probe.itineraries, probe.overWalk)
	if len(its) == 0 {
		return defaultTripDuration
	}
	return lo.MinBy(its, func(a, b Itinerary) bool { return a.Duration < b.Duration }).Duration
}

// requestTimes returns the search's departure times: arrival - d - 20 min,
// then 7, 14 and 21 minutes later.
//
// Past times move to now. Times at or after the arrival are dropped, since
// nothing departing then can arrive on time. Duplicates are dropped, among
// them and against the probe's time, so each departure time is asked once.
func requestTimes(now, arriveBy time.Time, d time.Duration, probeAt time.Time) []time.Time {
	first := arriveBy.Add(-d - requestMargin)
	times := lo.Times(requestCount, func(i int) time.Time {
		return notBefore(now, first.Add(time.Duration(i)*requestStep))
	})
	times = lo.Filter(times, func(t time.Time, _ int) bool {
		return t.Before(arriveBy) && !t.Equal(probeAt)
	})
	return lo.UniqBy(times, time.Time.UnixMilli)
}
