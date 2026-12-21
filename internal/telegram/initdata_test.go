package telegram

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"
	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/bot"
)

// Launch data signed by Telegram, with its bot's token, as published in the
// tests of github.com/telegram-mini-apps/init-data-golang (validate_test.go).
const (
	sampleInitData = "query_id=AAHdF6IQAAAAAN0XohDhrOrc&user=%7B%22id%22%3A279058397%2C%22first_name%22%3A%22Vladislav%22%2C%22last_name%22%3A%22Kibenko%22%2C%22username%22%3A%22vdkfrost%22%2C%22language_code%22%3A%22ru%22%2C%22is_premium%22%3Atrue%7D&auth_date=1662771648&hash=c501b71e775f74ce10e377dea85a7ea24ecd640b223ea86dfe453e0eaed2e2b2"
	sampleToken    = "5768337691:AAH5YkoiEuPk8-FZa32hStHTqXiLPtAEhx8"
	sampleUserID   = 279058397
)

var sampleSigned = time.Unix(1662771648, 0)

func TestVerifyInitData_TelegramSample(t *testing.T) {
	id, err := verifyInitData(sampleInitData, initDataKey(sampleToken), sampleSigned.Add(time.Minute), time.Hour)
	require.NoError(t, err)
	require.Equal(t, int64(sampleUserID), id)
}

func TestVerifyInitData_Refusals(t *testing.T) {
	key := initDataKey(sampleToken)
	now := sampleSigned.Add(time.Minute)
	for name, tc := range map[string]struct {
		initData string
		key      []byte
		now      time.Time
		want     error
	}{
		"another bot's token": {sampleInitData, initDataKey("1:other"), now, ErrInitDataInvalid},
		"user changed":        {strings.Replace(sampleInitData, "279058397", "279058398", 1), key, now, ErrInitDataInvalid},
		"no hash":             {strings.Split(sampleInitData, "&hash=")[0], key, now, ErrInitDataInvalid},
		"bad hash":            {sampleInitData[:len(sampleInitData)-2] + "zz", key, now, ErrInitDataInvalid},
		"field repeated":      {"auth_date=1&" + sampleInitData, key, now, ErrInitDataInvalid},
		"not a query":         {"%zz", key, now, ErrInitDataInvalid},
		"empty":               {"", key, now, ErrInitDataInvalid},
		"too old":             {sampleInitData, key, sampleSigned.Add(time.Hour + time.Second), ErrInitDataExpired},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := verifyInitData(tc.initData, tc.key, tc.now, time.Hour)
			require.ErrorIs(t, err, tc.want)
		})
	}
}

func TestVerifyInitData_SignedWithoutUser(t *testing.T) {
	key := initDataKey(sampleToken)
	_, err := verifyInitData(sign(key, url.Values{"auth_date": {"1662771648"}, "chat_instance": {"1"}}), key, sampleSigned, time.Hour)
	require.ErrorIs(t, err, ErrInitDataInvalid)
}

// sign signs q the way Telegram does.
func sign(key []byte, q url.Values) string {
	lines := []string{}
	for k := range q {
		lines = append(lines, k+"="+q.Get(k))
	}
	slices.Sort(lines)
	m := hmac.New(sha256.New, key)
	m.Write([]byte(strings.Join(lines, "\n")))
	q.Set("hash", hex.EncodeToString(m.Sum(nil)))
	return q.Encode()
}

func TestKeyboard_WebAppButton(t *testing.T) {
	kb := keyboard([][]bot.Button{{
		{Text: "🗺 Map", WebApp: "https://leaveby.example/map?m=7"},
		{Text: "‹ Back", Data: "back"},
	}})
	row := kb.(models.InlineKeyboardMarkup).InlineKeyboard[0]
	require.Equal(t, "https://leaveby.example/map?m=7", row[0].WebApp.URL)
	require.Empty(t, row[0].CallbackData)
	require.Nil(t, row[1].WebApp)
	require.Equal(t, "back", row[1].CallbackData)
}
