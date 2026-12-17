package lta_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/lta"
)

// server serves files from testdata by path, counting calls; status, if
// set, is returned instead.
type server struct {
	files  map[string]string // path -> testdata file
	status int
	calls  atomic.Int32
	query  atomic.Value // the last request's query string
}

func newClient(t *testing.T, s *server) (*lta.Client, *clock.Fake) {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.calls.Add(1)
		s.query.Store(r.URL.RawQuery)
		if r.Header.Get("AccountKey") != "test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if s.status != 0 {
			w.WriteHeader(s.status)
			return
		}
		body, err := os.ReadFile("testdata/" + s.files[r.URL.Path])
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(ts.Close)
	c := lta.New("test-key")
	c.BaseURL = ts.URL + "/"
	fake := clock.NewFake(time.Date(2026, 12, 17, 14, 30, 0, 0, clock.SGT))
	c.Clock = fake
	return c, fake
}

func TestNext(t *testing.T) {
	s := &server{files: map[string]string{"/v3/BusArrival": "bus_arrival_158.json"}}
	c, _ := newClient(t, s)
	etas, err := c.Next(context.Background(), "62071", "158")
	require.NoError(t, err)
	sgt := func(hh, mm, ss int) time.Time { return time.Date(2026, 12, 17, hh, mm, ss, 0, clock.SGT) }
	assert.Equal(t, []core.BusETA{
		{At: sgt(14, 38, 48), Live: true},
		{At: sgt(14, 50, 24), Live: true},
		{At: sgt(15, 8, 27), Live: true},
	}, etas)
	assert.Equal(t, "BusStopCode=62071&ServiceNo=158", s.query.Load())
}

func TestNext_ServiceNotRunning(t *testing.T) {
	c, _ := newClient(t, &server{files: map[string]string{"/v3/BusArrival": "bus_arrival_158.json"}})
	etas, err := c.Next(context.Background(), "62071", "999") // LTA answers Services: [] for it
	require.NoError(t, err)
	assert.Empty(t, etas)
}

func TestNext_BlankLaterBusesAndScheduleTimes(t *testing.T) {
	body := `{"Services":[{"ServiceNo":"150","NextBus":{"EstimatedArrival":"2024-08-14T16:55:22+08:00","Monitored":0},` +
		`"NextBus2":{"EstimatedArrival":"","Monitored":0},"NextBus3":{"EstimatedArrival":"","Monitored":0}}]}`
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
	t.Cleanup(ts.Close)
	c := lta.New("k")
	c.BaseURL = ts.URL + "/"
	etas, err := c.Next(context.Background(), "82009", "150")
	require.NoError(t, err)
	require.Len(t, etas, 1, "the last bus of the night: NextBus2 and 3 are blank")
	assert.False(t, etas[0].Live, "Monitored 0: from the schedule")
}

func TestStatus_Normal(t *testing.T) {
	c, _ := newClient(t, &server{files: map[string]string{"/TrainServiceAlerts": "train_alerts_normal.json"}})
	st, err := c.Status(context.Background())
	require.NoError(t, err)
	assert.Equal(t, core.TrainStatus{}, st)
}

func TestStatus_Disrupted(t *testing.T) {
	c, _ := newClient(t, &server{files: map[string]string{"/TrainServiceAlerts": "train_alerts_disrupted.json"}})
	st, err := c.Status(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []core.TrainDisruption{
		{Line: "NEL", Stations: []string{"NE1", "NE3", "NE4", "NE5", "NE6"}},
		{Line: "CCL", Stations: []string{"CE1", "CE2"}},
	}, st.Disruptions)
	require.Len(t, st.Messages, 1)
	assert.Contains(t, st.Messages[0], "NEL - No train service")
}

func TestStatus_CachedForAMinute(t *testing.T) {
	s := &server{files: map[string]string{"/TrainServiceAlerts": "train_alerts_normal.json"}}
	c, fake := newClient(t, s)
	ctx := context.Background()
	for range 3 {
		_, err := c.Status(ctx)
		require.NoError(t, err)
	}
	assert.Equal(t, int32(1), s.calls.Load())
	fake.Advance(time.Minute)
	_, err := c.Status(ctx)
	require.NoError(t, err)
	assert.Equal(t, int32(2), s.calls.Load())
}

func TestErrors(t *testing.T) {
	s := &server{status: http.StatusServiceUnavailable}
	c, _ := newClient(t, s)
	_, err := c.Next(context.Background(), "62071", "158")
	var apiErr *lta.APIError
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, http.StatusServiceUnavailable, apiErr.Status)
	assert.Equal(t, int32(2), s.calls.Load(), "a 5xx is retried once")

	_, err = c.Status(context.Background())
	require.Error(t, err)
	s.status = 0
	s.files = map[string]string{"/TrainServiceAlerts": "train_alerts_normal.json"}
	_, err = c.Status(context.Background())
	require.NoError(t, err, "a failure is not cached")

	c.Key = "wrong"
	_, err = c.Next(context.Background(), "62071", "158")
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, http.StatusUnauthorized, apiErr.Status)
}
