// Package telegram is a minimal Telegram Bot API client built on net/http.
// It only implements the handful of methods this bot needs: no webhook, no
// file uploads, no third-party dependencies.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Client talks to the Telegram Bot API over long polling.
type Client struct {
	token string
	base  string
	http  *http.Client
}

// NewClient builds a client for the given bot token.
func NewClient(token string) *Client {
	return &Client{
		token: token,
		base:  "https://api.telegram.org/bot" + token,
		// Generous enough to cover a 30s long poll; per-call contexts set
		// tighter deadlines for interactive calls so menus stay snappy.
		http: &http.Client{Timeout: 45 * time.Second},
	}
}

// BaseURL reports the API base URL (used by tests to point at a fake server).
func (c *Client) BaseURL() string { return c.base }

// SetBaseURL overrides the API base URL (tests only).
func (c *Client) SetBaseURL(u string) { c.base = u }

type apiResponse struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	ErrorCode   int             `json:"error_code"`
	Description string          `json:"description"`
	Parameters  struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

func (c *Client) do(ctx context.Context, method string, payload any, out any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal %s: %w", method, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/"+method, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build %s: %s", method, c.redact(err))
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		// Transport errors embed the whole request URL, which starts with
		// .../bot<TOKEN>/. Every error this package returns is logged by the
		// caller, so the token has to go before it leaves this function.
		return fmt.Errorf("%s: %s", method, c.redact(err))
	}
	defer resp.Body.Close()

	var env apiResponse
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return fmt.Errorf("%s: decode: %w", method, err)
	}
	if !env.OK {
		return &APIError{Code: env.ErrorCode, Description: env.Description, RetryAfter: env.Parameters.RetryAfter}
	}
	if out != nil && len(env.Result) > 0 {
		if err := json.Unmarshal(env.Result, out); err != nil {
			return fmt.Errorf("%s: decode result: %w", method, err)
		}
	}
	return nil
}

// redact strips the bot token out of an error string. It degrades the error
// to a plain one (no %w wrapping) — the token is worth more than the chain.
func (c *Client) redact(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if c.token == "" {
		return s
	}
	return strings.ReplaceAll(s, c.token, "***")
}

// GetMe validates the token and identifies the bot.
func (c *Client) GetMe(ctx context.Context) (*User, error) {
	var u User
	if err := c.do(ctx, "getMe", struct{}{}, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// GetUpdates long-polls for new updates. It returns an empty slice when the
// context is cancelled.
func (c *Client) GetUpdates(ctx context.Context, offset int, timeoutSec int) ([]Update, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second+15*time.Second)
	defer cancel()

	payload := map[string]any{
		"offset":  offset,
		"timeout": timeoutSec,
	}
	var updates []Update
	if err := c.do(ctx, "getUpdates", payload, &updates); err != nil {
		if ctx.Err() != nil && ctx.Err() == context.Cause(ctx) {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return updates, nil
}

// ParseMode is the formatting every outgoing text uses. The bot builds its
// screens as HTML (<b>, <i>, <code>) and escapes user-supplied text with
// html.EscapeString before it goes in.
const ParseMode = "HTML"

// SendMessage sends an HTML text message with an optional inline keyboard.
func (c *Client) SendMessage(ctx context.Context, chatID int64, text string, kb [][]InlineKeyboardButton) (*Message, error) {
	return c.sendMessage(ctx, chatID, text, kb, false)
}

// SendMessageSilent is SendMessage with disable_notification set: the message
// arrives without a sound or a vibration. The housekeeping that re-sends a
// screen before Telegram's 48-hour delete limit uses it, so the user's phone
// stays quiet for something they did not ask for.
func (c *Client) SendMessageSilent(ctx context.Context, chatID int64, text string, kb [][]InlineKeyboardButton) (*Message, error) {
	return c.sendMessage(ctx, chatID, text, kb, true)
}

func (c *Client) sendMessage(ctx context.Context, chatID int64, text string, kb [][]InlineKeyboardButton, silent bool) (*Message, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	payload := map[string]any{
		"chat_id":                  chatID,
		"text":                     text,
		"parse_mode":               ParseMode,
		"disable_web_page_preview": true,
	}
	if silent {
		payload["disable_notification"] = true
	}
	if len(kb) > 0 {
		payload["reply_markup"] = InlineKeyboardMarkup{InlineKeyboard: kb}
	}
	var m Message
	if err := c.do(ctx, "sendMessage", payload, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// EditMessageText replaces the (HTML) text and keyboard of an existing message.
func (c *Client) EditMessageText(ctx context.Context, chatID, messageID int64, text string, kb [][]InlineKeyboardButton) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	payload := map[string]any{
		"chat_id":                  chatID,
		"message_id":               messageID,
		"text":                     text,
		"parse_mode":               ParseMode,
		"disable_web_page_preview": true,
	}
	if len(kb) > 0 {
		payload["reply_markup"] = InlineKeyboardMarkup{InlineKeyboard: kb}
	}
	return c.do(ctx, "editMessageText", payload, nil)
}

// DeleteMessage removes a message. Best effort: callers ignore errors
// (messages older than 48 hours cannot be deleted).
func (c *Client) DeleteMessage(ctx context.Context, chatID, messageID int64) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	payload := map[string]any{"chat_id": chatID, "message_id": messageID}
	return c.do(ctx, "deleteMessage", payload, nil)
}

// MaxDeleteBatch is Telegram's cap on ids per deleteMessages call.
const MaxDeleteBatch = 100

// DeleteMessages removes up to MaxDeleteBatch messages in one call. Telegram
// answers true even when some ids do not exist or are too old, so a nil error
// only means the request was accepted, not that every message is gone.
func (c *Client) DeleteMessages(ctx context.Context, chatID int64, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	if len(ids) > MaxDeleteBatch {
		return fmt.Errorf("deleteMessages: %d ids exceeds the limit of %d", len(ids), MaxDeleteBatch)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	payload := map[string]any{"chat_id": chatID, "message_ids": ids}
	return c.do(ctx, "deleteMessages", payload, nil)
}

// SendChatAction shows a transient status («typing…») in the chat. It is
// best-effort: a failure only means the indicator never appeared, so errors
// are returned but callers are free to ignore them.
func (c *Client) SendChatAction(ctx context.Context, chatID int64, action string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	payload := map[string]any{"chat_id": chatID, "action": action}
	return c.do(ctx, "sendChatAction", payload, nil)
}

// AnswerCallbackQuery acknowledges a button press.
func (c *Client) AnswerCallbackQuery(ctx context.Context, queryID, text string, showAlert bool) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	payload := map[string]any{
		"callback_query_id": queryID,
		"show_alert":        showAlert,
	}
	if text != "" {
		payload["text"] = text
	}
	return c.do(ctx, "answerCallbackQuery", payload, nil)
}
