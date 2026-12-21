package telegram

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// InitDataMaxAge is how long a Mini App's launch data is accepted after
// Telegram signed it, when the Mini App opened. A route lasts no longer: the
// conversation holding it is deleted after an hour idle.
const InitDataMaxAge = time.Hour

// Errors of VerifyInitData.
var (
	ErrInitDataInvalid = errors.New("telegram: init data invalid")
	ErrInitDataExpired = errors.New("telegram: init data expired")
)

// VerifyInitData checks a Mini App's launch data (Telegram.WebApp.initData)
// and returns the Telegram user it was signed for. It is the server-side
// check of Telegram's Mini Apps documentation, "Validating data received via
// the Mini App".
func (c *Client) VerifyInitData(initData string) (telegramID int64, err error) {
	return verifyInitData(initData, c.initDataK, time.Now(), InitDataMaxAge)
}

// initDataKey is the key Telegram signs launch data with: an HMAC-SHA256 of
// the bot token, keyed with "WebAppData".
func initDataKey(token string) []byte {
	m := hmac.New(sha256.New, []byte("WebAppData"))
	m.Write([]byte(token))
	return m.Sum(nil)
}

// verifyInitData checks initData's hash against key, and that it was signed
// at most maxAge before now.
//
// The hash is an HMAC-SHA256, keyed with key, of every other field as
// key=value (URL-decoded), sorted, one per line. The signature field, for
// checks without the bot token, is one of those fields.
func verifyInitData(initData string, key []byte, now time.Time, maxAge time.Duration) (int64, error) {
	q, err := url.ParseQuery(initData)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrInitDataInvalid, err)
	}
	got, err := hex.DecodeString(q.Get("hash"))
	if err != nil || len(got) == 0 {
		return 0, fmt.Errorf("%w: no hash", ErrInitDataInvalid)
	}
	lines := make([]string, 0, len(q))
	for k, vs := range q {
		if k == "hash" {
			continue
		}
		if len(vs) != 1 {
			return 0, fmt.Errorf("%w: field %q repeated", ErrInitDataInvalid, k)
		}
		lines = append(lines, k+"="+vs[0])
	}
	slices.Sort(lines)
	m := hmac.New(sha256.New, key)
	m.Write([]byte(strings.Join(lines, "\n")))
	if !hmac.Equal(got, m.Sum(nil)) {
		return 0, fmt.Errorf("%w: wrong hash", ErrInitDataInvalid)
	}

	// Signed by Telegram from here on.
	signed, err := strconv.ParseInt(q.Get("auth_date"), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: auth_date: %w", ErrInitDataInvalid, err)
	}
	if now.Sub(time.Unix(signed, 0)) > maxAge {
		return 0, ErrInitDataExpired
	}
	var user struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal([]byte(q.Get("user")), &user); err != nil || user.ID == 0 {
		return 0, fmt.Errorf("%w: no user", ErrInitDataInvalid)
	}
	return user.ID, nil
}
