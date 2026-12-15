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

	"github.com/samber/lo"
)

// The adapter rules from the design: a 5-second timeout per call, one retry
// after a short backoff for timeouts and 5xx, never a retry for other 4xx,
// and one retry with a new token after a 401.
const (
	callTimeout  = 5 * time.Second
	retryBackoff = 300 * time.Millisecond
)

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
	body, err := c.getRetrying(ctx, path, q)
	if err != nil {
		return nil, err
	}
	c.record(kind, q, body)
	return body, nil
}

// getRetrying makes the request, and once more after a backoff if it failed
// in a way that may pass (timeout or 5xx).
func (c *Client) getRetrying(ctx context.Context, path string, q url.Values) ([]byte, error) {
	body, err := c.getAuthorised(ctx, path, q)
	if !retryable(ctx, err) {
		return body, err
	}
	if err := sleep(ctx, retryBackoff); err != nil {
		return nil, err
	}
	return c.getAuthorised(ctx, path, q)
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

// getOnce makes one authorised GET. OneMap takes the bare token in the
// Authorization header, with no "Bearer" prefix.
func (c *Client) getOnce(ctx context.Context, path string, q url.Values, tok string) ([]byte, error) {
	status, body, err := c.do(ctx, http.MethodGet, path+"?"+q.Encode(), nil, func(r *http.Request) {
		r.Header.Set("Authorization", tok)
	})
	if err != nil {
		return nil, fmt.Errorf("onemap: %s: %w", path, err)
	}
	if status != http.StatusOK {
		return nil, &APIError{Status: status, Message: errorMessage(status, body)}
	}
	return body, nil
}

// do sends one request with the call timeout and reads the whole response.
func (c *Client) do(ctx context.Context, method, pathAndQuery string, body io.Reader, prepare func(*http.Request)) (status int, raw []byte, err error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+pathAndQuery, body)
	if err != nil {
		return 0, nil, err
	}
	prepare(req)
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

// retryable reports whether a failed request is worth one more try: a
// timeout or a server error, while the caller still wants an answer.
func retryable(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil {
		return false
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Status >= 500
	}
	return isTimeout(err)
}

func isStatus(err error, status int) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == status
}

func isTimeout(err error) bool {
	var t interface{ Timeout() bool }
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &t) && t.Timeout())
}

// sleep waits for d, or returns early with the context's error.
func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
