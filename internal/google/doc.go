// Package google implements core.Router with Google Routes API transit
// routing (computeRoutes, travelMode TRANSIT), through the official REST
// client cloud.google.com/go/maps/routing/apiv2.
//
// Google's terms forbid storing its route results (except coordinates, for
// up to 30 days), so nothing here caches or records responses.
package google
