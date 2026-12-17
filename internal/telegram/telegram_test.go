package telegram_test

import (
	"testing"

	"github.com/go-telegram/bot/models"
	"github.com/stretchr/testify/require"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/core"
	"github.com/jiahw4ng/leaveby/internal/telegram"
)

func privateMessage(m models.Message) *models.Update {
	m.From = &models.User{ID: 42}
	m.Chat = models.Chat{ID: 4242, Type: models.ChatTypePrivate}
	return &models.Update{Message: &m}
}

func TestConvert_Commands(t *testing.T) {
	for text, want := range map[string]string{
		"/plan":                   "plan",
		"/Plan tomorrow":          "plan",
		"/home@LeaveByBot":        "home",
		"/start@LeaveByBot hello": "start",
	} {
		u, cb, ok := telegram.TransformUpdate(privateMessage(models.Message{Text: text}))
		require.True(t, ok, text)
		require.Empty(t, cb)
		require.Equal(t, bot.Update{UserID: 42, ChatID: 4242, Command: want}, u, text)
	}
}

func TestConvert_TextAndLocation(t *testing.T) {
	u, _, ok := telegram.TransformUpdate(privateMessage(models.Message{Text: "oasis lrt"}))
	require.True(t, ok)
	require.Equal(t, "oasis lrt", u.Text)

	u, _, ok = telegram.TransformUpdate(privateMessage(models.Message{Location: &models.Location{Latitude: 1.34, Longitude: 103.88}}))
	require.True(t, ok)
	require.Equal(t, &core.LatLng{Lat: 1.34, Lng: 103.88}, u.Location)
}

func TestConvert_ButtonTap(t *testing.T) {
	upd := &models.Update{CallbackQuery: &models.CallbackQuery{
		ID:   "cb1",
		From: models.User{ID: 42},
		Data: "hr:13",
		Message: models.MaybeInaccessibleMessage{
			Type:    models.MaybeInaccessibleMessageTypeMessage,
			Message: &models.Message{ID: 7, Chat: models.Chat{ID: 4242, Type: models.ChatTypePrivate}},
		},
	}}
	u, cb, ok := telegram.TransformUpdate(upd)
	require.True(t, ok)
	require.Equal(t, "cb1", cb)
	require.Equal(t, bot.Update{UserID: 42, ChatID: 4242, Button: &bot.ButtonTap{Data: "hr:13", MessageID: 7}}, u)
}

func TestConvert_IgnoresGroupsAndEdits(t *testing.T) {
	group := privateMessage(models.Message{Text: "/plan"})
	group.Message.Chat.Type = models.ChatTypeGroup
	_, _, ok := telegram.TransformUpdate(group)
	require.False(t, ok)

	_, _, ok = telegram.TransformUpdate(&models.Update{EditedMessage: &models.Message{Text: "/plan"}})
	require.False(t, ok)
}
