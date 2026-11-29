package bot

import (
	"context"
	"time"

	"github.com/thugbit/hisab-bot/internal/store"
)

// Telegram refuses to delete a message older than 48 hours, and an edit does
// not restart that clock. A chat that sat untouched would therefore keep a
// stale screen for good, and the next deletion (every navigation deletes the
// previous bot message) would fail, leaving two bot messages behind. So the
// scheduler re-sends any screen that has reached refreshAge while it can still
// be deleted.
const (
	refreshAge   = 46 * time.Hour
	refreshEvery = 10 * time.Minute
)

// sweepRefresh looks at every chat at most once per refreshEvery.
func (b *Bot) sweepRefresh(ctx context.Context, now time.Time) {
	b.schedMu.Lock()
	if d := now.Sub(b.lastRefresh); !b.lastRefresh.IsZero() && d >= 0 && d < refreshEvery {
		b.schedMu.Unlock()
		return
	}
	b.lastRefresh = now
	b.schedMu.Unlock()

	for _, mem := range b.snapshot() {
		key := mem.Key
		b.enqueue(mem.ChatID, func() { b.refreshChat(ctx, key, now) })
	}
}

// refreshChat replaces the chat's current bot message with a silent copy once
// the message is refreshAge old (by send time).
//
//   - An idle chat gets the very same screen again.
//   - A chat that is mid-way through something (a card, a flow, a typed
//     prompt, a user message waiting for its card) is long past its draft
//     lifetime by now: the pending work is cancelled, the user's messages are
//     deleted and a fresh main menu takes the screen.
//
// The new message goes out first and the old one is deleted after, so the chat
// is never empty and a failed send leaves the old screen in place.
func (b *Bot) refreshChat(ctx context.Context, key string, now time.Time) {
	m, err := b.st.MemberByKey(key)
	if err != nil || m == nil {
		return
	}
	st := b.uiLoad(m.ChatID)
	if st.Msg == 0 {
		return
	}
	if st.Sent == 0 {
		// A row written before send times were tracked: its age is unknown,
		// so the clock starts now.
		st.Sent = now.Unix()
		b.uiSave(m.ChatID, m.Key, st)
		return
	}
	if now.Unix()-st.Sent < int64(refreshAge.Seconds()) {
		return
	}

	if b.midFlow(&st) {
		b.log.Info("refresh: cancelling a flow left over from two days ago", "member", m.Key)
		b.takeOver(ctx, m, &st, scHome)
	}
	b.refreshScreen(ctx, m, &st)
	b.uiSave(m.ChatID, m.Key, st)
}

// midFlow reports whether the chat holds anything beyond a plain screen: a
// draft behind a card, a button flow, a typed-input prompt or user messages
// kept visible until a card resolves.
func (b *Bot) midFlow(st *uiState) bool {
	return st.Pending != "" || st.Flow != nil || len(st.Users) > 0 || st.Screen == scSetCard
}

// refreshScreen sends the chat's current screen again, silently, and deletes
// the old message. A screen that cannot be rebuilt becomes the main menu.
func (b *Bot) refreshScreen(ctx context.Context, m *store.Member, st *uiState) {
	v, ok := b.build(m, st)
	if !ok {
		b.takeOver(ctx, m, st, scHome)
		v, _ = b.build(m, st)
	}
	old := st.Msg
	st.Msg = 0
	b.sendAs(ctx, m.ChatID, st, v, true)
	if st.Msg == 0 {
		st.Msg = old // the send failed: keep the old screen, try again next sweep
		return
	}
	b.del(ctx, m.ChatID, old)
	if st.Screen == scHome {
		st.Banners = nil // shown once, then gone
	}
}
