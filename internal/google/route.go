package google

import (
	"context"
	"fmt"

	"cloud.google.com/go/maps/routing/apiv2/routingpb"
	"github.com/googleapis/gax-go/v2/callctx"
	"google.golang.org/genproto/googleapis/type/latlng"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/jiahw4ng/leaveby/internal/core"
)

var _ core.Router = (*Client)(nil)

// fieldMask is every response field LeaveBy reads, and nothing billed above
// the Compute Routes Essentials SKU. Polylines are left out: LeaveBy draws no
// maps, and Google's terms forbid showing its routes on a non-Google map.
const fieldMask = "routes.legs.steps.travelMode," +
	"routes.legs.steps.distanceMeters," +
	"routes.legs.steps.staticDuration," +
	"routes.legs.steps.startLocation," +
	"routes.legs.steps.endLocation," +
	"routes.legs.steps.transitDetails"

const (
	fieldMaskHeader = "X-Goog-FieldMask"
	languageCode    = "en"
	regionCode      = "SG" // biases place and transit data to Singapore
)

// Plan implements core.Router.
//
// It asks for alternative routes, which returns up to 6 itineraries: several
// routes, and several runs of some. The allowed modes are sent only when
// some are off; Google may still use others, which core filters out.
func (c *Client) Plan(ctx context.Context, q core.Query) ([]core.Itinerary, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	c.calls.Add(1)
	resp, err := c.routes.ComputeRoutes(callctx.SetHeaders(ctx, fieldMaskHeader, fieldMask), request(q))
	if err != nil {
		return nil, fmt.Errorf("google computeRoutes: %w", err)
	}
	return toItineraries(resp, q), nil
}

// request builds the computeRoutes request for q.
func request(q core.Query) *routingpb.ComputeRoutesRequest {
	req := &routingpb.ComputeRoutesRequest{
		Origin:                   waypoint(q.From),
		Destination:              waypoint(q.To),
		TravelMode:               routingpb.RouteTravelMode_TRANSIT,
		ComputeAlternativeRoutes: true,
		LanguageCode:             languageCode,
		RegionCode:               regionCode,
		Units:                    routingpb.Units_METRIC,
	}
	if q.ArriveBy.IsZero() {
		req.DepartureTime = timestamppb.New(q.DepartAt)
	} else {
		req.ArrivalTime = timestamppb.New(q.ArriveBy)
	}
	if !q.Modes.All() {
		req.TransitPreferences = &routingpb.TransitPreferences{AllowedTravelModes: travelModes(q.Modes)}
	}
	return req
}

func travelModes(m core.Modes) []routingpb.TransitPreferences_TransitTravelMode {
	var out []routingpb.TransitPreferences_TransitTravelMode
	if m.Bus {
		out = append(out, routingpb.TransitPreferences_BUS)
	}
	if m.MRT {
		out = append(out, routingpb.TransitPreferences_SUBWAY)
	}
	if m.LRT {
		out = append(out, routingpb.TransitPreferences_LIGHT_RAIL)
	}
	return out
}

func waypoint(ll core.LatLng) *routingpb.Waypoint {
	return &routingpb.Waypoint{LocationType: &routingpb.Waypoint_Location{Location: &routingpb.Location{
		LatLng: &latlng.LatLng{Latitude: ll.Lat, Longitude: ll.Lng},
	}}}
}
