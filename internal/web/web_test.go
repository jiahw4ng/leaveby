package web_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/web"
)

const (
	userID    = 42
	messageID = 7
	goodData  = "signed-for-42"
)

func sgt(hh, mm int) time.Time { return time.Date(2026, 12, 16, hh, mm, 0, 0, clock.SGT) }

var chosen = bot.MapRoute{
	From:     core.Place{Name: "BARTLEY MRT STATION (CC12)", LatLng: core.LatLng{Lat: 1.3428, Lng: 103.8797}},
	To:       core.Place{Name: "OASIS LRT STATION (PE6)", LatLng: core.LatLng{Lat: 1.4024, Lng: 103.9126}},
	ArriveBy: sgt(13, 0),
	Fare:     core.Fare{Cents: 186, Approx: true},
	HasFare:  true,
	Itinerary: core.Itinerary{Start: sgt(12, 17), End: sgt(12, 55), WalkDistance: 499.6, Transfers: 1, Legs: []core.Leg{
		{
			Mode: core.LegWalk, From: core.Stop{LatLng: core.LatLng{Lat: 1.3428, Lng: 103.8797}},
			To: core.Stop{LatLng: core.LatLng{Lat: 1.343, Lng: 103.88}}, Start: sgt(12, 17), End: sgt(12, 20),
			Distance: 249.6, Path: []string{"a", "b"},
		},
		{
			Mode: core.LegBus, Transit: true, RouteShortName: "158",
			From:         core.Stop{Code: "62071", Name: "Bartley Stn", LatLng: core.LatLng{Lat: 1.343, Lng: 103.88}},
			To:           core.Stop{Code: "62139", Name: "Opp Blk 1", LatLng: core.LatLng{Lat: 1.36, Lng: 103.89}},
			Intermediate: []core.Stop{{Code: "62081", Name: "Blk 2", LatLng: core.LatLng{Lat: 1.35, Lng: 103.885}}},
			Start:        sgt(12, 20), End: sgt(12, 30), Distance: 3200, Path: []string{"c"},
		},
	}},
}

// fakeRoutes has the chosen route for userID's messageID.
type fakeRoutes struct{ fail bool }

func (f fakeRoutes) ChosenRoute(_ context.Context, telegramID int64, msgID int) (bot.MapRoute, bool, error) {
	if f.fail {
		return bot.MapRoute{}, false, errors.New("store down")
	}
	return chosen, telegramID == userID && msgID == messageID, nil
}

func verify(initData string) (int64, error) {
	if initData == goodData {
		return userID, nil
	}
	return 0, errors.New("wrong hash")
}

func newServer(routes web.Routes) http.Handler {
	s := &web.Server{Routes: routes, Verify: verify, BrowserKey: "browser-key&x", Log: slog.New(slog.DiscardHandler)}
	return s.Handler()
}

func get(t *testing.T, h http.Handler, path, auth string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRoute(t *testing.T) {
	rec := get(t, newServer(fakeRoutes{}), "/api/route?m=7", "tma "+goodData)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	require.JSONEq(t, `{
		"from": {"name": "BARTLEY MRT STATION (CC12)", "lat": 1.3428, "lng": 103.8797},
		"to": {"name": "OASIS LRT STATION (PE6)", "lat": 1.4024, "lng": 103.9126},
		"leave": "12:17", "arrive": "12:55", "arrive_by": "13:00",
		"walk_m": 500, "transfers": 1, "fare": {"cents": 186, "approx": true},
		"legs": [
			{"mode": "walk", "from": {"lat": 1.3428, "lng": 103.8797}, "to": {"lat": 1.343, "lng": 103.88},
			 "start": "12:17", "end": "12:20", "distance_m": 250, "path": ["a", "b"]},
			{"mode": "bus", "line": "158",
			 "from": {"name": "Bartley Stn", "lat": 1.343, "lng": 103.88},
			 "to": {"name": "Opp Blk 1", "lat": 1.36, "lng": 103.89},
			 "stops": [{"name": "Blk 2", "lat": 1.35, "lng": 103.885}],
			 "start": "12:20", "end": "12:30", "distance_m": 3200, "path": ["c"]}
		]
	}`, rec.Body.String())
}

func TestRoute_Refusals(t *testing.T) {
	h := newServer(fakeRoutes{})
	for name, tc := range map[string]struct {
		path, auth string
		want       int
	}{
		"no launch data":    {"/api/route?m=7", "", http.StatusUnauthorized},
		"other scheme":      {"/api/route?m=7", "Bearer " + goodData, http.StatusUnauthorized},
		"bad launch data":   {"/api/route?m=7", "tma forged", http.StatusUnauthorized},
		"no message ID":     {"/api/route", "tma " + goodData, http.StatusBadRequest},
		"bad message ID":    {"/api/route?m=x", "tma " + goodData, http.StatusBadRequest},
		"route not shown":   {"/api/route?m=8", "tma " + goodData, http.StatusNotFound},
		"POST not served":   {"/api/route?m=7", "tma " + goodData, http.StatusMethodNotAllowed},
		"unknown path":      {"/api/other", "tma " + goodData, http.StatusNotFound},
		"health check open": {"/healthz", "", http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			method := http.MethodGet
			if name == "POST not served" {
				method = http.MethodPost
			}
			req := httptest.NewRequestWithContext(t.Context(), method, tc.path, nil)
			if tc.auth != "" {
				req.Header.Set("Authorization", tc.auth)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			require.Equal(t, tc.want, rec.Code, rec.Body.String())
		})
	}
}

func TestRoute_StoreFails(t *testing.T) {
	rec := get(t, newServer(fakeRoutes{fail: true}), "/api/route?m=7", "tma "+goodData)
	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.NotContains(t, rec.Body.String(), "store down", "no internals leak")
}

func TestMapPage(t *testing.T) {
	rec := get(t, newServer(fakeRoutes{}), "/map?m=7", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "text/html; charset=utf-8", rec.Header().Get("Content-Type"))
	body := rec.Body.String()
	require.Contains(t, body, "telegram-web-app.js")
	require.Contains(t, body, `<meta name="maps-key" content="browser-key&amp;x">`, "the key, escaped")
}

func TestAssets(t *testing.T) {
	h := newServer(fakeRoutes{})
	page := get(t, h, "/map?m=7", "").Body.String()
	src := regexp.MustCompile(`src="(/assets/[^"]+\.js)"`).FindStringSubmatch(page)
	require.NotNil(t, src, "the page loads its script from /assets/")

	rec := get(t, h, src[1], "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Header().Get("Content-Type"), "javascript")
	require.Contains(t, rec.Header().Get("Cache-Control"), "immutable")

	rec = get(t, h, "/assets/missing.js", "")
	require.Equal(t, http.StatusNotFound, rec.Code)
	require.Empty(t, rec.Header().Get("Cache-Control"), "a miss is not cached for good")
}

func TestServe_StopsWhenCancelled(t *testing.T) {
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- web.Serve(ctx, ln, newServer(fakeRoutes{})) }()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+ln.Addr().String()+"/healthz", nil)
	require.NoError(t, err)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	require.Equal(t, "ok\n", string(body))

	cancel()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return")
	}
}

// The JSON field names are what frontend/src/types.ts reads.
func TestRoute_FieldNames(t *testing.T) {
	rec := get(t, newServer(fakeRoutes{}), "/api/route?m=7", "tma "+goodData)
	var got map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	require.ElementsMatch(t, []string{"from", "to", "leave", "arrive", "arrive_by", "legs", "walk_m", "transfers", "fare"}, keys(got))
}

func TestRoute_FareUnknown(t *testing.T) {
	r := chosen
	r.HasFare = false
	rec := get(t, newServer(oneRoute{r}), "/api/route?m=7", "tma "+goodData)
	var got map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	require.NotContains(t, got, "fare")
}

// oneRoute has r for every user and message.
type oneRoute struct{ r bot.MapRoute }

func (o oneRoute) ChosenRoute(context.Context, int64, int) (bot.MapRoute, bool, error) {
	return o.r, true, nil
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
