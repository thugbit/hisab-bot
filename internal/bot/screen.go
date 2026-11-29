package bot

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/thugbit/hisab-bot/internal/telegram"
)

// uiState is everything the bot remembers about one chat between messages.
//
// It backs the §5 rule that a user never gets a pile of bot messages: there
// is exactly one *screen* message per chat and every menu, card and result
// edits it in place. Flow holds the only conversation the bot is waiting on
// (currently: «کی؟» after an unresolvable small-toman amount).
type uiState struct {
	Screen  int64  `json:"s,omitempty"`
	Pending string `json:"p,omitempty"` // draft id awaiting its button press
	Payload string `json:"d,omitempty"` // flow payload (JSON of its own)
	Flow    string `json:"-"`
	Owner   string `json:"-"`
}

func (b *Bot) uiLoad(chatID int64) uiState {
	_, state, data, ok, err := b.st.GetUI(chatID)
	if err != nil {
		b.log.Warn("ui read failed", "chat", chatID, "err", err.Error())
		return uiState{}
	}
	st := uiState{Flow: state}
	if ok && data != "" {
		// Older or foreign payloads simply leave Screen at zero; the caller
		// then sends a fresh message instead of editing nothing.
		_ = json.Unmarshal([]byte(data), &st)
		st.Flow = state
	}
	return st
}

func (b *Bot) uiSave(chatID int64, owner string, st uiState) {
	if st.Screen == 0 && st.Flow == "" && st.Pending == "" && st.Payload == "" {
		if err := b.st.ClearUI(chatID); err != nil {
			b.log.Warn("ui clear failed", "chat", chatID, "err", err.Error())
		}
		return
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return
	}
	if err := b.st.SetUI(chatID, owner, st.Flow, string(raw)); err != nil {
		b.log.Warn("ui write failed", "chat", chatID, "err", err.Error())
	}
}

// spendPending invalidates whatever draft the chat was sitting on so a stale
// card can never be confirmed after a newer screen replaced it.
func (b *Bot) spendPending(chatID int64, owner string, st uiState) uiState {
	if st.Pending != "" {
		if _, err := b.st.ConsumeDraft(st.Pending, owner); err != nil {
			b.log.Warn("stale draft spend failed", "err", err.Error())
		}
	}
	st.Pending = ""
	return st
}

// render puts text and its buttons on the chat's single screen message,
// editing the existing one whenever possible, and persists the state it read.
func (b *Bot) render(ctx context.Context, chatID int64, owner, text string, kb [][]telegram.InlineKeyboardButton) {
	b.renderSt(ctx, chatID, owner, b.uiLoad(chatID), text, kb)
}

// renderSt is render with an explicit state: callers that changed the flow
// or the pending draft pass their new state so nothing is written twice.
func (b *Bot) renderSt(ctx context.Context, chatID int64, owner string, st uiState, text string, kb [][]telegram.InlineKeyboardButton) {
	if st.Screen != 0 {
		err := b.tc.EditMessageText(ctx, chatID, st.Screen, text, kb)
		switch {
		case err == nil, isNotModified(err):
			b.uiSave(chatID, owner, st)
			return
		case isMissingMessage(err):
			// The message was deleted or aged out: fall through and send a new
			// one, which also re-establishes the screen id.
			b.log.Debug("screen message gone, resending", "chat", chatID)
			st.Screen = 0
		default:
			b.log.Warn("edit failed, resending", "chat", chatID, "err", err.Error())
			st.Screen = 0
		}
	}

	m, err := b.tc.SendMessage(ctx, chatID, text, kb)
	if err != nil {
		b.log.Warn("send failed", "chat", chatID, "err", err.Error())
		return
	}
	if m != nil {
		st.Screen = m.MessageID
	}
	b.uiSave(chatID, owner, st)
}

// answer acknowledges a button press so Telegram does not keep a spinner on
// the button. Every callback path calls this exactly once; a nil query (the
// internal settle path, which has no button of its own) is a no-op.
func (b *Bot) answer(ctx context.Context, q *telegram.CallbackQuery, text string) {
	if q == nil {
		return
	}
	if err := b.tc.AnswerCallbackQuery(ctx, q.ID, text, false); err != nil {
		b.log.Debug("answer failed", "err", err.Error())
	}
}

func isNotModified(err error) bool {
	return err != nil && strings.Contains(err.Error(), "message is not modified")
}

func isMissingMessage(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "message to edit not found") ||
		strings.Contains(s, "message_id_invalid") ||
		strings.Contains(s, "message can't be edited")
}

// renderHome renders the menu and retires whatever was pending: navigating
// away from a card must leave nothing confirmable behind.
func (b *Bot) renderHome(ctx context.Context, chatID int64, owner string) {
	st := b.uiLoad(chatID)
	st.Pending, st.Flow, st.Payload = "", "", ""
	b.renderSt(ctx, chatID, owner, st, b.homeText(owner), homeKeyboard())
}

// fail reports a closed-door condition in the chat: short, Persian, and
// never leaking why beyond what the user already knows.
func (b *Bot) fail(ctx context.Context, chatID int64, owner, msg string) {
	st := b.uiLoad(chatID)
	st.Pending, st.Flow, st.Payload = "", "", ""
	b.renderSt(ctx, chatID, owner, st, msg, homeKeyboard())
}
