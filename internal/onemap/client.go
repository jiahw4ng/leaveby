// Package onemap is LeaveBy's adapter for the OneMap API: it implements
// core.Router with OneMap's public transport routing, searches places and
// reverse geocodes shared locations (UC07), and manages OneMap's expiring
// access token.
//
// Every endpoint, search included, needs the token. Responses are parsed into
// core types by the exported Parse* functions, which tests run against saved
// real responses.
package onemap

import (
	"net/url"
	"sync"
	"time"

	"github.com/hashicorp/go-retryablehttp"
)

// DefaultBaseURL is OneMap's API host.
const DefaultBaseURL = "https://www.onemap.gov.sg"

// Client talks to OneMap. It is safe for concurrent use: the search sends
// its routing requests in parallel, and they share one token.
type Client struct {
	BaseURL  string
	HTTP     *retryablehttp.Client // see newHTTPClient
	Email    string                // OneMap account, used only to fetch tokens
	Password string
	Tokens   TokenStore
	Now      func() time.Time
	// Record, if set, receives every successful response body. cmd/try uses
	// it to save real responses as test fixtures. kind is "route", "search"
	// or "revgeocode".
	Record func(kind string, query url.Values, body []byte)

	mu  sync.Mutex // guards tok and serialises token fetches
	tok Token      // in-process cache, so most requests skip the store
}

// New returns a client for the given OneMap account. A nil store keeps the
// token in memory only, so every restart fetches a new one.
func New(email, password string, tokens TokenStore) *Client {
	if tokens == nil {
		tokens = &MemTokenStore{}
	}
	return &Client{
		BaseURL: DefaultBaseURL, HTTP: newHTTPClient(),
		Email: email, Password: password, Tokens: tokens, Now: time.Now,
	}
}

func (c *Client) record(kind string, q url.Values, body []byte) {
	if c.Record != nil {
		c.Record(kind, q, body)
	}
}
