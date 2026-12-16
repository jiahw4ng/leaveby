package onemap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/hashicorp/go-retryablehttp"
	"github.com/samber/lo"
)

// The adapter rules from the design: a 5-second timeout per call, and one
// retry after a short backoff for failures that may pass (network errors,
// timeouts, 5xx). go-retryablehttp does the retrying; the one OneMap-specific
// rule, a retry with a new token after a 401, is getAuthorised's.
const (
	callTimeout  = 5 * time.Second
	retryBackoff = 300 * time.Millisecond
	maxRetries   = 1
)

// newHTTPClient returns the retrying HTTP client every OneMap call goes
// through.
//
// Its retry policy is the library's default: network errors, 429 and 5xx
// (except 501), but never other 4xx. Two defaults are changed: the backoff is
// a fixed 300 ms, because the library's would obey any Retry-After header
// unbounded and could stall a search for minutes; and the logger is off,
// because it would print every request.
func newHTTPClient() *retryablehttp.Client {
	c := retryablehttp.NewClient()
	c.HTTPClient.Timeout = callTimeout // per attempt, not across retries
	c.RetryMax = maxRetries
	c.Backoff = func(_, _ time.Duration, _ int, _ *http.Response) time.Duration { return retryBackoff }
	c.Logger = nil
	// Return the last response instead of a "giving up" error, so a final 5xx
	// still becomes an APIError with OneMap's message.
	c.ErrorHandler = retryablehttp.PassthroughErrorHandler
	return c
}

// APIError is an unsuccessful OneMap response. Message is OneMap's own
// "error" or "message" text, e.g. "numItineraries must be between 1 and 3
// (inclusive)." for a 400.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("onemap: HTTP %d: %s", e.Status, e.Message) }

// get calls a OneMap GET endpoint and returns the body of a 200 response.
func (c *Client) get(ctx context.Context, kind, path string, q url.Values) ([]byte, error) {
	body, err := c.getAuthorised(ctx, path, q)
	if err != nil {
		return nil, err
	}
	c.record(kind, q, body)
	return body, nil
}

// getAuthorised makes the request with the current token, and once more with
// a new token if OneMap rejects it (it may have expired early or been
// revoked).
func (c *Client) getAuthorised(ctx context.Context, path string, q url.Values) ([]byte, error) {
	tok, err := c.validToken(ctx)
	if err != nil {
		return nil, err
	}
	body, err := c.getOnce(ctx, path, q, tok)
	if !isStatus(err, http.StatusUnauthorized) {
		return body, err
	}
	if tok, err = c.refreshToken(ctx, tok); err != nil {
		return nil, err
	}
	return c.getOnce(ctx, path, q, tok)
}

// getOnce makes one authorised GET, retried by the HTTP client as needed.
// OneMap takes the bare token in the Authorization header, with no "Bearer"
// prefix.
func (c *Client) getOnce(ctx context.Context, path string, q url.Values, tok string) ([]byte, error) {
	status, body, err := c.do(ctx, http.MethodGet, path+"?"+q.Encode(), nil, http.Header{"Authorization": {tok}})
	if err != nil {
		return nil, fmt.Errorf("onemap: %s: %w", path, err)
	}
	if status != http.StatusOK {
		return nil, &APIError{Status: status, Message: errorMessage(status, body)}
	}
	return body, nil
}

// do sends one request through the retrying client and reads the whole
// response. body may be nil; the client rewinds it for a retry.
func (c *Client) do(ctx context.Context, method, pathAndQuery string, body []byte, header http.Header) (status int, raw []byte, err error) {
	req, err := retryablehttp.NewRequestWithContext(ctx, method, c.BaseURL+pathAndQuery, body)
	if err != nil {
		return 0, nil, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err = io.ReadAll(resp.Body)
	return resp.StatusCode, raw, err
}

// errorMessage extracts OneMap's error text: routing errors use "error",
// auth failures use "message".
func errorMessage(status int, body []byte) string {
	var e struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &e) // a non-JSON body just falls through to the status text
	return lo.CoalesceOrEmpty(e.Error, e.Message, http.StatusText(status))
}

func isStatus(err error, status int) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == status
}
