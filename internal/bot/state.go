package bot

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/thugbit/hisab-bot/internal/store"
	"github.com/thugbit/hisab-bot/internal/telegram"
)

// undoWindow is how long the «لغو آخرین ثبت» button stays on the menu (§9).
const undoWindow = 10 * time.Minute

// maxBanners bounds the queue of notifications waiting for the next menu.
const maxBanners = 6

// uiState is everything the bot remembers about one chat between updates. It
// lives as JSON in the ui_state table's data column, so adding a field never
// needs a schema migration, and rows written by older versions (which only
// know the "s" and "p" keys) still load.
//
// §5 in one struct: Msg is THE bot message of the chat, Users are the user's
// own messages that stay visible while a card is pending, and nothing else is
// ever left lying around.
type uiState struct {
	Msg     int64    `json:"s,omitempty"`  // current_bot_msg_id
	Sent    int64    `json:"ss,omitempty"` // unix time Msg was SENT; edits never reset Telegram's 48-hour delete clock
	Screen  string   `json:"sc,omitempty"` // which screen Msg shows
	Arg     string   `json:"a,omitempty"`  // that screen's argument (a member key)
	Pending string   `json:"p,omitempty"`  // draft behind a confirm/clarify/settle card
	Users   []int64  `json:"u,omitempty"`  // user messages kept until the card resolves
	Flow    *flow    `json:"f,omitempty"`  // button entry flow in progress (§7)
	Hint    string   `json:"h,omitempty"`  // body of the «متوجه نشدم» card
	Err     string   `json:"e,omitempty"`  // inline error on an input prompt
	Banners []string `json:"b,omitempty"`  // notifications queued for the next menu
	Undo    *undoWin `json:"un,omitempty"` // the last confirmation, while undoable
	At      int64    `json:"at,omitempty"` // unix time of the user's last action
}

// undoWin remembers the group the creator may still take back.
type undoWin struct {
	Group string `json:"g"`
	Until int64  `json:"t"` // unix seconds
}

// flow is the button entry flow's collected answers.
type flow struct {
	Type   string   `json:"t"` // flowSpend | flowOwed | flowOwe
	Who    []string `json:"w,omitempty"`
	Amount int64    `json:"a,omitempty"`
	Reason string   `json:"r,omitempty"`
}

// Button-flow kinds (§7).
const (
	flowSpend = "spend" // «من خرج کردم»
	flowOwed  = "owed"  // «کسی به من بدهکاره»
	flowOwe   = "owe"   // «من به کسی بدهکارم»
)

func (b *Bot) uiLoad(chatID int64) uiState {
	_, _, data, ok, err := b.st.GetUI(chatID)
	if err != nil {
		b.log.Warn("ui read failed", "chat", chatID, "err", err.Error())
		return uiState{}
	}
	var st uiState
	if ok && data != "" {
		if err := json.Unmarshal([]byte(data), &st); err != nil {
			b.log.Warn("ui row unreadable, starting fresh", "chat", chatID)
			return uiState{}
		}
	}
	if st.Screen == "" {
		// A row from before screens had ids: whatever draft it points at
		// belongs to a lifecycle that no longer exists.
		st.Pending = ""
	}
	return st
}

func (b *Bot) uiSave(chatID int64, owner string, st uiState) {
	if st.Msg == 0 && st.Screen == "" && st.Pending == "" && len(st.Users) == 0 &&
		st.Flow == nil && len(st.Banners) == 0 && st.Undo == nil {
		if err := b.st.ClearUI(chatID); err != nil {
			b.log.Warn("ui clear failed", "chat", chatID, "err", err.Error())
		}
		return
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return
	}
	if err := b.st.SetUI(chatID, owner, st.Screen, string(raw)); err != nil {
		b.log.Warn("ui write failed", "chat", chatID, "err", err.Error())
	}
}

// withState loads a chat's state, lets fn change it and writes it back. Every
// handler runs inside the chat's queue slot, so this read-modify-write never
// races with another update for the same chat.
func (b *Bot) withState(m *store.Member, fn func(st *uiState)) {
	st := b.uiLoad(m.ChatID)
	fn(&st)
	b.uiSave(m.ChatID, m.Key, st)
}

// view is one rendered screen: HTML text plus its inline keyboard.
type view struct {
	text string
	kb   [][]telegram.InlineKeyboardButton
}

// del removes one message. A failure is routine (already gone, older than
// 48 hours) and only ever reaches the debug log.
func (b *Bot) del(ctx context.Context, chatID, id int64) {
	if id == 0 {
		return
	}
	if err := b.tc.DeleteMessage(ctx, chatID, id); err != nil {
		b.log.Debug("delete failed", "chat", chatID, "msg", id, "err", err.Error())
	}
}

// dropUsers deletes the user's own pending messages, except keep (the message
// being handled right now, which an edit re-delivers under the same id).
func (b *Bot) dropUsers(ctx context.Context, chatID int64, st *uiState, keep int64) {
	for _, id := range st.Users {
		if id != keep {
			b.del(ctx, chatID, id)
		}
	}
	st.Users = nil
}

// spend retires the draft the chat was sitting on, so a card that was
// replaced can never be confirmed afterwards.
func (b *Bot) spend(m *store.Member, st *uiState) {
	if st.Pending == "" {
		return
	}
	if _, err := b.st.ConsumeDraft(st.Pending, m.Key); err != nil {
		b.log.Warn("stale draft spend failed", "err", err.Error())
	}
	st.Pending = ""
}

// put shows v as the chat's single bot message: edited in place when the
// message is still there, otherwise deleted and sent fresh (Rule 1).
func (b *Bot) put(ctx context.Context, chatID int64, st *uiState, v view) {
	if st.Msg != 0 {
		err := b.tc.EditMessageText(ctx, chatID, st.Msg, v.text, v.kb)
		if err == nil || isNotModified(err) {
			return
		}
		b.log.Debug("edit failed, resending", "chat", chatID, "err", err.Error())
		b.del(ctx, chatID, st.Msg)
		st.Msg = 0
	}
	b.send(ctx, chatID, st, v)
}

// replace deletes the current bot message and sends v as a brand-new one. The
// text lifecycle and pushes use it: a new message lands below the user's text
// (and makes the phone ring), an edit would not.
func (b *Bot) replace(ctx context.Context, chatID int64, st *uiState, v view) {
	b.del(ctx, chatID, st.Msg)
	st.Msg = 0
	b.send(ctx, chatID, st, v)
}

func (b *Bot) send(ctx context.Context, chatID int64, st *uiState, v view) {
	b.sendAs(ctx, chatID, st, v, false)
}

// sendAs sends v as the chat's new bot message and records when it was sent.
// silent suppresses the notification sound (the 48-hour refresh uses it).
func (b *Bot) sendAs(ctx context.Context, chatID int64, st *uiState, v view, silent bool) {
	var m *telegram.Message
	var err error
	if silent {
		m, err = b.tc.SendMessageSilent(ctx, chatID, v.text, v.kb)
	} else {
		m, err = b.tc.SendMessage(ctx, chatID, v.text, v.kb)
	}
	if err != nil {
		b.log.Warn("send failed", "chat", chatID, "err", err.Error())
		return
	}
	if m != nil {
		st.Msg = m.MessageID
		st.Sent = b.now().Unix()
	}
}

// answer acknowledges a button press so Telegram stops the button's spinner.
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

// busy reports whether the chat is in the middle of something a notification
// must not tear down (§10): a card awaiting its button, a button flow, or a
// prompt waiting for typed input. All three go stale after the draft lifetime,
// so a flow somebody walked away from cannot hide notifications for ever.
func (b *Bot) busy(m *store.Member, st *uiState) bool {
	if st.Pending != "" {
		if _, _, f := b.liveDraft(m, st.Pending); f == draftOK {
			return true
		}
	}
	waiting := st.Flow != nil || st.Screen == scSetCard
	return waiting && b.now().Unix()-st.At < int64(b.cfg.DraftTTL.Seconds())
}

// touch records that the user just did something.
func (b *Bot) touch(st *uiState) { st.At = b.now().Unix() }

// undoLive reports whether the undo button should still be offered.
func (b *Bot) undoLive(st *uiState) bool {
	return st.Undo != nil && b.now().Unix() < st.Undo.Until
}
