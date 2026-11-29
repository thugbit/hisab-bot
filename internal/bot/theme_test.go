package bot

import (
	"os"
	"strings"
	"testing"

	"github.com/thugbit/hisab-bot/internal/store"
)

// retired lists every glyph the restyle removed. Variation selectors are left
// off on purpose: the base code point catches both the text and the emoji
// spelling. 🔸 is deliberately absent: it is the «I owe» marker now.
var retired = []string{
	"✅", "❌", "🟢", "🔴", "🔙", "🏠", "💰", "💸", "📊", "📜", "⚙", "🧰", "➕", "✍", "🤔", "🔔",
	"⏰", "⬜", "➡", "⚠", "⛔", "🎉", "👤", "🧮", "💳",
	// replaced along the way: section headers are bars now, notes plain italics
	"💵", "📝", "👥", "🙂", "ℹ", "✏", "↩️",
}

// TestNoRetiredGlyphsInTheCode reads every non-test source file of the
// package, comments included, and fails on any glyph of the old palette.
func TestNoRetiredGlyphsInTheCode(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		for i, line := range strings.Split(string(raw), "\n") {
			for _, g := range retired {
				if strings.Contains(line, g) {
					t.Errorf("%s:%d uses the retired glyph %q: %s", name, i+1, g, strings.TrimSpace(line))
				}
			}
		}
	}
	if checked < 10 {
		t.Fatalf("only %d source files checked: is the test running in the package directory?", checked)
	}
}

// TestPaletteLiterals pins the palette to the exact strings the design asks
// for, so a typo in a constant cannot hide behind tests that use the same
// constant.
func TestPaletteLiterals(t *testing.T) {
	for got, want := range map[string]string{
		btnBack:                    "↩︎ بازگشت",
		btnHome:                    "⌂ منوی اصلی",
		btnConfirm:                 "✓ تایید",
		btnCancel:                  "✕ لغو",
		btnYes:                     "✓ بله",
		btnContinue:                "ادامه ◂",
		btnNoReason:                "بدون توضیح",
		btnBalances:                "🪙 موجودی و بدهی‌ها",
		btnAdvanced:                "🗂 جزئیات پیشرفته",
		btnUndo:                    "↺ لغو آخرین ثبت",
		btnAdd:                     "🖋 ثبت حساب",
		btnHistory:                 "🗓 تاریخچه حساب‌ها",
		btnCards:                   "🏦 شماره کارت‌ها",
		btnSettings:                "🎛 تنظیمات",
		btnEditCard:                "✎ تغییر شماره کارت من",
		btnSpend:                   "🛍 من خرج کردم",
		btnOwed:                    "🔹 کسی به من بدهکاره",
		btnOwe:                     "🔸 من به کسی بدهکارم",
		settleBtn("ممد"):           "🤝 با ممد تسویه کردم",
		toggleBtn(true, "عرفان"):   "◉ عرفان",
		toggleBtn(false, "عرفان"):  "○ عرفان",
		section("بعد از ثبت"):      "▍<b>بعد از ثبت</b>",
		title(glyphBrand, nameApp): "🪙 <b>حیساب بات</b>",
		oweLine("ممد", "۱۰۰٬۰۰۰ تومان"):    "🔸 به ممد ۱۰۰٬۰۰۰ تومان بدهکاری",
		owedLine("عرفان", "۲۳۴٬۰۰۰ تومان"): "🔹 عرفان ۲۳۴٬۰۰۰ تومان بهت بدهکاره",
		evenLine("عرفان"):                  "▫️ با عرفان حساب صافه",
		textAllSettled:                     "▫️ با هیچکس حساب باز نداری",
		textAccessDenied:                   "🔒 دسترسی نداری",
		textTextOnly:                       "<i>فقط متن، لطفاً</i>",
		toastConfirmed:                     "ثبت شد ✓",
		toastStaleMenu:                     "این منو قدیمیه",
		toastExpired:                       "این مورد منقضی شده",
		textCardFlagged:                    "⚑ شماره کارتت معتبر به نظر نمیرسه، از تنظیمات اصلاحش کن",
		quickEntryHint:                     "🖋 ثبت سریع: <i>فقط بنویس، مثلاً «عرفان به من ۲۰۰ بستنی»</i>",
		textAnnounce:                       "🪙 <b>نسخه ۳ حیساب بات آماده‌ست</b>\n\nبرای شروع /start رو بزن.",
	} {
		if got != want {
			t.Errorf("palette drift:\n got  %q\n want %q", got, want)
		}
	}
}

// TestRestyleOption: the parser's clarification labels keep their text and
// only swap the leading direction circle.
func TestRestyleOption(t *testing.T) {
	for in, want := range map[string]string{
		"\U0001F7E2 ممد کل ۱۰۰ رو بهم بدهکاره": "🔹 ممد کل ۱۰۰ رو بهم بدهکاره",
		"\U0001F534 من به ممد بدهکارم":         "🔸 من به ممد بدهکارم",
		"➗ نصف‌نصف (من و ممد)":                 "➗ نصف‌نصف (من و ممد)",
		"🔹 already new":                        "🔹 already new",
		"x \U0001F7E2 stays inside":            "x \U0001F7E2 stays inside",
	} {
		if got := restyleOption(in); got != want {
			t.Errorf("restyleOption(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestMainMenuText pins the whole main menu, byte for byte.
func TestMainMenuText(t *testing.T) {
	h := newHarness(t)
	h.seed(
		store.Entry{Debtor: "erfan", Creditor: "ali", Amount: 234000},
		store.Entry{Debtor: "ali", Creditor: "mamad", Amount: 100000},
	)
	got := h.start(ali).Text
	want := strings.Join([]string{
		"🪙 <b>حیساب بات</b> · علی",
		"",
		"▍<b>خلاصه حساب‌ها</b>",
		"🔹 عرفان ۲۳۴٬۰۰۰ تومان بهت بدهکاره",
		"🔸 به ممد ۱۰۰٬۰۰۰ تومان بدهکاری",
		"",
		"🖋 ثبت سریع: <i>فقط بنویس، مثلاً «عرفان به من ۲۰۰ بستنی»</i>",
	}, "\n")
	if got != want {
		t.Fatalf("main menu text:\n got  %q\n want %q", got, want)
	}
}

// TestNoScreenEndsWithABlankLine walks the screens and checks the layout
// rules: no trailing newline, never two blank lines in a row, no «———» rule.
func TestNoScreenEndsWithABlankLine(t *testing.T) {
	h := newHarness(t)
	h.seed(
		store.Entry{Debtor: "erfan", Creditor: "ali", Amount: 234000},
		store.Entry{Debtor: "ali", Creditor: "mamad", Amount: 100000},
	)
	check := func(label string) {
		t.Helper()
		for _, m := range h.f.bots(ali) {
			if strings.HasSuffix(m.Text, "\n") || strings.HasPrefix(m.Text, "\n") {
				t.Errorf("%s: text starts or ends with a newline: %q", label, m.Text)
			}
			if strings.Contains(m.Text, "\n\n\n") {
				t.Errorf("%s: two blank lines in a row: %q", label, m.Text)
			}
			if strings.Contains(m.Text, "———") || strings.Contains(m.Text, "───") {
				t.Errorf("%s: decorative separator: %q", label, m.Text)
			}
		}
	}
	h.start(ali)
	check("home")
	h.press(ali, "موجودی")
	check("balances")
	h.press(ali, "بازگشت")
	h.press(ali, "جزئیات")
	check("advanced")
	h.press(ali, "تاریخچه")
	check("history picker")
	h.press(ali, "ممد")
	check("history")
	h.press(ali, "بازگشت")
	h.press(ali, "بازگشت")
	h.press(ali, "شماره کارت")
	check("cards")
	h.press(ali, "بازگشت")
	h.press(ali, "تنظیمات")
	check("settings")
	h.press(ali, "تغییر شماره")
	check("card prompt")
}
