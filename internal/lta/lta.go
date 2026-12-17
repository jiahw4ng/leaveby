// Package lta reads live data from LTA DataMall for rechecks (design:
// Rechecks): bus arrivals at a stop (Bus Arrival v3) and train service
// alerts. It implements core.BusArrivals and core.TrainAlerts.
//
// Train service alerts are cached for a minute and shared by every trip;
// bus arrivals are not cached, since LTA updates them every 20 seconds.
package lta

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/go-retryablehttp"
	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/clock"
	"github.com/jiahw4ng/leaveby/internal/core"
)

var (
	_ core.BusArrivals = (*Client)(nil)
	_ core.TrainAlerts = (*Client)(nil)
)

// DefaultBaseURL is DataMall's API root.
const DefaultBaseURL = "https://datamall2.mytransport.sg/ltaodataservice/"

// The adapter rules from the design: a 5-second timeout per call, one retry
// after 300 ms for failures that may pass, and train alerts cached for 60
// seconds.
const (
	callTimeout   = 5 * time.Second
	retryBackoff  = 300 * time.Millisecond
	maxRetries    = 1
	trainCacheFor = time.Minute
)

// Client calls DataMall. It is safe for concurrent use.
type Client struct {
	BaseURL string
	Key     string // the DataMall AccountKey
	HTTP    *retryablehttp.Client
	Clock   clock.Clock // for the train alerts cache

	mu       sync.Mutex
	trains   core.TrainStatus
	trainsAt time.Time // when trains was fetched; zero for never
}

// New returns a client with the DataMall account key.
func New(key string) *Client {
	return &Client{BaseURL: DefaultBaseURL, Key: key, HTTP: newHTTPClient(), Clock: clock.Real{}}
}

// newHTTPClient retries network errors, 429 and 5xx once, after a fixed
// 300 ms (the library's backoff would obey Retry-After unbounded), and logs
// nothing.
func newHTTPClient() *retryablehttp.Client {
	c := retryablehttp.NewClient()
	c.HTTPClient.Timeout = callTimeout
	c.RetryMax = maxRetries
	c.Backoff = func(_, _ time.Duration, _ int, _ *http.Response) time.Duration { return retryBackoff }
	c.Logger = nil
	c.ErrorHandler = retryablehttp.PassthroughErrorHandler
	return c
}

// APIError is an unsuccessful DataMall response.
type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string { return fmt.Sprintf("lta: HTTP %d: %s", e.Status, e.Body) }

// maxErrorBody is how much of an error response an APIError keeps.
const maxErrorBody = 200

// get calls a DataMall endpoint and decodes its JSON answer into v.
func (c *Client) get(ctx context.Context, path string, q url.Values, v any) error {
	u := c.BaseURL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := retryablehttp.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("AccountKey", c.Key)
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("lta: %s: %w", path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("lta: %s: %w", path, err)
	}
	if resp.StatusCode != http.StatusOK {
		return &APIError{Status: resp.StatusCode, Body: string(body[:min(len(body), maxErrorBody)])}
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("lta: %s: %w", path, err)
	}
	return nil
}

// Next implements core.BusArrivals: the next buses of service at stopCode,
// soonest first. A service not running gets no entry from LTA at all, so it
// returns no ETAs and no error.
func (c *Client) Next(ctx context.Context, stopCode, service string) ([]core.BusETA, error) {
	var r busArrivalResponse
	if err := c.get(ctx, "v3/BusArrival", url.Values{"BusStopCode": {stopCode}, "ServiceNo": {service}}, &r); err != nil {
		return nil, err
	}
	svc, ok := lo.Find(r.Services, func(s busService) bool { return s.ServiceNo == service })
	if !ok {
		return nil, nil
	}
	var etas []core.BusETA
	for _, b := range []nextBus{svc.NextBus, svc.NextBus2, svc.NextBus3} {
		if b.EstimatedArrival == "" { // NextBus2 and 3 are blank when no more buses run
			continue
		}
		at, err := time.Parse(time.RFC3339, b.EstimatedArrival)
		if err != nil {
			return nil, fmt.Errorf("lta: bus arrival time %q: %w", b.EstimatedArrival, err)
		}
		etas = append(etas, core.BusETA{At: at.In(clock.SGT), Live: b.Monitored == 1})
	}
	return etas, nil
}

type busArrivalResponse struct {
	Services []busService `json:"Services"`
}

type busService struct {
	ServiceNo string  `json:"ServiceNo"`
	NextBus   nextBus `json:"NextBus"`
	NextBus2  nextBus `json:"NextBus2"`
	NextBus3  nextBus `json:"NextBus3"`
}

type nextBus struct {
	EstimatedArrival string  `json:"EstimatedArrival"`
	Monitored        flexInt `json:"Monitored"`
}

// Status implements core.TrainAlerts, from a copy at most a minute old. A
// failed fetch is not cached, so the next call tries again.
func (c *Client) Status(ctx context.Context) (core.TrainStatus, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.Clock.Now()
	if !c.trainsAt.IsZero() && now.Sub(c.trainsAt) < trainCacheFor {
		return c.trains, nil
	}
	var r trainAlertsResponse
	if err := c.get(ctx, "TrainServiceAlerts", nil, &r); err != nil {
		return core.TrainStatus{}, err
	}
	c.trains, c.trainsAt = r.Value.status(), now
	return c.trains, nil
}

type trainAlertsResponse struct {
	Value trainAlerts `json:"value"`
}

type trainAlerts struct {
	Status           flexInt `json:"Status"`
	AffectedSegments []struct {
		Line     string `json:"Line"`
		Stations string `json:"Stations"` // "NE1,NE3,NE4"
	} `json:"AffectedSegments"`
	Message []struct {
		Content string `json:"Content"`
	} `json:"Message"`
}

// majorDisruption is Train Service Alerts' Status for disrupted service or
// major delays; 1 is normal service or minor delays.
const majorDisruption = 2

func (a trainAlerts) status() core.TrainStatus {
	var s core.TrainStatus
	if a.Status == majorDisruption {
		for _, seg := range a.AffectedSegments {
			stations := lo.FilterMap(strings.Split(seg.Stations, ","), func(code string, _ int) (string, bool) {
				code = strings.TrimSpace(code)
				return code, code != ""
			})
			s.Disruptions = append(s.Disruptions, core.TrainDisruption{Line: strings.TrimSpace(seg.Line), Stations: stations})
		}
	}
	for _, m := range a.Message {
		if m.Content != "" {
			s.Messages = append(s.Messages, m.Content)
		}
	}
	return s
}

// flexInt reads a number LTA sends either bare or quoted.
type flexInt int

func (f *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return fmt.Errorf("lta: number %s: %w", b, err)
	}
	*f = flexInt(n)
	return nil
}
