package bot

import (
	"context"
	"fmt"
	"time"

	"github.com/thugbit/hisab-bot/internal/store"
	"github.com/thugbit/hisab-bot/internal/telegram"
)

// announceText is what every member finds in their chat after the wipe.
const announceText = "🎉 <b>نسخه ۳ حیساب بات آماده‌ست!</b>\n\nبرای شروع /start رو بزن."

// announceWipeCap bounds how far below the announcement the wipe reaches.
const announceWipeCap = 5000

// Announce is the one-shot `hisab-bot announce`: for every member it sends the
// announcement, deletes the old chat history beneath it, and records the
// announcement as the member's current screen so /start later replaces it.
//
// It must run while the regular bot is stopped: both would otherwise write
// the same ui_state rows.
func (b *Bot) Announce(ctx context.Context) error {
	var firstErr error
	for _, m := range b.snapshot() {
		if err := b.announceTo(ctx, m); err != nil {
			b.log.Error("announce failed", "member", m.Key, "err", err.Error())
			if firstErr == nil {
				firstErr = fmt.Errorf("announce to %s: %w", m.Key, err)
			}
			continue
		}
		b.log.Info("announced", "member", m.Key)
	}
	return firstErr
}

func (b *Bot) announceTo(ctx context.Context, m store.Member) error {
	// Sending first is how the latest message id is learned: ids in a chat
	// only grow, so everything older than the announcement is history.
	var sent *telegram.Message
	err := b.retry429(ctx, func() error {
		var e error
		sent, e = b.tc.SendMessage(ctx, m.ChatID, announceText, nil)
		return e
	})
	if err != nil {
		return err
	}
	last := sent.MessageID

	// deleteMessages answers true even for ids that no longer exist, so the
	// walk simply covers the whole range down to id 1 (or the cap).
	floor := last - 1 - announceWipeCap // exclusive: ids floor+1 .. last-1 are walked
	if floor < 0 {
		floor = 0
	}
	for hi := last - 1; hi > floor; hi -= telegram.MaxDeleteBatch {
		lo := hi - telegram.MaxDeleteBatch + 1
		if lo <= floor {
			lo = floor + 1
		}
		ids := make([]int64, 0, hi-lo+1)
		for id := hi; id >= lo; id-- {
			ids = append(ids, id)
		}
		if err := b.retry429(ctx, func() error { return b.tc.DeleteMessages(ctx, m.ChatID, ids) }); err != nil {
			b.log.Debug("wipe batch failed, retrying one by one", "member", m.Key, "from", hi, "err", err.Error())
			// A batch can be refused as a whole (e.g. it mixes messages older
			// than 48h); fall back so the deletable ones still go.
			for _, id := range ids {
				_ = b.retry429(ctx, func() error { return b.tc.DeleteMessage(ctx, m.ChatID, id) })
			}
		}
		if err := sleepCtx(ctx, b.announceGap); err != nil {
			return err
		}
	}

	// A clean slate: the announcement is the only thing /start has to replace.
	b.uiSave(m.ChatID, m.Key, uiState{Msg: last})
	return nil
}

// retry429 runs call, waiting out Telegram's flood control (429 retry_after)
// a few times before giving up.
func (b *Bot) retry429(ctx context.Context, call func() error) error {
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		if err = call(); err == nil {
			return nil
		}
		wait, limited := telegram.RetryAfter(err)
		if !limited {
			return err
		}
		b.log.Info("telegram flood control, waiting", "seconds", wait)
		if e := sleepCtx(ctx, time.Duration(wait)*b.floodUnit); e != nil {
			return e
		}
	}
	return err
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
