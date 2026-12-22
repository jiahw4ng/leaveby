// Package telegram connects the bot package to the Telegram Bot API, using
// go-telegram/bot with long polling. It converts updates into bot.Update and
// implements bot.Sender; the conversation logic is all in package bot.
package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/samber/lo"

	"github.com/jiahw4ng/leaveby/internal/bot"
	"github.com/jiahw4ng/leaveby/internal/core"
)

// Handler handles one update and returns the notice for a button tap, as
// bot.Bot.Handle does.
type Handler func(ctx context.Context, u bot.Update) (notice string)

// Client is a Telegram bot. Create it with New, pass it to bot.Bot as its
// Sender, then call Run.
type Client struct {
	api       *tgbot.Bot
	log       *slog.Logger
	handler   Handler // set by Run, before polling starts
	initDataK []byte  // the key Mini App launch data is signed with
}

// NewClient connects to Telegram with the bot token from BotFather and checks it.
func NewClient(token string, log *slog.Logger) (*Client, error) {
	c := &Client{log: log, initDataK: initDataKey(token)}
	api, err := tgbot.New(token,
		tgbot.WithDefaultHandler(c.handle),
		tgbot.WithErrorsHandler(func(err error) { log.Error("telegram", "err", err) }),
		tgbot.WithAllowedUpdates(tgbot.AllowedUpdates{models.AllowedUpdateMessage, models.AllowedUpdateCallbackQuery}),
	)
	if err != nil {
		return nil, fmt.Errorf("telegram: %w", err)
	}
	c.api = api
	return c, nil
}

// SetCommands fills Telegram's command menu.
func (c *Client) SetCommands(ctx context.Context) error {
	cmds := lo.Map(bot.Menu(), func(cmd bot.MenuItem, _ int) models.BotCommand {
		return models.BotCommand{Command: cmd.Name, Description: cmd.Description}
	})
	_, err := c.api.SetMyCommands(ctx, &tgbot.SetMyCommandsParams{Commands: cmds})
	return err
}

// Run polls Telegram and passes each update to h until ctx is cancelled.
// Updates are handled concurrently; h must serialise each user's.
func (c *Client) Run(ctx context.Context, h Handler) {
	c.handler = h
	c.api.Start(ctx)
}

func (c *Client) handle(ctx context.Context, _ *tgbot.Bot, upd *models.Update) {
	// convert Telegram's large models.Update to bot.Update
	u, callbackID, ok := TransformUpdate(upd)
	if !ok {
		return
	}

	// handle the update
	// c.handler is b.Handle (see main.go 193)
	notice := c.handler(ctx, u)
	if callbackID == "" {
		return
	}

	// Always answer a tap, or Telegram shows a spinner on the button.
	if _, err := c.api.AnswerCallbackQuery(ctx, &tgbot.AnswerCallbackQueryParams{CallbackQueryID: callbackID, Text: notice}); err != nil {
		c.log.Warn("answer callback", "user", u.UserID, "err", err)
	}
}

// TransformUpdate reduces a Telegram update to a bot.Update. callbackID is set for
// button taps, which must be answered. ok is false for updates the bot
// ignores: anything outside a private chat, and edits.
func TransformUpdate(upd *models.Update) (u bot.Update, callbackID string, ok bool) {
	switch {
	case upd.Message != nil:
		return convertMessage(upd.Message)
	case upd.CallbackQuery != nil:
		return convertCallback(upd.CallbackQuery)
	default:
		return bot.Update{}, "", false
	}
}

// convertMessage sorts each message into either a location, command, button press or text (anything else)
func convertMessage(m *models.Message) (bot.Update, string, bool) {
	if m.From == nil || m.Chat.Type != models.ChatTypePrivate {
		return bot.Update{}, "", false
	}
	u := bot.Update{UserID: m.From.ID, ChatID: m.Chat.ID}
	switch {
	case m.Location != nil:
		u.Location = &core.LatLng{Lat: m.Location.Latitude, Lng: m.Location.Longitude}
	case strings.HasPrefix(m.Text, "/"):
		u.Command = commandName(m.Text)
	default:
		u.Text = m.Text
	}
	return u, "", true
}

// commandName converts "/plan@LeaveByBot tomorrow" -> "plan".
func commandName(text string) string {
	word, _, _ := strings.Cut(strings.TrimPrefix(text, "/"), " ")
	word, _, _ = strings.Cut(word, "@")
	return strings.ToLower(word)
}

// convertCallback does the same thing as convertMessage, but for button taps.
func convertCallback(q *models.CallbackQuery) (bot.Update, string, bool) {
	var chat *models.Chat
	var msgID int
	switch {
	case q.Message.Message != nil:
		chat, msgID = &q.Message.Message.Chat, q.Message.Message.ID
	case q.Message.InaccessibleMessage != nil:
		chat, msgID = &q.Message.InaccessibleMessage.Chat, q.Message.InaccessibleMessage.MessageID
	default:
		return bot.Update{}, "", false
	}
	if chat.Type != "" && chat.Type != models.ChatTypePrivate {
		return bot.Update{}, "", false
	}
	return bot.Update{
		UserID: q.From.ID,
		ChatID: chat.ID,
		Button: &bot.ButtonTap{Data: q.Data, MessageID: msgID},
	}, q.ID, true
}

// Send implements bot.Sender.
func (c *Client) Send(ctx context.Context, chatID int64, m bot.Message) (int, error) {
	msg, err := c.api.SendMessage(ctx, &tgbot.SendMessageParams{
		ChatID:             chatID,
		Text:               m.Text,
		ParseMode:          models.ParseModeHTML,
		LinkPreviewOptions: noPreview(),
		ReplyMarkup:        keyboard(m.Buttons),
	})
	if err != nil {
		return 0, fmt.Errorf("telegram: send: %w", err)
	}
	return msg.ID, nil
}

// Edit implements bot.Sender.
func (c *Client) Edit(ctx context.Context, chatID int64, messageID int, m bot.Message) error {
	_, err := c.api.EditMessageText(ctx, &tgbot.EditMessageTextParams{
		ChatID:             chatID,
		MessageID:          messageID,
		Text:               m.Text,
		ParseMode:          models.ParseModeHTML,
		LinkPreviewOptions: noPreview(),
		ReplyMarkup:        keyboard(m.Buttons),
	})
	if err != nil && !notModified(err) {
		return fmt.Errorf("telegram: edit: %w", err)
	}
	return nil
}

// RemoveButtons implements bot.Sender.
func (c *Client) RemoveButtons(ctx context.Context, chatID int64, messageID int) error {
	_, err := c.api.EditMessageReplyMarkup(ctx, &tgbot.EditMessageReplyMarkupParams{
		ChatID:      chatID,
		MessageID:   messageID,
		ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{}},
	})
	if err != nil && !notModified(err) {
		return fmt.Errorf("telegram: remove buttons: %w", err)
	}
	return nil
}

// keyboard converts buttons to an inline keyboard; nil means none. An
// edit without a keyboard also removes the message's old one.
func keyboard(rows [][]bot.Button) models.ReplyMarkup {
	if len(rows) == 0 {
		return nil
	}
	return models.InlineKeyboardMarkup{
		InlineKeyboard: lo.Map(rows, func(row []bot.Button, _ int) []models.InlineKeyboardButton {
			return lo.Map(row, func(b bot.Button, _ int) models.InlineKeyboardButton {
				if b.WebApp != "" {
					return models.InlineKeyboardButton{Text: b.Text, WebApp: &models.WebAppInfo{URL: b.WebApp}}
				}
				return models.InlineKeyboardButton{Text: b.Text, CallbackData: b.Data}
			})
		}),
	}
}

func noPreview() *models.LinkPreviewOptions {
	return &models.LinkPreviewOptions{IsDisabled: tgbot.True()}
}

// notModified reports Telegram's refusal of an edit that changes nothing,
// which leaves the message as wanted.
func notModified(err error) bool {
	return errors.Is(err, tgbot.ErrorBadRequest) && strings.Contains(err.Error(), "message is not modified")
}
