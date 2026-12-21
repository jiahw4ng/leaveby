package google

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"time"

	routing "cloud.google.com/go/maps/routing/apiv2"
	"github.com/googleapis/gax-go/v2"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	// callTimeout bounds one Plan call, retry included. Google answered in
	// 0.1-0.3 s in live tests.
	callTimeout = 10 * time.Second
	// retryPause is the wait before the one retry.
	retryPause = 300 * time.Millisecond
)

// Client plans routes with Google Routes API. It is safe for concurrent use.
type Client struct {
	// Polylines asks Google for each step's line, which fills core.Leg.Path
	// for the route map. Set it before the first Plan.
	Polylines bool

	routes *routing.RoutesClient
	calls  atomic.Int64
}

// New returns a client authenticating with apiKey. API keys work only over
// REST, so it uses the REST client. opts are for tests (option.WithEndpoint).
func New(ctx context.Context, apiKey string, opts ...option.ClientOption) (*Client, error) {
	if apiKey == "" {
		return nil, errors.New("google: no API key")
	}
	rc, err := routing.NewRoutesRESTClient(ctx, append([]option.ClientOption{option.WithAPIKey(apiKey)}, opts...)...)
	if err != nil {
		return nil, err
	}
	rc.CallOptions.ComputeRoutes = []gax.CallOption{
		gax.WithRetry(func() gax.Retryer { return &retryOnce{} }),
	}
	return &Client{routes: rc}, nil
}

// Close releases the client's connections.
func (c *Client) Close() error { return c.routes.Close() }

// Calls returns how many routing requests the client has sent, retries not
// counted. cmd/try prints it; billing is per request.
func (c *Client) Calls() int64 { return c.calls.Load() }

// retryOnce retries a request once after a transient failure: a 5xx, a
// gRPC Unavailable, or a network error. Client errors and quota errors (429)
// are not retried: the answer would be the same.
type retryOnce struct{ retried bool }

func (r *retryOnce) Retry(err error) (time.Duration, bool) {
	if r.retried || !transient(err) {
		return 0, false
	}
	r.retried = true
	return retryPause, true
}

func transient(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var herr *googleapi.Error
	if errors.As(err, &herr) {
		return herr.Code >= http.StatusInternalServerError
	}
	if st, ok := status.FromError(err); ok {
		return st.Code() == codes.Unavailable
	}
	return true // no response at all: a network error
}
