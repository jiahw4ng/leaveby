package onemap

import (
	"strconv"
	"time"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
)

// Conversions between OneMap's wire formats and core's types.

// formatLatLng writes "lat,lng" with 6 decimal places (about 0.1 m), well
// past the accuracy routing needs.
func formatLatLng(p core.LatLng) string {
	return strconv.FormatFloat(p.Lat, 'f', 6, 64) + "," + strconv.FormatFloat(p.Lng, 'f', 6, 64)
}

// parseLatLng parses search and geocode coordinates, which come as strings.
func parseLatLng(lat, lng string) (core.LatLng, error) {
	la, err := strconv.ParseFloat(lat, 64)
	if err != nil {
		return core.LatLng{}, err
	}
	lo, err := strconv.ParseFloat(lng, 64)
	if err != nil {
		return core.LatLng{}, err
	}
	return core.LatLng{Lat: la, Lng: lo}, nil
}

// fromUnixMs converts routing times (Unix milliseconds) to SGT.
func fromUnixMs(ms int64) time.Time { return time.UnixMilli(ms).In(clock.SGT) }

// orEmpty maps OneMap's "NIL" placeholder to "".
func orEmpty(s string) string {
	if s == "NIL" {
		return ""
	}
	return s
}
