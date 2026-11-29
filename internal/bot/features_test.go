package bot

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/thugbit/hisab-bot/internal/store"
)

// ---- §6.1 main menu ----

func TestMainMenuLayout(t *testing.T) {
	h := newHarness(t)
	menu := h.start(ali)

	if len(menu.Labels) != 2 || menu.Labels[0] != btnBalances || menu.Labels[1] != btnAdvanced {
		t.Fatalf("the main menu has exactly two buttons: %v", menu.Labels)
	}
	contains(t, menu.Text,
		homeTitle+" "+glyphDot+" علی", section("خلاصه حساب‌ها"),
		textAllSettled,
		quickEntryHint)
	if regexp.MustCompile(`[0-9۰-۹]{2,4}[/.\-][0-9۰-۹]{1,2}[/.\-][0-9۰-۹]{1,2}`).MatchString(menu.Text) {
		t.Fatalf("no dates anywhere but History: %s", menu.Text)
	}

	h.seed(
		store.Entry{Debtor: "erfan", Creditor: "ali", Amount: 234000},
		store.Entry{Debtor: "ali", Creditor: "mamad", Amount: 100000},
	)
	h.say(ali, "/start")
	menu = h.f.screen(t, ali)
	contains(t, menu.Text, glyphOwe+" به ممد ۱۰۰٬۰۰۰ تومان بدهکاری", glyphOwed+" عرفان ۲۳۴٬۰۰۰ تومان بهت بدهکاره")
	notContains(t, menu.Text, "هیچکس")

	// One zero pair among open ones: «▫️ با X حساب صافه».
	h.seed(store.Entry{Debtor: "mamad", Creditor: "ali", Amount: 100000})
	h.say(ali, "/start")
	contains(t, h.f.screen(t, ali).Text, glyphOwed+" عرفان ۲۳۴٬۰۰۰ تومان بهت بدهکاره", glyphSettled+" با ممد حساب صافه")
}

// TestNeedsReviewWarning: shown to the owner of the card, on every menu render.
func TestNeedsReviewWarning(t *testing.T) {
	h := newHarness(t)
	const warn = glyphFlag + " شماره کارتت معتبر به نظر نمیرسه، از تنظیمات اصلاحش کن"
	contains(t, h.start(erfan).Text, warn)
	notContains(t, h.start(ali).Text, warn)
	h.press(erfan, "جزئیات")
	h.press(erfan, "بازگشت")
	contains(t, h.f.screen(t, erfan).Text, warn)
}

// ---- §6.2 balances and settlement ----

func TestBalancesAndSettleButton(t *testing.T) {
	h := newHarness(t)
	h.seed(
		store.Entry{Debtor: "ali", Creditor: "mamad", Amount: 100000},
		store.Entry{Debtor: "erfan", Creditor: "ali", Amount: 234000},
	)
	h.start(ali)
	h.press(ali, "موجودی و بدهی‌ها")
	bal := h.f.screen(t, ali)
	contains(t, bal.Text,
		glyphOwe+" به ممد ۱۰۰٬۰۰۰ تومان بدهکاری",
		"<code>6037 9999 9888 8777</code>", // the creditor's card, tap-to-copy
		glyphOwed+" عرفان ۲۳۴٬۰۰۰ تومان بهت بدهکاره",
		"<code>6037 9912 3456 7893</code>") // Ali is the creditor of Erfan's debt
	for _, want := range []string{settleBtn("ممد"), settleBtn("عرفان"), btnBack} {
		if !h.hasButton(ali, want) {
			t.Errorf("balances screen lacks %q: %v", want, bal.Labels)
		}
	}
	if h.hasButton(ali, "منوی اصلی") {
		t.Error("the balances screen is one level deep: no home button")
	}

	h.press(ali, "با ممد تسویه کردم")
	conf := h.f.screen(t, ali)
	contains(t, conf.Text, "کل حساب با ممد (۱۰۰٬۰۰۰ تومان) تسویه بشه؟")
	for _, want := range []string{btnYes, btnBack, btnHome} {
		if !h.hasButton(ali, want) {
			t.Errorf("settle confirmation lacks %q: %v", want, conf.Labels)
		}
	}

	// Back goes to the balances screen, not further.
	h.press(ali, "بازگشت")
	contains(t, h.f.screen(t, ali).Text, title(glyphBrand, nameBalances))

	// Confirm: settled, Mamad notified, undo offered.
	h.press(ali, "با ممد تسویه کردم")
	h.press(ali, "بله")
	if h.net("ali", "mamad") != 0 {
		t.Fatalf("settle left net %d", h.net("ali", "mamad"))
	}
	if h.net("erfan", "ali") != 234000 {
		t.Fatal("settling with Mamad touched the Erfan pair")
	}
	contains(t, h.f.screen(t, ali).Text, homeTitle, glyphSettled+" با ممد حساب صافه")
	contains(t, h.f.screen(t, mamad).Text, glyphBanner+" علی حسابش رو با تو تسویه کرد (۱۰۰٬۰۰۰ تومان)")
	if !h.hasButton(ali, "لغو آخرین ثبت") {
		t.Fatal("a settlement can be undone too")
	}
}

// TestSettleRefusesAStaleAmount: the user confirmed 100,000; if the net moved,
// nothing is settled.
func TestSettleRefusesAStaleAmount(t *testing.T) {
	h := newHarness(t)
	h.seed(store.Entry{Debtor: "ali", Creditor: "mamad", Amount: 100000})
	h.start(ali)
	h.press(ali, "موجودی")
	h.press(ali, "با ممد تسویه کردم")

	h.seed(store.Entry{Debtor: "ali", Creditor: "mamad", Amount: 50000}) // Mamad adds a debt meanwhile
	h.press(ali, "بله")
	if h.net("ali", "mamad") != 150000 {
		t.Fatalf("a stale settlement changed the net to %d", h.net("ali", "mamad"))
	}
	contains(t, h.f.lastAnswer(), "حساب تغییر کرده")
	contains(t, h.f.screen(t, ali).Text, glyphOwe+" به ممد ۱۵۰٬۰۰۰ تومان بدهکاری")
}

// TestSettleByText is §8.7: the card shows the net and that it becomes zero.
func TestSettleByText(t *testing.T) {
	h := newHarness(t)
	h.seed(
		store.Entry{Debtor: "ali", Creditor: "mamad", Amount: 100000},
		store.Entry{Debtor: "erfan", Creditor: "ali", Amount: 40000},
	)
	h.say(ali, "با ممد تسویه کردم")
	card := h.f.bots(ali)[0]
	contains(t, card.Text, glyphSettle+" <b>تایید تسویه</b>", "ممد", "۱۰۰٬۰۰۰ تومان", "صفر میشه")
	notContains(t, card.Text, "عرفان")
	h.pressOK(ali)
	if h.net("ali", "mamad") != 0 || h.net("erfan", "ali") != 40000 {
		t.Fatal("only the Mamad pair may be settled")
	}

	h.say(ali, "با همه تسویه کردم")
	contains(t, h.f.bots(ali)[0].Text, "عرفان", "۴۰٬۰۰۰ تومان")
	h.pressOK(ali)
	if h.net("erfan", "ali") != 0 {
		t.Fatal("settle-all left the Erfan pair open")
	}

	// A bare «تسویه» asks which pair.
	h.seed(
		store.Entry{Debtor: "ali", Creditor: "mamad", Amount: 7000},
		store.Entry{Debtor: "erfan", Creditor: "ali", Amount: 9000},
	)
	h.say(ali, "تسویه")
	clar := h.f.bots(ali)[0]
	contains(t, clar.Text, "با کی تسویه کنیم؟")
	h.press(ali, "ممد")
	contains(t, h.f.bots(ali)[0].Text, glyphSettle+" <b>تایید تسویه</b>")
	h.pressOK(ali)
	if h.net("ali", "mamad") != 0 || h.net("erfan", "ali") != 9000 {
		t.Fatal("picking Mamad settled the wrong pair")
	}
}

// ---- §6.3.2 history ----

func TestHistoryIsPerPair(t *testing.T) {
	h := newHarness(t)
	day := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC) // 1405/09/07
	h.seed(
		store.Entry{Debtor: "erfan", Creditor: "ali", Amount: 200000, Reason: "بستنی", CreatedAt: day},
		store.Entry{Debtor: "ali", Creditor: "mamad", Amount: 90000, Reason: "تاکسی", CreatedAt: day},
		store.Entry{Debtor: "mamad", Creditor: "erfan", Amount: 70000, Reason: "پیتزا", CreatedAt: day},
	)
	h.b.st.Settle("ali", "erfan", day.Add(time.Hour))
	h.seed(store.Entry{Debtor: "erfan", Creditor: "ali", Amount: 5000, Reason: "<b>سس</b>", CreatedBy: "erfan", CreatedAt: day.Add(2 * time.Hour)})

	h.start(ali)
	h.press(ali, "جزئیات پیشرفته")
	h.press(ali, "تاریخچه")
	pick := h.f.screen(t, ali)
	if len(pick.Labels) != 4 || pick.Labels[0] != "عرفان" || pick.Labels[1] != "ممد" {
		t.Fatalf("history picker must offer only the two others: %v", pick.Labels)
	}

	h.press(ali, "عرفان")
	text := h.f.screen(t, ali).Text
	contains(t, text,
		"۱۴۰۵/۰۹/۰۷ — عرفان به تو ۲۰۰٬۰۰۰ — بستنی (ثبت: تو)",
		"۱۴۰۵/۰۹/۰۷ — "+glyphSettle+" تسویه کامل — ۲۰۰٬۰۰۰",
		"عرفان به تو ۵٬۰۰۰ — &lt;b&gt;سس&lt;/b&gt; (ثبت: عرفان)", // user text is escaped
		section("جمع حساب"), "عرفان ۵٬۰۰۰ تومان بهت بدهکاره")
	notContains(t, text, "پیتزا", "تاکسی", "ممد")
	if !h.hasButton(ali, "بازگشت") || !h.hasButton(ali, "منوی اصلی") {
		t.Fatal("history needs «بازگشت» and «منوی اصلی»")
	}

	h.press(ali, "بازگشت") // to the picker
	h.press(ali, "ممد")
	text = h.f.screen(t, ali).Text
	contains(t, text, "تو به ممد ۹۰٬۰۰۰ — تاکسی (ثبت: ممد)")
	notContains(t, text, "بستنی", "پیتزا")
}

func TestHistoryShowsCarryAndLimit(t *testing.T) {
	h := newHarness(t)
	old := h.clock.Add(-100 * 24 * time.Hour)
	h.seed(store.Entry{Debtor: "erfan", Creditor: "ali", Amount: 50000, CreatedAt: old})
	if _, err := h.b.st.Retain(h.clock.Add(-60 * 24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 12; i++ {
		h.seed(store.Entry{Debtor: "erfan", Creditor: "ali", Amount: 1000, CreatedAt: h.clock.Add(time.Duration(i) * time.Minute)})
	}
	h.start(ali)
	h.press(ali, "جزئیات")
	h.press(ali, "تاریخچه")
	h.press(ali, "عرفان")
	text := h.f.screen(t, ali).Text
	contains(t, text, "مانده از قبل: عرفان ۵۰٬۰۰۰ تومان به تو بدهکار بود", "عرفان ۶۲٬۰۰۰ تومان بهت بدهکاره")
	if n := strings.Count(text, "ثبت: تو"); n != 10 {
		t.Fatalf("history shows %d rows, want the last 10", n)
	}
}

// ---- §6.3.3 / §6.3.4 cards and settings ----

func TestCardsScreen(t *testing.T) {
	h := newHarness(t)
	h.start(ali)
	h.press(ali, "جزئیات")
	h.press(ali, "شماره کارت")
	text := h.f.screen(t, ali).Text
	contains(t, text,
		"<code>6037 9912 3456 7893</code>", // everyone's card, in <code>
		"<code>6037 9911 1111 1111</code>",
		"<code>6037 9999 9888 8777</code>",
		"عرفان "+glyphFlag) // the needs_review flag
	notContains(t, text, "علی "+glyphFlag, "ممد "+glyphFlag)
	if !h.hasButton(ali, "بازگشت") || !h.hasButton(ali, "منوی اصلی") {
		t.Fatal("the cards screen needs back and home")
	}
}

func TestChangeCard(t *testing.T) {
	h := newHarness(t)
	h.start(erfan)
	h.press(erfan, "جزئیات")
	h.press(erfan, "تنظیمات")
	h.press(erfan, "تغییر شماره کارت")
	prompt := h.f.screen(t, erfan)
	contains(t, prompt.Text, "شماره کارت")

	bad := map[string]string{
		"۱۲۳۴":                "۱۶ رقم",
		"6037 9912 3456 789x": "فقط باید عدد باشه",
		"6037991234567894":    "معتبر نیست", // fails Luhn
		"کارت من":             "فقط باید عدد باشه",
	}
	for in, want := range bad {
		id := h.say(erfan, in)
		cur := h.f.screen(t, erfan)
		if cur.ID != prompt.ID {
			t.Fatalf("%q: errors belong in the same prompt message", in)
		}
		contains(t, cur.Text, glyphFlag, want)
		for _, m := range h.f.live(erfan) {
			if m.ID == id {
				t.Fatalf("%q: the user's reply was not deleted", in)
			}
		}
	}
	if m, _ := h.b.st.MemberByKey("erfan"); m.Card != "6037991111111111" || m.CardStatus != "needs_review" {
		t.Fatal("a rejected card must change nothing")
	}

	// Persian digits and separators are accepted.
	h.say(erfan, "۶۲۷۴-۱۲۳۴-۵۶۷۸-۹۰۱۱")
	m, _ := h.b.st.MemberByKey("erfan")
	if m.Card != cardNew || m.CardStatus != "ok" {
		t.Fatalf("card after the edit = %q (%s)", m.Card, m.CardStatus)
	}
	contains(t, h.f.screen(t, erfan).Text, title(glyphSettings, nameSettings), "ذخیره شد")
	if len(h.f.live(erfan)) != 1 {
		t.Fatalf("chat: %s", dump(h.f.live(erfan)))
	}

	// The warning is gone and everybody sees the new card.
	h.press(erfan, "منوی اصلی")
	notContains(t, h.f.screen(t, erfan).Text, "شماره کارتت معتبر به نظر نمیرسه")
	contains(t, h.start(ali).Text, "علی")
	h.press(ali, "جزئیات")
	h.press(ali, "شماره کارت")
	contains(t, h.f.screen(t, ali).Text, "<code>6274 1234 5678 9011</code>")
}

// TestMembersFileDoesNotOverwriteAnEditedCard: a reboot re-reads members.json.
func TestMembersFileDoesNotOverwriteAnEditedCard(t *testing.T) {
	h := newHarness(t)
	if err := h.b.st.SetCard("erfan", cardNew); err != nil {
		t.Fatal(err)
	}
	if err := h.b.ReloadMembers(); err != nil {
		t.Fatal(err)
	}
	m := h.b.memberByKey("erfan")
	if m.Card != cardNew || m.CardStatus != "ok" {
		t.Fatalf("members.json overwrote the edited card: %+v", m)
	}

	// Identity still follows the file.
	renamed := strings.Replace(membersJSON, `"display_name":"ممد"`, `"display_name":"ممد جان"`, 1)
	if err := os.WriteFile(h.mf, []byte(renamed), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.b.ReloadMembers(); err != nil {
		t.Fatal(err)
	}
	if h.b.displayName("mamad") != "ممد جان" || h.b.memberByKey("erfan").Card != cardNew {
		t.Fatal("reload should update names and keep cards")
	}
}

// ---- §8.8 clarifications ----

func TestClarificationCards(t *testing.T) {
	h := newHarness(t)

	// Case 1: one member, an amount, no direction.
	h.say(ali, "ممد ۱۰۰ بستنی")
	clar := h.f.bots(ali)[0]
	want := []string{glyphOwed + " ممد کل ۱۰۰٬۰۰۰ رو بهم بدهکاره", glyphSplit + " نصف‌نصف (من و ممد)", glyphOwe + " من به ممد بدهکارم", btnCancel}
	if strings.Join(clar.Labels, "|") != strings.Join(want, "|") {
		t.Fatalf("case 1 buttons = %v", clar.Labels)
	}
	h.press(ali, "نصف‌نصف")
	card := h.f.bots(ali)[0]
	contains(t, card.Text, glyphReceipt, "تایید ثبت", "ممد ۵۰٬۰۰۰ به تو بدهکار میشه")
	if len(h.f.live(ali)) != 2 {
		t.Fatalf("T1 stays while the clarification turns into the card: %s", dump(h.f.live(ali)))
	}
	h.pressOK(ali)
	if h.net("mamad", "ali") != 50000 {
		t.Fatalf("half-half recorded %d", h.net("mamad", "ali"))
	}

	// Case 1, third button.
	h.say(ali, "ممد ۱۰۰ بستنی")
	h.press(ali, "من به ممد بدهکارم")
	h.pressOK(ali)
	if h.net("mamad", "ali") != 50000-100000 {
		t.Fatalf("I-owe recorded %d", h.net("mamad", "ali"))
	}

	// Case 2: «N تومن». The direction was stated, so after the scale comes the card.
	h.say(ali, "یه تومن ممد به من")
	small := h.f.bots(ali)[0]
	if strings.Join(small.Labels, "|") != "۱ هزار تومان|۱ میلیون تومان|"+btnCancel {
		t.Fatalf("case 2 buttons = %v", small.Labels)
	}
	h.press(ali, "میلیون")
	contains(t, h.f.bots(ali)[0].Text, glyphReceipt, "تایید ثبت", "ممد ۱٬۰۰۰٬۰۰۰ به تو بدهکار میشه")
	h.pressOK(ali)
	if h.net("mamad", "ali") != 50000-100000+1000000 {
		t.Fatalf("small-toman recorded %d", h.net("mamad", "ali"))
	}

	// Case 2 without a stated direction asks who owes whom after the scale.
	h.say(ali, "ممد ۲ تومن")
	h.press(ali, "هزار")
	contains(t, h.f.bots(ali)[0].Text, glyphClarify, "ممد — ۲٬۰۰۰ تومان")
	h.press(ali, "من به ممد بدهکارم")
	h.pressOK(ali)
	if h.net("mamad", "ali") != 50000-100000+1000000-2000 {
		t.Fatalf("small-toman with a question recorded %d", h.net("mamad", "ali"))
	}

	// Case 3: several members, an owes-me marker, no «هرکدوم».
	h.say(ali, "ممد و عرفان ۲۰۰ به من")
	split := h.f.bots(ali)[0]
	if strings.Join(split.Labels, "|") != "هر نفر ۲۰۰٬۰۰۰|۲۰۰٬۰۰۰ بین‌شون تقسیم|"+btnCancel {
		t.Fatalf("case 3 buttons = %v", split.Labels)
	}
	h.press(ali, "بین‌شون")
	h.pressOK(ali)
	if h.net("erfan", "ali") != 100000 {
		t.Fatalf("shared total recorded %d for erfan", h.net("erfan", "ali"))
	}

	// Cancelling a clarification deletes T1 and the card.
	h.say(ali, "ممد ۱۰۰ بستنی")
	h.press(ali, "لغو")
	if len(h.f.live(ali)) != 1 {
		t.Fatalf("chat after cancel: %s", dump(h.f.live(ali)))
	}
}

// ---- §9 undo ----

func TestUndo(t *testing.T) {
	h := newHarness(t)
	h.say(ali, "عرفان به من ۲۰۰ بستنی")
	h.pressOK(ali)
	if !h.hasButton(ali, btnUndo) {
		t.Fatal("no undo button after a confirmation")
	}
	undo := h.dataOf(ali, "لغو آخرین ثبت")
	menuID := h.f.screen(t, ali).ID

	// Nobody else can use it: Erfan's press, with Ali's data, on his own menu.
	erfanMenu := h.f.screen(t, erfan)
	h.pressData(erfan, erfan, erfanMenu.ID, undo)
	if h.net("erfan", "ali") != 200000 {
		t.Fatal("Erfan undid Ali's entry")
	}
	// And on Ali's chat, from the wrong user.
	h.pressData(erfan, ali, menuID, undo)
	if h.net("erfan", "ali") != 200000 {
		t.Fatal("Erfan undid Ali's entry through Ali's chat")
	}

	// Ali can; Erfan is told.
	h.press(ali, "لغو آخرین ثبت")
	if h.net("erfan", "ali") != 0 {
		t.Fatal("the creator's undo did not delete the entry")
	}
	if h.hasButton(ali, "لغو آخرین ثبت") {
		t.Fatal("the undo button must go away after use")
	}
	if len(h.f.screen(t, ali).Labels) != 2 {
		t.Fatalf("menu buttons after undo: %v", h.f.screen(t, ali).Labels)
	}
	contains(t, h.f.screen(t, erfan).Text, glyphBanner+" علی این ثبت رو لغو کرد", "۲۰۰٬۰۰۰")

	// A second press finds nothing to undo.
	h.pressData(ali, ali, h.f.screen(t, ali).ID, undo)
	contains(t, h.f.lastAnswer(), "دیگه قابل لغو نیست")
}

func TestUndoEndsWithTheNextActionOrTenMinutes(t *testing.T) {
	// The next action of any kind closes the window.
	h := newHarness(t)
	h.say(ali, "عرفان به من ۲۰۰ بستنی")
	h.pressOK(ali)
	undo := h.dataOf(ali, "لغو آخرین ثبت")
	h.press(ali, "موجودی")
	h.press(ali, "بازگشت")
	if h.hasButton(ali, "لغو آخرین ثبت") {
		t.Fatal("the undo button survived another action")
	}
	h.pressData(ali, ali, h.f.screen(t, ali).ID, undo)
	if h.net("erfan", "ali") != 200000 {
		t.Fatal("undo worked after the user's next action")
	}

	// Ten minutes: the sweeper takes the button off the menu by itself.
	h = newHarness(t)
	h.say(ali, "عرفان به من ۲۰۰ بستنی")
	h.pressOK(ali)
	undo = h.dataOf(ali, "لغو آخرین ثبت")
	h.advance(9 * time.Minute)
	h.b.tick(ctxBG(), h.clock)
	h.b.wait()
	if !h.hasButton(ali, "لغو آخرین ثبت") {
		t.Fatal("undo expired early")
	}
	h.advance(2 * time.Minute)
	h.b.tick(ctxBG(), h.clock)
	h.b.wait()
	if h.hasButton(ali, "لغو آخرین ثبت") || len(h.f.screen(t, ali).Labels) != 2 {
		t.Fatalf("after ten minutes the menu must be back to two buttons: %v", h.f.screen(t, ali).Labels)
	}
	h.pressData(ali, ali, h.f.screen(t, ali).ID, undo)
	if h.net("erfan", "ali") != 200000 {
		t.Fatal("undo worked after ten minutes")
	}

	// Even if the menu was not refreshed, the press itself is refused.
	h = newHarness(t)
	h.say(ali, "عرفان به من ۲۰۰ بستنی")
	h.pressOK(ali)
	undo = h.dataOf(ali, "لغو آخرین ثبت")
	h.advance(11 * time.Minute)
	h.pressData(ali, ali, h.f.screen(t, ali).ID, undo)
	if h.net("erfan", "ali") != 200000 || !strings.Contains(h.f.lastAnswer(), "دیگه قابل لغو نیست") {
		t.Fatal("an expired undo must be refused")
	}
}

// ---- §10 notifications ----

func TestNotificationPushesToAnIdleMember(t *testing.T) {
	h := newHarness(t)
	oldMenu := h.start(erfan)
	h.press(erfan, "موجودی") // browsing is idle: no card, no flow

	h.say(ali, "عرفان به من ۲۰۰ بستنی")
	h.pressOK(ali)

	live := h.f.live(erfan)
	if len(live) != 1 || live[0].ID == oldMenu.ID {
		t.Fatalf("an idle member gets a fresh menu replacing the old screen: %s", dump(live))
	}
	contains(t, live[0].Text, glyphBanner+" علی ثبت کرد: تو ۲۰۰٬۰۰۰ بهش بدهکار شدی (بستنی)", homeTitle)
	if len(live[0].Labels) != 2 {
		t.Fatalf("the pushed menu has two buttons: %v", live[0].Labels)
	}
	// Mamad is not part of this pair and hears nothing.
	if len(h.f.live(mamad)) != 0 {
		t.Fatal("a member outside the pair was notified")
	}
	// The banner shows once.
	h.press(erfan, "موجودی")
	h.press(erfan, "بازگشت")
	notContains(t, h.f.screen(t, erfan).Text, glyphBanner)
}

func TestNotificationIsQueuedForABusyMember(t *testing.T) {
	h := newHarness(t)
	h.start(erfan)
	h.say(erfan, "ممد به من ۵۰ پیتزا") // a card is pending
	card := h.f.bots(erfan)[0]

	h.say(ali, "عرفان به من ۲۰۰ بستنی")
	h.pressOK(ali)

	live := h.f.live(erfan)
	if len(live) != 2 || live[1].ID != card.ID || live[1].Text != card.Text {
		t.Fatalf("a member in the middle of something must not be disturbed: %s", dump(live))
	}
	// Once the card is dealt with, the main menu shows the queued banner.
	h.press(erfan, "لغو")
	menu := h.f.screen(t, erfan)
	contains(t, menu.Text, glyphBanner+" علی ثبت کرد: تو ۲۰۰٬۰۰۰ بهش بدهکار شدی (بستنی)")

	// Mid button-flow counts as busy too.
	h.press(erfan, "جزئیات")
	h.press(erfan, "ثبت حساب")
	h.press(erfan, "من خرج کردم")
	flowScreen := h.f.screen(t, erfan)
	h.say(ali, "ممد به من ۳۰ چای")
	h.pressOK(ali)
	if cur := h.f.screen(t, erfan); cur.ID != flowScreen.ID {
		t.Fatalf("the flow screen was replaced")
	}
	h.press(erfan, "لغو")
	notContains(t, h.f.screen(t, erfan).Text, glyphBanner)
}

func TestNotificationBannersFromBothDirections(t *testing.T) {
	h := newHarness(t)
	h.say(erfan, "من به علی ۱۵۰ بدهکارم بابت سیگار")
	h.pressOK(erfan)
	contains(t, h.f.screen(t, ali).Text, glyphBanner+" عرفان ثبت کرد: ۱۵۰٬۰۰۰ بهت بدهکار شد (سیگار)")
}

// ---- §10 weekly reminder ----

func TestWeeklyReminder(t *testing.T) {
	h := newHarness(t)
	h.seed(
		store.Entry{Debtor: "ali", Creditor: "mamad", Amount: 100000},
		store.Entry{Debtor: "erfan", Creditor: "ali", Amount: 30000},
	)
	oldMenu := h.start(ali)
	h.start(erfan)
	h.say(erfan, "ممد به من ۵۰ پیتزا") // Erfan is busy with a card
	busyCard := h.f.bots(erfan)[0]

	fri := time.Date(2026, 11, 27, 18, 2, 0, 0, time.UTC)
	if fri.Weekday() != time.Friday {
		t.Fatal("test date is not a Friday")
	}
	h.b.tick(ctxBG(), fri)
	h.b.wait()

	// Ali owes Mamad: the reminder replaces his screen.
	rem := h.f.screen(t, ali)
	if rem.ID == oldMenu.ID {
		t.Fatal("the reminder is a fresh message")
	}
	contains(t, rem.Text, glyphReminder+" <b>یادآوری هفتگی</b>", "به ممد ۱۰۰٬۰۰۰ تومان بدهکاری", "<code>6037 9999 9888 8777</code>")
	if strings.Join(rem.Labels, "|") != settleBtn("ممد")+"|"+btnHome {
		t.Fatalf("reminder buttons = %v", rem.Labels)
	}
	// Mamad owes nobody: no reminder. Erfan owes nobody either (Ali owes him nothing).
	if len(h.f.live(mamad)) != 0 {
		t.Fatal("a member without debts got a reminder")
	}
	if cur := h.f.live(erfan); len(cur) != 2 || cur[1].ID != busyCard.ID {
		t.Fatalf("busy Erfan was disturbed: %s", dump(cur))
	}

	// Twice in the same Friday window is still once.
	before := h.f.count("sendMessage")
	h.b.tick(ctxBG(), fri.Add(time.Minute))
	h.b.wait()
	if h.f.count("sendMessage") != before {
		t.Fatal("the reminder fired twice on one Friday")
	}

	// The button leads to the settle confirmation.
	h.press(ali, "با ممد تسویه کردم")
	contains(t, h.f.screen(t, ali).Text, "کل حساب با ممد (۱۰۰٬۰۰۰ تومان) تسویه بشه؟")
}

func TestWeeklyReminderQueuedWhenBusy(t *testing.T) {
	h := newHarness(t)
	h.seed(store.Entry{Debtor: "erfan", Creditor: "mamad", Amount: 80000})
	h.start(erfan)
	h.say(erfan, "ممد به من ۵۰ پیتزا")
	fri := time.Date(2026, 11, 27, 18, 0, 0, 0, time.UTC)
	h.b.tick(ctxBG(), fri)
	h.b.wait()
	contains(t, h.f.bots(erfan)[0].Text, "تایید ثبت") // card untouched
	h.press(erfan, "لغو")
	contains(t, h.f.screen(t, erfan).Text, glyphReminder+" <b>یادآوری هفتگی</b>: به ممد")
}

// TestAbandonedFlowDoesNotHideNotifications: "busy" is only true while the
// card, flow or prompt is fresh; after the draft lifetime the push goes out.
func TestAbandonedFlowDoesNotHideNotifications(t *testing.T) {
	h := newHarness(t)
	h.start(erfan)
	h.press(erfan, "جزئیات")
	h.press(erfan, "ثبت حساب")
	h.press(erfan, "من خرج کردم")
	flowScreen := h.f.screen(t, erfan)

	h.advance(16 * time.Minute)
	h.say(ali, "عرفان به من ۲۰۰ بستنی")
	h.pressOK(ali)

	cur := h.f.screen(t, erfan)
	if cur.ID == flowScreen.ID {
		t.Fatal("an abandoned flow must not block the push")
	}
	contains(t, cur.Text, glyphBanner+" علی ثبت کرد", homeTitle)

	// An abandoned card (15 minutes, never pressed) is replaced too.
	h.say(erfan, "ممد به من ۵۰ پیتزا")
	h.advance(16 * time.Minute)
	h.say(ali, "عرفان به من ۳۰ چای")
	h.pressOK(ali)
	cur = h.f.screen(t, erfan)
	notContains(t, cur.Text, "تایید ثبت")
	contains(t, cur.Text, glyphBanner+" علی ثبت کرد")
}
