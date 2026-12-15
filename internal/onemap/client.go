// Package onemap implements core.Router, place search and reverse geocoding
// against the OneMap API, and manages OneMap's expiring access token.
package onemap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// DefaultBaseURL is OneMap's API host.
const DefaultBaseURL = "https://www.onemap.gov.sg"

const (
	callTimeout   = 5 * time.Second
	retryBackoff  = 300 * time.Millisecond
	refreshBefore = time.Hour // refresh tokens with less than this left
	tokenName     = "onemap"
)

// Token is a OneMap access token.
type Token struct {
	Name      string
	Token     string
	ExpiresAt time.Time
}

// TokenStore persists tokens across restarts. The store package implements
// it on the api_tokens table; MemTokenStore keeps them in memory.
type TokenStore interface {
	// LoadToken returns the stored token; ok is false if there is none.
	LoadToken(ctx context.Context, name string) (t Token, ok bool, err error)
	SaveToken(ctx context.Context, t Token) error
}

// MemTokenStore is an in-memory TokenStore.
type MemTokenStore struct {
	mu sync.Mutex
	m  map[string]Token
}

func (s *MemTokenStore) LoadToken(_ context.Context, name string) (Token, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.m[name]
	return t, ok, nil
}

func (s *MemTokenStore) SaveToken(_ context.Context, t Token) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]Token{}
	}
	s.m[t.Name] = t
	return nil
}

// Client talks to OneMap. It is safe for concurrent use.
type Client struct {
	BaseURL  string
	HTTP     *http.Client
	Email    string
	Password string
	Tokens   TokenStore
	Now      func() time.Time
	// Record, if set, receives every successful response body, for saving
	// test fixtures. kind is "route", "search" or "revgeocode".
	Record func(kind string, query url.Values, body []byte)

	mu  sync.Mutex // guards tok and serialises refreshes
	tok Token
}

// New returns a client for the given account.
func New(email, password string, tokens TokenStore) *Client {
	if tokens == nil {
		tokens = &MemTokenStore{}
	}
	return &Client{BaseURL: DefaultBaseURL, HTTP: http.DefaultClient, Email: email, Password: password, Tokens: tokens, Now: time.Now}
}

// APIError is an unsuccessful OneMap response.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("onemap: HTTP %d: %s", e.Status, e.Message) }

func (e *APIError) retryable() bool { return e.Status >= 500 }

// token returns a valid token, fetching one if the cached and stored tokens
// have less than an hour left. force skips both, after a 401.
func (c *Client) token(ctx context.Context, force string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.Now()
	fresh := func(t Token) bool { return t.Token != "" && t.ExpiresAt.Sub(now) >= refreshBefore }

	if force != "" && c.tok.Token != force && fresh(c.tok) {
		return c.tok.Token, nil // another caller already refreshed
	}
	if force == "" {
		if fresh(c.tok) {
			return c.tok.Token, nil
		}
		if t, ok, err := c.Tokens.LoadToken(ctx, tokenName); err == nil && ok && fresh(t) {
			c.tok = t
			return t.Token, nil
		}
	}

	t, err := c.fetchToken(ctx)
	if err != nil {
		return "", err
	}
	c.tok = t
	if err := c.Tokens.SaveToken(ctx, t); err != nil {
		return "", fmt.Errorf("onemap: save token: %w", err)
	}
	return t.Token, nil
}

func (c *Client) fetchToken(ctx context.Context) (Token, error) {
	body, _ := json.Marshal(map[string]string{"email": c.Email, "password": c.Password})
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/auth/post/getToken", bytes.NewReader(body))
	if err != nil {
		return Token{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Token{}, fmt.Errorf("onemap: get token: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return Token{}, fmt.Errorf("onemap: get token: %w", err)
	}
	var out struct {
		AccessToken     string `json:"access_token"`
		ExpiryTimestamp string `json:"expiry_timestamp"` // Unix seconds, as a string
		Error           string `json:"error"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.AccessToken == "" {
		msg := out.Error
		if msg == "" {
			msg = string(raw)
		}
		return Token{}, fmt.Errorf("onemap: get token: %w", &APIError{Status: resp.StatusCode, Message: msg})
	}
	secs, err := strconv.ParseInt(out.ExpiryTimestamp, 10, 64)
	if err != nil {
		return Token{}, fmt.Errorf("onemap: get token: bad expiry_timestamp %q", out.ExpiryTimestamp)
	}
	return Token{Name: tokenName, Token: out.AccessToken, ExpiresAt: time.Unix(secs, 0)}, nil
}

// get calls a OneMap GET endpoint with the token. It retries once on a
// timeout or 5xx, and once with a new token after a 401.
func (c *Client) get(ctx context.Context, kind, path string, q url.Values) ([]byte, error) {
	tok, err := c.token(ctx, "")
	if err != nil {
		return nil, err
	}
	refreshed, retried := false, false
	for {
		body, err := c.getOnce(ctx, path, q, tok)
		var apiErr *APIError
		switch {
		case err == nil:
			if c.Record != nil {
				c.Record(kind, q, body)
			}
			return body, nil
		case errors.As(err, &apiErr) && apiErr.Status == http.StatusUnauthorized && !refreshed:
			refreshed = true
			if tok, err = c.token(ctx, tok); err != nil {
				return nil, err
			}
		case !retried && ctx.Err() == nil && (isTimeout(err) || (errors.As(err, &apiErr) && apiErr.retryable())):
			retried = true
			select {
			case <-time.After(retryBackoff):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		default:
			return nil, err
		}
	}
}

func (c *Client) getOnce(ctx context.Context, path string, q url.Values, tok string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", tok)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("onemap: %s: %w", path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("onemap: %s: %w", path, err)
	}
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(body, &e)
		msg := e.Error
		if msg == "" {
			msg = e.Message
		}
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		return nil, &APIError{Status: resp.StatusCode, Message: msg}
	}
	return body, nil
}

func isTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var t interface{ Timeout() bool }
	return errors.As(err, &t) && t.Timeout()
}
