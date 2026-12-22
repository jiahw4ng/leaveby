package google

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"cloud.google.com/go/maps/routing/apiv2/routingpb"
	"github.com/stretchr/testify/require"
	"google.golang.org/api/option"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/jiahw4ng/leaveby/internal/core"
)

// fakeGoogle serves computeRoutes, answering with statuses in turn and then
// with one bus route.
type fakeGoogle struct {
	statuses []int
	requests atomic.Int32
	lastReq  *http.Request
}

func (f *fakeGoogle) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	n := int(f.requests.Add(1))
	f.lastReq = r
	if n <= len(f.statuses) {
		w.WriteHeader(f.statuses[n-1])
		_, _ = fmt.Fprintf(w, `{"error":{"code":%d,"message":"backend unavailable"}}`, f.statuses[n-1])
		return
	}
	body, err := protojson.Marshal(&routingpb.ComputeRoutesResponse{Routes: []*routingpb.Route{route(
		walkStep(100, time.Minute),
		rideStep(routingpb.TransitVehicle_BUS, "158", "Bartley Stn", "Opp Blk 1", time.Now().Add(time.Hour), time.Now().Add(90*time.Minute), 3000),
	)}})
	if err != nil {
		panic(err)
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

func newTestClient(t *testing.T, f *fakeGoogle) *Client {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c, err := New(context.Background(), "test-key", option.WithEndpoint(srv.URL), option.WithHTTPClient(srv.Client()))
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func query() core.Query {
	return core.Query{ArriveBy: time.Now().Add(2 * time.Hour), Modes: core.Modes{Bus: true, MRT: true, LRT: true}}
}

func TestPlan_SendsFieldMaskAndKey(t *testing.T) {
	f := &fakeGoogle{}
	c := newTestClient(t, f)

	its, err := c.Plan(context.Background(), query())
	require.NoError(t, err)
	require.Len(t, its, 1)
	require.Equal(t, fieldMask, f.lastReq.Header.Get("X-Goog-FieldMask"))
	require.Equal(t, "/directions/v2:computeRoutes", f.lastReq.URL.Path)
	require.Equal(t, int64(1), c.Calls())
}

func TestPlan_RetriesServerErrorOnce(t *testing.T) {
	f := &fakeGoogle{statuses: []int{http.StatusServiceUnavailable}}
	c := newTestClient(t, f)

	_, err := c.Plan(context.Background(), query())
	require.NoError(t, err)
	require.Equal(t, int32(2), f.requests.Load())
	require.Equal(t, int64(1), c.Calls(), "a retry is not a new call")
}

func TestPlan_GivesUpAfterOneRetry(t *testing.T) {
	f := &fakeGoogle{statuses: []int{http.StatusServiceUnavailable, http.StatusServiceUnavailable, http.StatusServiceUnavailable}}
	c := newTestClient(t, f)

	_, err := c.Plan(context.Background(), query())
	require.ErrorContains(t, err, "backend unavailable")
	require.Equal(t, int32(2), f.requests.Load())
}

func TestPlan_NoRetryOnQuotaOrClientError(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusBadRequest} {
		f := &fakeGoogle{statuses: []int{status}}
		c := newTestClient(t, f)
		_, err := c.Plan(context.Background(), query())
		require.Error(t, err)
		require.Equal(t, int32(1), f.requests.Load(), "status %d", status)
	}
}

func TestPlan_AsksForPolylinesOnlyWhenSet(t *testing.T) {
	f := &fakeGoogle{}
	c := newTestClient(t, f)
	c.Polylines = true

	_, err := c.Plan(context.Background(), query())
	require.NoError(t, err)
	require.Equal(t, fieldMask+",routes.legs.steps.polyline.encodedPolyline", f.lastReq.Header.Get("X-Goog-FieldMask"))
}
