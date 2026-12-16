package onemap

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// fakeOneMap serves getToken and one GET endpoint, /x, whose responses the
// test scripts in order. Tokens are "tok1", "tok2", ... in issue order.
type fakeOneMap struct {
	tokensIssued atomic.Int32
	calls        atomic.Int32
	// respond answers the n-th call (from 1) to /x, given the token sent.
	respond func(n int32, token string) (status int, body string)
}

func (f *fakeOneMap) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api/auth/post/getToken":
		n := f.tokensIssued.Add(1)
		expiry := time.Now().Add(72 * time.Hour).Unix()
		fmt.Fprintf(w, `{"access_token":"tok%d","expiry_timestamp":"%s"}`, n, strconv.FormatInt(expiry, 10))
	case "/x":
		status, body := f.respond(f.calls.Add(1), r.Header.Get("Authorization"))
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	default:
		http.NotFound(w, r)
	}
}

func newTestClient(t *testing.T, f *fakeOneMap) *Client {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c := New("user@example.com", "password123", nil)
	c.BaseURL = srv.URL
	return c
}

func TestGet_RetriesServerErrorOnce(t *testing.T) {
	f := &fakeOneMap{respond: func(n int32, _ string) (int, string) {
		if n == 1 {
			return http.StatusBadGateway, `{"error":"upstream down"}`
		}
		return http.StatusOK, `{"ok":true}`
	}}
	body, err := newTestClient(t, f).get(context.Background(), "x", "/x", url.Values{})
	require.NoError(t, err)
	require.JSONEq(t, `{"ok":true}`, string(body))
	require.EqualValues(t, 2, f.calls.Load())
}

func TestGet_GivesUpAfterOneRetry(t *testing.T) {
	f := &fakeOneMap{respond: func(int32, string) (int, string) {
		return http.StatusServiceUnavailable, `{"error":"maintenance"}`
	}}
	_, err := newTestClient(t, f).get(context.Background(), "x", "/x", url.Values{})
	require.EqualValues(t, 2, f.calls.Load())
	var apiErr *APIError
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, http.StatusServiceUnavailable, apiErr.Status)
	require.Equal(t, "maintenance", apiErr.Message, "OneMap's message survives the retries")
}

func TestGet_NoRetryOnClientError(t *testing.T) {
	f := &fakeOneMap{respond: func(int32, string) (int, string) {
		return http.StatusBadRequest, `{"error":"numItineraries must be between 1 and 3 (inclusive)."}`
	}}
	_, err := newTestClient(t, f).get(context.Background(), "x", "/x", url.Values{})
	require.EqualValues(t, 1, f.calls.Load())
	var apiErr *APIError
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, "numItineraries must be between 1 and 3 (inclusive).", apiErr.Message)
}

func TestGet_NewTokenAfter401(t *testing.T) {
	f := &fakeOneMap{respond: func(_ int32, token string) (int, string) {
		if token == "tok1" {
			return http.StatusUnauthorized, `{"message":"Unauthorized"}`
		}
		return http.StatusOK, `{"token":"` + token + `"}`
	}}
	body, err := newTestClient(t, f).get(context.Background(), "x", "/x", url.Values{})
	require.NoError(t, err)
	require.JSONEq(t, `{"token":"tok2"}`, string(body))
	require.EqualValues(t, 2, f.tokensIssued.Load())
}

func TestGet_ReusesCachedToken(t *testing.T) {
	f := &fakeOneMap{respond: func(int32, string) (int, string) { return http.StatusOK, `{}` }}
	c := newTestClient(t, f)
	for range 3 {
		_, err := c.get(context.Background(), "x", "/x", url.Values{})
		require.NoError(t, err)
	}
	require.EqualValues(t, 1, f.tokensIssued.Load())
}

func TestGet_Records(t *testing.T) {
	f := &fakeOneMap{respond: func(int32, string) (int, string) { return http.StatusOK, `{"a":1}` }}
	c := newTestClient(t, f)
	var got []string
	c.Record = func(kind string, _ url.Values, body []byte) { got = append(got, kind+" "+string(body)) }
	_, err := c.get(context.Background(), "search", "/x", url.Values{})
	require.NoError(t, err)
	require.Equal(t, []string{`search {"a":1}`}, got)
}
