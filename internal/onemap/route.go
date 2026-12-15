package onemap

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
)

var _ core.Router = (*Client)(nil)

// maxItineraries is the most OneMap returns per call; it rejects larger
// values with a 400.
const maxItineraries = "3"

// Plan implements core.Router with OneMap's public transport routing.
//
// It always asks for the maximum 3 itineraries, with intermediate stops (the
// train disruption check needs them). It never sends arriveBy or
// maxWalkDistance: OneMap ignores both, so core searches forwards and applies
// the walking limit itself.
func (c *Client) Plan(ctx context.Context, from, to core.LatLng, departAt time.Time, mode core.Mode) ([]core.Itinerary, error) {
	body, err := c.get(ctx, "route", "/api/public/routingsvc/route", routeQuery(from, to, departAt, mode))
	if err != nil {
		return nil, err
	}
	return ParseRoute(body)
}

// routeQuery builds the routing query. url.Values encodes the comma in
// "lat,lng" as %2C, which OneMap requires. Dates and times are in SGT, as
// OneMap expects: MM-DD-YYYY and HH:MM:SS.
func routeQuery(from, to core.LatLng, departAt time.Time, mode core.Mode) url.Values {
	t := departAt.In(clock.SGT)
	return url.Values{
		"start":                 {formatLatLng(from)},
		"end":                   {formatLatLng(to)},
		"routeType":             {"pt"},
		"date":                  {t.Format("01-02-2006")},
		"time":                  {t.Format("15:04:05")},
		"mode":                  {strings.ToUpper(string(mode))}, // TRANSIT, BUS or RAIL
		"numItineraries":        {maxItineraries},
		"showIntermediateStops": {"true"},
	}
}
