package bot

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thugbit/hisab-bot/internal/store"
)

// friday1803 is the Friday the reminder tests run on, three minutes after the
// 18:00 slot (a boot or a slow tick that late must still deliver).
var friday1803 = time.Date(2026, 11, 27, 18, 3, 0, 0, time.UTC)

// TestReminderListsEveryCreditor: one screen per debtor, one block per person
// they owe, each with that person's card under it; one settle button each.
func TestReminderListsEveryCreditor(t *testing.T) {
	h := newHarness(t)
	h.seed(
		store.Entry{Debtor: "ali", Creditor: "mamad", Amount: 100000},
		store.Entry{Debtor: "ali", Creditor: "erfan", Amount: 50000},
		store.Entry{Debtor: "erfan", Creditor: "mamad", Amount: 70000},
	)
	h.start(ali)
	h.start(erfan)
	h.start(mamad)
	oldAli := h.f.screen(t, ali).ID

	h.b.tick(ctxBG(), friday1803)
	h.b.wait()

	rem := h.f.screen(t, ali)
	if rem.ID == oldAli {
		t.Fatal("the reminder replaces the idle menu with a new message")
	}
	want := strings.Join([]string{
		"⏳ <b>یادآوری هفتگی</b>",
		"",
		"🔸 به عرفان ۵۰٬۰۰۰ تومان بدهکاری",
		"🏦 <code>6037 9911 1111 1111</code> ⚑", // Erfan's card is flagged for review
		"",
		"🔸 به ممد ۱۰۰٬۰۰۰ تومان بدهکاری",
		"🏦 <code>6037 9999 9888 8777</code>",
	}, "\n")
	if rem.Text != want {
		t.Fatalf("reminder text:\n got  %q\n want %q", rem.Text, want)
	}
	if got := strings.Join(rem.Labels, "|"); got != "🤝 با عرفان تسویه کردم|🤝 با ممد تسویه کردم|⌂ منوی اصلی" {
		t.Fatalf("reminder buttons = %s", got)
	}

	// Erfan owes Mamad, so he gets one too, with just that one creditor.
	e := h.f.screen(t, erfan)
	contains(t, e.Text, "🔸 به ممد ۷۰٬۰۰۰ تومان بدهکاری")
	notContains(t, e.Text, "عرفان")
	// Mamad owes nobody: his menu is untouched.
	if cur := h.f.live(mamad); len(cur) != 1 || strings.Contains(cur[0].Text, "یادآوری") {
		t.Fatalf("a member who owes nobody was disturbed: %s", dump(cur))
	}

	// Every settle button leads to its own confirmation.
	h.press(ali, "با عرفان")
	contains(t, h.f.screen(t, ali).Text, "کل حساب با عرفان (۵۰٬۰۰۰ تومان) تسویه بشه؟")
}

// TestReminderBannerListsEveryCreditorWhenBusy: a busy member gets the same
// facts as a banner on the next menu.
func TestReminderBannerListsEveryCreditorWhenBusy(t *testing.T) {
	h := newHarness(t)
	h.seed(
		store.Entry{Debtor: "ali", Creditor: "mamad", Amount: 100000},
		store.Entry{Debtor: "ali", Creditor: "erfan", Amount: 50000},
	)
	h.start(ali)
	h.say(ali, "ممد به من ۵۰ پیتزا") // a card is pending
	h.b.tick(ctxBG(), friday1803)
	h.b.wait()
	contains(t, h.f.bots(ali)[0].Text, "تایید ثبت") // untouched
	h.press(ali, "لغو")
	contains(t, h.f.screen(t, ali).Text,
		glyphReminder+" <b>یادآوری هفتگی</b>: به عرفان ۵۰٬۰۰۰ تومان و به ممد ۱۰۰٬۰۰۰ تومان بدهکاری")
}

// TestReminderSurvivesARestart: the sent-day marker is in the database. A boot
// at 18:03 delivers when nothing went out yet, and no second process, however
// many times it restarts, ever repeats it that day.
func TestReminderSurvivesARestart(t *testing.T) {
	h := newHarness(t)
	h.seed(store.Entry{Debtor: "ali", Creditor: "mamad", Amount: 100000})
	h.start(ali)

	// The process was down at 18:00 and comes up at 18:03: still delivered.
	h.restart()
	h.b.tick(ctxBG(), friday1803)
	h.b.wait()
	first := h.f.screen(t, ali)
	contains(t, first.Text, "یادآوری هفتگی")
	sent := h.f.count("sendMessage")

	// Restart again, the in-memory marker is gone: nothing more is sent.
	h.restart()
	h.b.tick(ctxBG(), friday1803.Add(2*time.Minute))
	h.b.wait()
	h.restart()
	h.b.tick(ctxBG(), friday1803.Add(5*time.Minute))
	h.b.wait()
	if n := h.f.count("sendMessage"); n != sent {
		t.Fatalf("the reminder was sent again after a restart (%d sends, want %d)", n, sent)
	}
	if cur := h.f.screen(t, ali); cur.ID != first.ID {
		t.Fatalf("the reminder message changed across restarts: %s", dump(h.f.live(ali)))
	}

	v, ok, err := h.b.st.Meta(metaReminderDay)
	if err != nil || !ok || v != "20261127" {
		t.Fatalf("persisted reminder day = %q (ok %v, err %v), want 20261127", v, ok, err)
	}

	// The next Friday is a new day: it goes out again.
	h.b.tick(ctxBG(), friday1803.AddDate(0, 0, 7))
	h.b.wait()
	if h.f.count("sendMessage") <= sent {
		t.Fatal("next week's reminder was swallowed by the marker")
	}
}

// TestReminderNeedsNoDebtNoMessage: nobody owing anything means nothing is
// sent, and the day is still claimed (no retry storm every tick).
func TestReminderNeedsNoDebtNoMessage(t *testing.T) {
	h := newHarness(t)
	h.start(ali)
	before := h.f.count("sendMessage")
	h.b.tick(ctxBG(), friday1803)
	h.b.wait()
	if h.f.count("sendMessage") != before {
		t.Fatal("a reminder went to somebody who owes nothing")
	}
}

// ---- configuration: the reminder cannot be switched off ----

func TestReminderConfigFallsBackToTheDefault(t *testing.T) {
	cases := []struct {
		env      string
		week     time.Weekday
		hour     int
		min      int
		wantWarn bool
	}{
		{"", time.Friday, 18, 0, false},
		{"   ", time.Friday, 18, 0, false},
		{"SAT 09:30", time.Saturday, 9, 30, false},
		{"sun 7:05", time.Sunday, 7, 5, false},
		{"off", time.Friday, 18, 0, true},
		{"none", time.Friday, 18, 0, true},
		{"disabled", time.Friday, 18, 0, true},
		{"0", time.Friday, 18, 0, true},
		{"FUN 18:00", time.Friday, 18, 0, true},
		{"FRI 25:00", time.Friday, 18, 0, true},
		{"FRI 18:61", time.Friday, 18, 0, true},
		{"FRI", time.Friday, 18, 0, true},
		{"* * * * *", time.Friday, 18, 0, true},
	}
	for _, c := range cases {
		t.Setenv("BOT_TOKEN", "x")
		t.Setenv("REMINDER_CRON", c.env)
		cfg, err := ConfigFromEnv()
		if err != nil {
			t.Fatalf("REMINDER_CRON=%q must not fail the boot: %v", c.env, err)
		}
		if cfg.ReminderWeek != c.week || cfg.ReminderHour != c.hour || cfg.ReminderMin != c.min {
			t.Errorf("REMINDER_CRON=%q -> %v %02d:%02d, want %v %02d:%02d",
				c.env, cfg.ReminderWeek, cfg.ReminderHour, cfg.ReminderMin, c.week, c.hour, c.min)
		}
		if got := len(cfg.Warnings) > 0; got != c.wantWarn {
			t.Errorf("REMINDER_CRON=%q warnings = %v, want a warning: %v", c.env, cfg.Warnings, c.wantWarn)
		}
	}
}

// TestConfigWarningsReachTheLog: New logs what ConfigFromEnv worked around.
func TestConfigWarningsReachTheLog(t *testing.T) {
	h := newHarness(t)
	cfg := h.cfg
	cfg.DBPath = h.dir + "/other.db"
	cfg.Warnings = []string{`REMINDER_CRON="off" is not usable; using the default "FRI 18:00"`}
	b, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	b.Close()
	raw, err := os.ReadFile(cfg.LogPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "config warning") || !strings.Contains(string(raw), `REMINDER_CRON=\"off\" is not usable`) {
		t.Fatalf("the warning is not in the log:\n%s", raw)
	}
}
