package core

import "math"

// LatLng is a WGS84 coordinate. Every place is resolved to one before routing;
// addresses and postal codes are for display only.
type LatLng struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

const earthRadiusM = 6371000.0

// distanceM is the great-circle (haversine) distance between a and b in
// metres. At Singapore's scale it is accurate to well under a metre.
func distanceM(a, b LatLng) float64 {
	const rad = math.Pi / 180
	dLat := (b.Lat - a.Lat) * rad
	dLng := (b.Lng - a.Lng) * rad
	h := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(a.Lat*rad)*math.Cos(b.Lat*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * earthRadiusM * math.Asin(math.Sqrt(h))
}

// midpoint is the average of points. Over the few hundred metres a station
// spans, averaging degrees is as good as any spherical formula.
func midpoint(points []LatLng) LatLng {
	var sum LatLng
	for _, p := range points {
		sum.Lat += p.Lat
		sum.Lng += p.Lng
	}
	n := float64(len(points))
	return LatLng{Lat: sum.Lat / n, Lng: sum.Lng / n}
}
