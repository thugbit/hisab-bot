package bot

import (
	"context"
	"strconv"
	"time"
)

// metaReminderDay is the meta key holding the day key of the last weekly
// reminder run. It lives in the database, not only in memory, so a restart in
// the middle of the Friday window neither loses the reminder nor repeats it.
const metaReminderDay = "reminder_day"

// scheduleLoop drives the timers the spec fixes: the daily 04:00 Tehran
// retention sweep, the weekly Friday 18:00 Tehran reminder, the draft expiry
// and the undo-button expiry. It runs next to the poller and only enqueues
// chat work, so a slow Telegram call cannot delay it.
func (b *Bot) scheduleLoop(ctx context.Context, stop <-chan struct{}) {
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	b.log.Info("weekly reminder scheduled", "next", b.nextReminder(b.now()).Format("2006-01-02 15:04 MST"))
	for {
		select {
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
	b.sweepUndo(ctx, now)
	b.sweepRefresh(ctx, now)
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

// sweepUndo takes the «لغو آخرین ثبت» button off a main menu once its ten
// minutes are up, so the menu goes back to exactly two buttons by itself.
func (b *Bot) sweepUndo(ctx context.Context, now time.Time) {
	for _, mem := range b.snapshot() {
		key := mem.Key
		b.enqueue(mem.ChatID, func() {
			m, err := b.st.MemberByKey(key)
			if err != nil || m == nil {
				return
			}
			st := b.uiLoad(m.ChatID)
			if st.Undo == nil || now.Unix() < st.Undo.Until {
				return
			}
			st.Undo = nil
			if st.Screen == scHome {
				b.show(ctx, m, &st)
			}
			b.uiSave(m.ChatID, m.Key, st)
		})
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
// so a missed tick (a restart, a slow poll) still delivers that week. The
// reminder is always on; it is claimed in the database first, so a process
// that restarts at 18:03 sends it if the old one never did, and never sends
// it a second time that day.
func (b *Bot) sweepReminder(ctx context.Context, loc time.Time) {
	if loc.Weekday() != b.cfg.ReminderWeek {
		return
	}
	// Any time from the slot until midnight counts, so a restart or outage
	// around 18:00 delays the reminder instead of skipping the week; the
	// persisted day marker keeps it to once per day.
	if loc.Hour()*60+loc.Minute() < b.cfg.ReminderHour*60+b.cfg.ReminderMin {
		return
	}
	day := dayKey(loc)
	if !b.claimReminder(day) {
		return
	}
	defer func() {
		b.log.Info("weekly reminder scheduled", "next", b.nextReminder(loc.Add(time.Hour)).Format("2006-01-02 15:04 MST"))
	}()

	members := b.snapshot()
	b.log.Info("sending weekly reminder", "weekday", loc.Weekday().String(),
		"hour", b.cfg.ReminderHour, "members", len(members))
	for _, mem := range members {
		key := mem.Key
		b.enqueue(mem.ChatID, func() { b.deliverReminder(ctx, key) })
	}
}

// claimReminder reports whether this process may send the reminder for day,
// and records the claim in memory and in the database. The claim is written
// before anything is sent: a crash in between loses one reminder rather than
// risking two.
func (b *Bot) claimReminder(day int) bool {
	b.schedMu.Lock()
	defer b.schedMu.Unlock()
	if b.lastReminderDay == day {
		return false
	}
	want := strconv.Itoa(day)
	if v, ok, err := b.st.Meta(metaReminderDay); err != nil {
		b.log.Warn("reminder marker unreadable", "err", err.Error())
	} else if ok && v == want {
		b.lastReminderDay = day
		return false
	}
	b.lastReminderDay = day
	if err := b.st.SetMeta(metaReminderDay, want); err != nil {
		b.log.Warn("reminder marker not saved", "err", err.Error())
	}
	return true
}

// dayKey is a stable calendar-day id in t's own location, so two ticks that
// belong to the same Tehran date produce the same key.
func dayKey(t time.Time) int {
	y, m, d := t.Date()
	return y*10000 + int(m)*100 + d
}

// nextReminder is the first configured reminder slot strictly after now, in
// the bot's timezone. Used only for logging the schedule.
func (b *Bot) nextReminder(now time.Time) time.Time {
	loc := now.In(b.cfg.Location)
	t := time.Date(loc.Year(), loc.Month(), loc.Day(), b.cfg.ReminderHour, b.cfg.ReminderMin, 0, 0, b.cfg.Location)
	for !t.After(loc) || t.Weekday() != b.cfg.ReminderWeek {
		t = t.AddDate(0, 0, 1)
	}
	return t
}
