package bot

import (
	"context"
	"time"
)

// scheduleLoop drives the two timers the spec fixes: the daily 04:00 Tehran
// retention sweep and the weekly Friday 18:00 Tehran reminder. It runs next
// to the poller and touches only immutable config, so a slow Telegram call
// cannot delay either.
func (b *Bot) scheduleLoop(ctx context.Context, stop <-chan struct{}) {
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-stop:
			return
		case now := <-t.C:
			b.tick(ctx, now)
		}
	}
}

// tick runs one scheduler pass. Every step is idempotent, so a restart in the
// middle of a window can only ever repeat work, never double-count it.
func (b *Bot) tick(ctx context.Context, now time.Time) {
	loc := now.In(b.cfg.Location)
	b.sweepDrafts(now)
	b.sweepRetention(loc)
	b.sweepReminder(ctx, loc)
}

// sweepDrafts keeps the pending-card table honest between user actions so an
// expired card fails closed the moment it is pressed rather than at 04:00.
func (b *Bot) sweepDrafts(now time.Time) {
	n, err := b.st.ExpireDrafts(now)
	if err != nil {
		b.log.Warn("expire drafts failed", "err", err.Error())
		return
	}
	if n > 0 {
		b.log.Info("expired drafts", "count", n)
	}
}

// sweepRetention runs once per Tehran day after 04:00: fold history older
// than the retention window into carry (never moving a balance), retire
// expired drafts and rotate the bounded log.
func (b *Bot) sweepRetention(loc time.Time) {
	if loc.Hour() < 4 {
		return
	}
	day := dayKey(loc)
	b.schedMu.Lock()
	if b.lastSweepDay == day {
		b.schedMu.Unlock()
		return
	}
	b.lastSweepDay = day
	b.schedMu.Unlock()

	cutoff := loc.AddDate(0, 0, -b.cfg.RetainDays)
	pruned, err := b.st.Retain(cutoff)
	if err != nil {
		b.log.Error("retention failed", "err", err.Error())
		return
	}
	b.lw.Rotate()
	b.lw.Prune()
	b.log.Info("retention sweep", "pruned", pruned, "cutoff", cutoff.Format(time.DateOnly))
}

// sweepReminder fires once per scheduled weekday inside a ten-minute window,
// so a missed tick (a restart, a slow poll) still delivers that week.
func (b *Bot) sweepReminder(ctx context.Context, loc time.Time) {
	if loc.Weekday() != b.cfg.ReminderWeek {
		return
	}
	if loc.Hour() != b.cfg.ReminderHour {
		return
	}
	min := loc.Minute()
	if min < b.cfg.ReminderMin || min > b.cfg.ReminderMin+9 {
		return
	}
	day := dayKey(loc)
	b.schedMu.Lock()
	if b.lastReminderDay == day {
		b.schedMu.Unlock()
		return
	}
	b.lastReminderDay = day
	b.schedMu.Unlock()

	b.log.Info("sending weekly reminder", "weekday", loc.Weekday().String(),
		"hour", b.cfg.ReminderHour, "members", len(b.snapshot()))
	for _, m := range b.snapshot() {
		b.push(ctx, m.ChatID, m.Key, b.reminderText(), homeKeyboard())
	}
}

func (b *Bot) reminderText() string {
	return "📢 یادآوری هفتگی حساب‌ها\n\n" +
		"حساب‌های باز رو صفر کنید تا کسی یادش نره. " + faWeekday(b.cfg.ReminderWeek) +
		"‌ها ساعت " + twoDigits(b.cfg.ReminderHour) + ":" + twoDigits(b.cfg.ReminderMin) +
		" یادآوری می‌کنم."
}

func twoDigits(n int) string {
	if n < 10 {
		return "0" + string(rune('0'+n))
	}
	return string(rune('0'+n/10)) + string(rune('0'+n%10))
}
