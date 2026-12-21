package google

import (
	"testing"
	"time"

	"cloud.google.com/go/maps/routing/apiv2/routingpb"
	"github.com/stretchr/testify/require"
	"google.golang.org/genproto/googleapis/type/latlng"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
)

// Hand-built responses shaped like Google's (16 Dec 2026). Google's terms
// forbid storing its responses, so no recorded ones are kept.

func sgt(t *testing.T, hhmmss string) time.Time {
	t.Helper()
	hm, err := time.ParseInLocation("15:04:05", hhmmss, clock.SGT)
	require.NoError(t, err)
	return time.Date(2026, 12, 17, hm.Hour(), hm.Minute(), hm.Second(), 0, clock.SGT)
}

func loc(lat, lng float64) *routingpb.Location {
	return &routingpb.Location{LatLng: &latlng.LatLng{Latitude: lat, Longitude: lng}}
}

func walkStep(m int32, d time.Duration) *routingpb.RouteLegStep {
	return &routingpb.RouteLegStep{
		TravelMode: routingpb.RouteTravelMode_WALK, DistanceMeters: m, StaticDuration: durationpb.New(d),
		StartLocation: loc(1, 103), EndLocation: loc(1.001, 103.001),
	}
}

func rideStep(vehicle routingpb.TransitVehicle_TransitVehicleType, short, from, to string, dep, arr time.Time, m int32) *routingpb.RouteLegStep {
	return &routingpb.RouteLegStep{
		TravelMode:     routingpb.RouteTravelMode_TRANSIT,
		DistanceMeters: m,
		TransitDetails: &routingpb.RouteLegStepTransitDetails{
			StopDetails: &routingpb.RouteLegStepTransitDetails_TransitStopDetails{
				DepartureStop: &routingpb.TransitStop{Name: from, Location: loc(1.416819, 103.701088)},
				ArrivalStop:   &routingpb.TransitStop{Name: to, Location: loc(1.380301, 103.762314)},
				DepartureTime: timestamppb.New(dep),
				ArrivalTime:   timestamppb.New(arr),
			},
			TransitLine: &routingpb.TransitLine{NameShort: short, Vehicle: &routingpb.TransitVehicle{Type: vehicle}},
		},
	}
}

func route(steps ...*routingpb.RouteLegStep) *routingpb.Route {
	return &routingpb.Route{Legs: []*routingpb.RouteLeg{{Steps: steps}}}
}

// Sungei Gedong Camp to Changi Naval Base: walk (two steps), bus 975, walk,
// DT, walk, EW, walk, bus 35, walk.
func TestToItinerary_SungeiGedong(t *testing.T) {
	r := route(
		walkStep(612, 472*time.Second), walkStep(144, 124*time.Second),
		rideStep(routingpb.TransitVehicle_BUS, "975", "Aft Sg Gedong Camp", "Bt Panjang Stn/Blk 604", sgt(t, "10:23:03"), sgt(t, "11:07:47"), 16605),
		walkStep(228, 213*time.Second),
		rideStep(routingpb.TransitVehicle_SUBWAY, "DT", "Bukit Panjang", "Bugis", sgt(t, "11:13:52"), sgt(t, "11:39:27"), 15132),
		walkStep(166, 167*time.Second),
		rideStep(routingpb.TransitVehicle_SUBWAY, "EW", "Bugis", "Tanah Merah", sgt(t, "11:51:09"), sgt(t, "12:10:27"), 10836),
		walkStep(172, 147*time.Second),
		rideStep(routingpb.TransitVehicle_BUS, "35", "Tanah Merah Stn Exit 2", "Opp Changi Naval Base", sgt(t, "12:28:28"), sgt(t, "12:51:28"), 10649),
		walkStep(1021, 867*time.Second),
	)
	it, ok := toItinerary(r, core.Query{ArriveBy: sgt(t, "13:10:00")})
	require.True(t, ok)

	require.Equal(t, sgt(t, "10:13:07"), it.Start, "the first walk ends as bus 975 departs")
	require.Equal(t, sgt(t, "13:05:55"), it.End, "the last walk starts as bus 35 arrives")
	require.Equal(t, 2*time.Hour+52*time.Minute+48*time.Second, it.Duration)
	require.Equal(t, 3, it.Transfers)
	require.InDelta(t, 612+144+228+166+172+1021, it.WalkDistance, 0.01)
	require.Equal(t, "BUS:975:1.4168,103.7011>1.3803,103.7623|MRT:DT:1.4168,103.7011>1.3803,103.7623|MRT:EW:1.4168,103.7011>1.3803,103.7623|BUS:35:1.4168,103.7011>1.3803,103.7623", core.RouteKey(it))

	require.Len(t, it.Legs, 9, "two walk steps merged into one leg")
	first := it.Legs[0]
	require.Equal(t, core.LegWalk, first.Mode)
	require.InDelta(t, 756, first.Distance, 0.01)
	bus := it.Legs[1]
	require.Equal(t, core.Leg{
		Mode: core.LegBus, Transit: true, RouteShortName: "975",
		From:  core.Stop{Name: "Aft Sg Gedong Camp", LatLng: core.LatLng{Lat: 1.416819, Lng: 103.701088}},
		To:    core.Stop{Name: "Bt Panjang Stn/Blk 604", LatLng: core.LatLng{Lat: 1.380301, Lng: 103.762314}},
		Start: sgt(t, "10:23:03"), End: sgt(t, "11:07:47"), Distance: 16605,
	}, bus)
	require.Equal(t, clock.SGT, bus.Start.Location())
	transfer := it.Legs[2]
	require.Equal(t, sgt(t, "11:07:47"), transfer.Start, "a transfer walk starts as the ride before it arrives")
	require.Equal(t, sgt(t, "11:11:20"), transfer.End)
}

func TestToItinerary_LegModes(t *testing.T) {
	cases := map[routingpb.TransitVehicle_TransitVehicleType]string{
		routingpb.TransitVehicle_BUS:        core.LegBus,
		routingpb.TransitVehicle_SUBWAY:     core.LegMRT,
		routingpb.TransitVehicle_TRAM:       core.LegLRT,
		routingpb.TransitVehicle_METRO_RAIL: core.LegLRT,
		routingpb.TransitVehicle_FERRY:      "FERRY",
		routingpb.TransitVehicle_MONORAIL:   "MONORAIL",
	}
	for vehicle, want := range cases {
		it, ok := toItinerary(route(rideStep(vehicle, "X", "A", "B", sgt(t, "10:00:00"), sgt(t, "10:10:00"), 1000)), core.Query{})
		require.True(t, ok)
		require.Equal(t, want, it.Legs[0].Mode, vehicle.String())
	}
}

func TestToItinerary_LineNameWhenNoShortName(t *testing.T) {
	s := rideStep(routingpb.TransitVehicle_TRAM, "", "Punggol", "Oasis", sgt(t, "12:47:00"), sgt(t, "12:50:00"), 1500)
	s.TransitDetails.TransitLine.Name = "Punggol LRT"
	it, ok := toItinerary(route(s), core.Query{})
	require.True(t, ok)
	require.Equal(t, "Punggol LRT", it.Legs[0].RouteShortName)
}

// A walk-only route has no times of its own; the query's time anchors it.
func TestToItinerary_WalkOnly(t *testing.T) {
	r := route(walkStep(400, 5*time.Minute), walkStep(100, time.Minute))

	it, ok := toItinerary(r, core.Query{ArriveBy: sgt(t, "13:00:00")})
	require.True(t, ok)
	require.Equal(t, sgt(t, "12:54:00"), it.Start)
	require.Equal(t, sgt(t, "13:00:00"), it.End)
	require.Equal(t, core.WalkOnlyKey, core.RouteKey(it))

	it, ok = toItinerary(r, core.Query{DepartAt: sgt(t, "13:00:00")})
	require.True(t, ok)
	require.Equal(t, sgt(t, "13:06:00"), it.End)
}

func TestToItinerary_RideWithoutTimesDropped(t *testing.T) {
	s := rideStep(routingpb.TransitVehicle_BUS, "35", "A", "B", sgt(t, "10:00:00"), sgt(t, "10:10:00"), 1000)
	s.TransitDetails.StopDetails.ArrivalTime = nil
	resp := &routingpb.ComputeRoutesResponse{Routes: []*routingpb.Route{
		route(s),
		route(rideStep(routingpb.TransitVehicle_BUS, "35", "A", "B", sgt(t, "10:00:00"), sgt(t, "10:10:00"), 1000)),
	}}
	require.Len(t, toItineraries(resp, core.Query{}), 1)
}

func TestRequest(t *testing.T) {
	from, to := core.LatLng{Lat: 1.4, Lng: 103.7}, core.LatLng{Lat: 1.3, Lng: 104}
	all := core.Modes{Bus: true, MRT: true, LRT: true}

	req := request(core.Query{From: from, To: to, ArriveBy: sgt(t, "13:10:00"), Modes: all})
	require.Equal(t, routingpb.RouteTravelMode_TRANSIT, req.GetTravelMode())
	require.True(t, req.GetComputeAlternativeRoutes())
	require.Equal(t, sgt(t, "13:10:00").Unix(), req.GetArrivalTime().GetSeconds())
	require.Nil(t, req.GetDepartureTime())
	require.Nil(t, req.GetTransitPreferences(), "all modes: Google's default")
	require.InDelta(t, 1.4, req.GetOrigin().GetLocation().GetLatLng().GetLatitude(), 1e-9)

	req = request(core.Query{From: from, To: to, DepartAt: sgt(t, "10:14:00"), Modes: core.Modes{Bus: true, LRT: true}})
	require.Nil(t, req.GetArrivalTime())
	require.Equal(t, sgt(t, "10:14:00").Unix(), req.GetDepartureTime().GetSeconds())
	require.Equal(t, []routingpb.TransitPreferences_TransitTravelMode{
		routingpb.TransitPreferences_BUS, routingpb.TransitPreferences_LIGHT_RAIL,
	}, req.GetTransitPreferences().GetAllowedTravelModes())
}

func withLine(s *routingpb.RouteLegStep, encoded string) *routingpb.RouteLegStep {
	s.Polyline = &routingpb.Polyline{PolylineType: &routingpb.Polyline_EncodedPolyline{EncodedPolyline: encoded}}
	return s
}

// A walk merged from two steps keeps both steps' lines, in order.
func TestToItinerary_Paths(t *testing.T) {
	r := route(
		withLine(walkStep(100, time.Minute), "walk1"),
		withLine(walkStep(200, 2*time.Minute), "walk2"),
		withLine(rideStep(routingpb.TransitVehicle_BUS, "158", "A", "B", sgt(t, "10:00:00"), sgt(t, "10:20:00"), 3000), "bus"),
		walkStep(50, time.Minute), // no line
	)

	it, ok := toItinerary(r, query())
	require.True(t, ok)
	require.Len(t, it.Legs, 3)
	require.Equal(t, []string{"walk1", "walk2"}, it.Legs[0].Path)
	require.Equal(t, []string{"bus"}, it.Legs[1].Path)
	require.Nil(t, it.Legs[2].Path)
}
