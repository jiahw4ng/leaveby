package onemap

import (
	"strconv"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// Conversions between OneMap's wire formats and core's types.

const (
	// nilValue is what OneMap sends for a missing value.
	nilValue = "NIL"
	// latLngDecimals writes coordinates to about 0.1 m, well past the
	// accuracy routing needs.
	latLngDecimals = 6
)

// formatLatLng writes "lat,lng".
func formatLatLng(p core.LatLng) string {
	return formatDegrees(p.Lat) + "," + formatDegrees(p.Lng)
}

func formatDegrees(d float64) string { return strconv.FormatFloat(d, 'f', latLngDecimals, 64) }

// parseLatLng parses search and geocode coordinates, which come as strings.
func parseLatLng(latText, lngText string) (core.LatLng, error) {
	lat, err := strconv.ParseFloat(latText, 64)
	if err != nil {
		return core.LatLng{}, err
	}
	lng, err := strconv.ParseFloat(lngText, 64)
	if err != nil {
		return core.LatLng{}, err
	}
	return core.LatLng{Lat: lat, Lng: lng}, nil
}

// orEmpty maps OneMap's "NIL" placeholder to "".
func orEmpty(s string) string {
	if s == nilValue {
		return ""
	}
	return s
}
