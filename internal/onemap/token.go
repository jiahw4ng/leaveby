package onemap

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/samber/lo"
)

const (
	// tokenName is this API's row in the api_tokens table.
	tokenName = "onemap"
	// refreshBefore: tokens last 3 days; one with less than this left is
	// replaced, so it cannot expire in the middle of a search.
	refreshBefore = time.Hour
	tokenPath     = "/api/auth/post/getToken"
)

// Token is a OneMap access token.
type Token struct {
	Name      string
	Token     string
	ExpiresAt time.Time
}

// TokenStore persists tokens across restarts, so a restart reuses a valid
// token instead of fetching a new one. The store package implements it on the
// api_tokens table.
type TokenStore interface {
	// LoadToken returns the stored token; ok is false if there is none.
	LoadToken(ctx context.Context, name string) (t Token, ok bool, err error)
	SaveToken(ctx context.Context, t Token) error
}

// validToken returns a token with at least an hour left: the cached one, else
// the stored one, else a newly fetched one.
func (c *Client) validToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fresh(c.tok) {
		return c.tok.Token, nil
	}
	if stored, ok := c.freshStoredToken(ctx); ok {
		c.tok = stored
		return stored.Token, nil
	}
	return c.replaceToken(ctx)
}

// freshStoredToken returns the stored token if it is fresh. A store that
// fails to load is treated as empty: a new token is fetched and saved.
func (c *Client) freshStoredToken(ctx context.Context) (Token, bool) {
	stored, ok, err := c.Tokens.LoadToken(ctx, tokenName)
	return stored, err == nil && ok && c.fresh(stored)
}

// refreshToken replaces a token OneMap rejected with a 401. When parallel
// requests are all rejected, only the first fetches: the rest find the cache
// already holds a different, fresh token and use it.
func (c *Client) refreshToken(ctx context.Context, rejected string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.tok.Token != rejected && c.fresh(c.tok) {
		return c.tok.Token, nil
	}
	return c.replaceToken(ctx)
}

// replaceToken fetches, caches and stores a new token. c.mu must be held.
func (c *Client) replaceToken(ctx context.Context) (string, error) {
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

func (c *Client) fresh(t Token) bool {
	return t.Token != "" && t.ExpiresAt.Sub(c.Now()) >= refreshBefore
}

// tokenResponse is getToken's reply. On failure only Error is set, e.g. "You
// have to enter a valid email address and valid password to generate a
// token."
type tokenResponse struct {
	AccessToken     string `json:"access_token"`
	ExpiryTimestamp string `json:"expiry_timestamp"` // Unix seconds, as a string
	Error           string `json:"error"`
}

// fetchToken exchanges the account's email and password for a new token.
func (c *Client) fetchToken(ctx context.Context) (Token, error) {
	body, err := json.Marshal(map[string]string{"email": c.Email, "password": c.Password})
	if err != nil {
		return Token{}, err
	}
	status, raw, err := c.do(ctx, http.MethodPost, tokenPath, body, http.Header{"Content-Type": {"application/json"}})
	if err != nil {
		return Token{}, fmt.Errorf("onemap: get token: %w", err)
	}
	return parseToken(status, raw)
}

func parseToken(status int, raw []byte) (Token, error) {
	var r tokenResponse
	if err := json.Unmarshal(raw, &r); err != nil || r.AccessToken == "" {
		msg := lo.CoalesceOrEmpty(r.Error, string(raw))
		return Token{}, fmt.Errorf("onemap: get token: %w", &APIError{Status: status, Message: msg})
	}
	secs, err := strconv.ParseInt(r.ExpiryTimestamp, 10, 64)
	if err != nil {
		return Token{}, fmt.Errorf("onemap: get token: bad expiry_timestamp %q", r.ExpiryTimestamp)
	}
	return Token{Name: tokenName, Token: r.AccessToken, ExpiresAt: time.Unix(secs, 0)}, nil
}

// MemTokenStore is an in-memory TokenStore, for tools and tests.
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
