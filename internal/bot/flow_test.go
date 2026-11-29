package bot

import (
	"testing"

	"github.com/thugbit/hisab-bot/internal/money"
	"github.com/thugbit/hisab-bot/internal/store"
)

// toggle presses the participant button of key on the current screen.
func (h *harness) toggle(chat int64, key string) {
	h.t.Helper()
	h.pressData(chat, chat, h.f.screen(h.t, chat).ID, "fl:p:"+key)
}

// openSpend walks «ثبت حساب» → «من خرج کردم» from the main menu.
func (h *harness) openSpend(chat int64) {
	h.t.Helper()
	h.start(chat)
	h.press(chat, "جزئیات پیشرفته")
	h.press(chat, "ثبت حساب")
	h.press(chat, "من خرج کردم")
}

// TestSpendSplitRules is §7 / §4.5: the sender is pre-selected, and each
// participant set splits with ceil rounding.
func TestSpendSplitRules(t *testing.T) {
	cases := []struct {
		name   string
		toggle []string // buttons pressed after the default (me selected)
		want   map[string]int64
	}{
		{"me and two others, three ways", []string{"erfan", "mamad"},
			map[string]int64{"erfan": 233334, "mamad": 233334}},
		{"me and one other, two ways", []string{"erfan"},
			map[string]int64{"erfan": 350000}},
		{"one other without me, the full amount", []string{"me", "erfan"},
			map[string]int64{"erfan": 700000}},
		{"two others without me, two ways", []string{"me", "erfan", "mamad"},
			map[string]int64{"erfan": 350000, "mamad": 350000}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			h.openSpend(ali)
			who := h.f.screen(t, ali)
			if who.Labels[0] != toggleBtn(true, "من") || who.Labels[1] != toggleBtn(false, "عرفان") || who.Labels[2] != toggleBtn(false, "ممد") {
				t.Fatalf("«من» must be pre-selected: %v", who.Labels)
			}
			for _, k := range c.toggle {
				if k == "me" {
					k = "ali"
				}
				h.toggle(ali, k)
			}
			h.press(ali, "ادامه")
			contains(t, h.f.screen(t, ali).Text, "مبلغ")
			h.say(ali, "۷۰۰")
			contains(t, h.f.screen(t, ali).Text, "۷۰۰٬۰۰۰ تومان", "بدون توضیح")
			h.say(ali, "بنزین")

			// Typed replies are deleted: only the preview is in the chat.
			preview := h.f.screen(t, ali)
			if len(h.f.live(ali)) != 1 {
				t.Fatalf("typed replies must be deleted: %s", dump(h.f.live(ali)))
			}
			contains(t, preview.Text, glyphReceipt, "تایید ثبت", glyphSpend+" خرج «بنزین» — ۷۰۰٬۰۰۰ تومان", section("بعد از ثبت"))
			for key, share := range c.want {
				contains(t, preview.Text, h.b.displayName(key)+" "+money.Format(share)+" به تو بدهکار میشه")
			}
			h.pressOK(ali)
			for _, other := range []string{"erfan", "mamad"} {
				if got := h.net(other, "ali"); got != c.want[other] {
					t.Errorf("%s owes ali %d, want %d", other, got, c.want[other])
				}
			}
			contains(t, h.f.screen(t, ali).Text, homeTitle)
		})
	}
}

func TestSpendNeedsSomeoneElse(t *testing.T) {
	h := newHarness(t)
	h.openSpend(ali)
	h.press(ali, "ادامه") // only «من» selected
	if got := h.f.lastAnswer(); got != "حداقل یک نفر دیگه رو انتخاب کن" {
		t.Fatalf("toast = %q", got)
	}
	contains(t, h.f.screen(t, ali).Text, "خرج بین چه کسانی")
}

// TestOwedAndOweFlows are §7.2 and §7.3.
func TestOwedAndOweFlows(t *testing.T) {
	h := newHarness(t)
	h.start(ali)
	h.press(ali, "جزئیات پیشرفته")
	h.press(ali, "ثبت حساب")
	h.press(ali, "کسی به من بدهکاره")
	h.press(ali, "ممد")
	h.say(ali, "۲۰۰")
	h.press(ali, "بدون توضیح")
	preview := h.f.screen(t, ali)
	contains(t, preview.Text, "ممد ۲۰۰٬۰۰۰ به تو بدهکار میشه")
	h.pressOK(ali)
	if h.net("mamad", "ali") != 200000 {
		t.Fatal("owed flow did not record mamad -> ali")
	}

	h.press(ali, "جزئیات پیشرفته")
	h.press(ali, "ثبت حساب")
	h.press(ali, "من به کسی بدهکارم")
	h.press(ali, "عرفان")
	h.say(ali, "۱٫۵ میلیون")
	h.say(ali, "اجاره")
	contains(t, h.f.screen(t, ali).Text, "تو ۱٬۵۰۰٬۰۰۰ به عرفان بدهکار میشی", "«اجاره»")
	h.pressOK(ali)
	if h.net("ali", "erfan") != 1500000 {
		t.Fatalf("owe flow net = %d, want 1500000", h.net("ali", "erfan"))
	}
}

// TestFlowBackAndCancel: every step has «بازگشت» to the previous step and «لغو».
func TestFlowBackAndCancel(t *testing.T) {
	h := newHarness(t)
	h.openSpend(ali)
	h.toggle(ali, "erfan")
	h.press(ali, "ادامه")
	h.say(ali, "۱۰۰")

	steps := []string{"بدون توضیح"} // reason screen
	if !h.hasButton(ali, steps[0]) {
		t.Fatalf("not on the reason step: %v", h.f.screen(t, ali).Labels)
	}
	h.press(ali, "بازگشت") // → amount
	contains(t, h.f.screen(t, ali).Text, "مبلغ")
	h.press(ali, "بازگشت") // → participants, selection kept
	who := h.f.screen(t, ali)
	if who.Labels[1] != toggleBtn(true, "عرفان") {
		t.Fatalf("going back must keep the selection: %v", who.Labels)
	}
	h.press(ali, "بازگشت") // → type picker
	contains(t, h.f.screen(t, ali).Text, "چه حسابی می‌خوای ثبت کنی")
	h.press(ali, "بازگشت") // → advanced menu
	contains(t, h.f.screen(t, ali).Text, "جزئیات پیشرفته")

	// Preview: back goes to the reason step, cancel leaves nothing behind.
	h.press(ali, "ثبت حساب")
	h.press(ali, "کسی به من بدهکاره")
	h.press(ali, "ممد")
	h.say(ali, "۱۰۰")
	h.press(ali, "بدون توضیح")
	preview := h.f.screen(t, ali)
	h.press(ali, "بازگشت")
	contains(t, h.f.screen(t, ali).Text, "بابت چی بوده")
	if d, _ := h.b.st.GetDraft(preview.Data[0][len("ok:"):]); d == nil || d.ConsumedAt == nil {
		t.Fatal("leaving the preview must spend its draft")
	}
	h.press(ali, "بدون توضیح")
	h.press(ali, "لغو")
	contains(t, h.f.screen(t, ali).Text, homeTitle)
	if h.net("mamad", "ali") != 0 {
		t.Fatal("cancel wrote an entry")
	}
	// The cancelled flow is gone: stale forward navigation is refused.
	h.pressData(ali, ali, h.f.screen(t, ali).ID, "nav:add.reason")
	contains(t, h.f.screen(t, ali).Text, homeTitle)
}

// TestFlowAmountErrors: a bad amount is reported in the same prompt message.
func TestFlowAmountErrors(t *testing.T) {
	h := newHarness(t)
	h.start(ali)
	h.press(ali, "جزئیات پیشرفته")
	h.press(ali, "ثبت حساب")
	h.press(ali, "کسی به من بدهکاره")
	h.press(ali, "ممد")
	prompt := h.f.screen(t, ali)

	for text, want := range map[string]string{
		"سلام":        "مبلغ رو با عدد بنویس",
		"۰":           "بیشتر از صفر",
		"-۵۰":         "بیشتر از صفر",
		"۹۹۹۹۹۹۹۹۹۹۹": "خیلی زیاده",
		"۲ تومن":      "دقیق‌تر",
	} {
		id := h.say(ali, text)
		cur := h.f.screen(t, ali)
		if cur.ID != prompt.ID {
			t.Fatalf("%q: the error must be shown in the same prompt message", text)
		}
		contains(t, cur.Text, glyphFlag, want)
		for _, m := range h.f.live(ali) {
			if m.ID == id {
				t.Fatalf("%q: the typed reply was not deleted", text)
			}
		}
	}
	// The bare-number rule applies to typed amounts: 200 means 200,000.
	h.say(ali, "۲۰۰")
	contains(t, h.f.screen(t, ali).Text, "۲۰۰٬۰۰۰ تومان")
	// A reason that is too long is refused in place.
	h.say(ali, "این یک توضیح خیلی خیلی خیلی خیلی طولانی است که از چهل حرف بیشتر میشود")
	contains(t, h.f.screen(t, ali).Text, "حداکثر ۴۰ حرف")
}

// TestPreviewShowsBeforeAndAfter: the preview carries each person's share and
// the resulting nets, in both directions.
func TestPreviewShowsBeforeAndAfter(t *testing.T) {
	h := newHarness(t)
	h.seed(
		store.Entry{Debtor: "mamad", Creditor: "ali", Amount: 120000},
		store.Entry{Debtor: "ali", Creditor: "erfan", Amount: 50000},
	)
	h.say(ali, "۷۴۰ کشیدم برای بنزین بین ممد و عرفان")
	text := h.f.bots(ali)[0].Text
	contains(t, text,
		"۱) "+glyphSpend+" خرج «بنزین» — ۷۴۰٬۰۰۰ تومان",
		"سه‌نفره (تو، ممد، عرفان) ← نفری ۲۴۶٬۶۶۷",
		glyphBullet+" ممد ۲۴۶٬۶۶۷ به تو بدهکار میشه",
		glyphBullet+" عرفان ۲۴۶٬۶۶۷ به تو بدهکار میشه",
		section("بعد از ثبت"),
		"ممد: ۱۲۰٬۰۰۰ ← ۳۶۶٬۶۶۷ به تو بدهکار",
		"عرفان: تو ۵۰٬۰۰۰ بدهکار بودی ← عرفان ۱۹۶٬۶۶۷ به تو بدهکار",
	)
}
