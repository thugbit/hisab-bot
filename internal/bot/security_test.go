package bot

import (
	"strings"
	"testing"

	"github.com/thugbit/hisab-bot/internal/store"
	"github.com/thugbit/hisab-bot/internal/telegram"
)

// TestNonMemberIsRefusedOncePerDay is §3.1.
func TestNonMemberIsRefusedOncePerDay(t *testing.T) {
	h := newHarness(t)
	const stranger = int64(999)

	h.say(stranger, "سلام")
	bs := h.f.bots(stranger)
	if len(bs) != 1 || !strings.Contains(bs[0].Text, "⛔️ دسترسی نداری") {
		t.Fatalf("stranger's first message: %s", dump(h.f.live(stranger)))
	}

	h.say(stranger, "/start")
	h.say(stranger, "عرفان به من ۲۰۰")
	if len(h.f.bots(stranger)) != 1 {
		t.Fatalf("the refusal must come at most once per day: %s", dump(h.f.live(stranger)))
	}

	// Next Tehran day: told once more.
	h.advance(25 * 3600e9)
	h.say(stranger, "سلام")
	if len(h.f.bots(stranger)) != 2 {
		t.Fatalf("a new day gets a new refusal: %s", dump(h.f.live(stranger)))
	}

	// A stranger's text never reaches the ledger or the members' chats.
	if len(h.f.live(ali)) != 0 {
		t.Fatal("a stranger's message leaked into a member's chat")
	}
}

// TestGroupsAreIgnoredSilently is §3.1: no reply, nothing stored.
func TestGroupsAreIgnoredSilently(t *testing.T) {
	h := newHarness(t)
	const group = int64(-100500)
	msg := &telegram.Message{
		MessageID: 5,
		From:      &telegram.User{ID: ali},
		Chat:      &telegram.Chat{ID: group, Type: "supergroup"},
		Text:      "عرفان به من ۲۰۰ بستنی",
	}
	h.update(telegram.Update{Message: msg})
	h.update(telegram.Update{CallbackQuery: &telegram.CallbackQuery{
		ID: "x", From: &telegram.User{ID: ali}, Data: "nav:bal",
		Message: &telegram.Message{MessageID: 5, Chat: &telegram.Chat{ID: group, Type: "group"}},
	}})
	if n := h.f.count(""); n != 0 {
		t.Fatalf("the bot called Telegram %d times for a group", n)
	}
}

// TestRateLimitDeletesSilently is §16: past 20 texts a minute the excess is
// deleted without a reply.
func TestRateLimitDeletesSilently(t *testing.T) {
	h := newHarness(t)
	h.start(ali)
	var last int64
	for i := 0; i < 25; i++ {
		last = h.say(ali, "سلام")
	}
	for _, m := range h.f.live(ali) {
		if m.ID == last {
			t.Fatalf("the 25th message should have been deleted: %s", dump(h.f.live(ali)))
		}
	}
	// Exactly one bot message the whole time: no «slow down» replies.
	if n := len(h.f.bots(ali)); n != 1 {
		t.Fatalf("rate-limited messages must not be answered: %s", dump(h.f.live(ali)))
	}
}

// TestOtherPairTextIsRejected is §3.6.
func TestOtherPairTextIsRejected(t *testing.T) {
	h := newHarness(t)
	h.say(ali, "عرفان به ممد ۲۰۰")
	u1 := h.f.bots(ali)[0]
	contains(t, u1.Text, "🤔 متوجه نشدم", "فقط حساب‌هایی که خودت توشون هستی رو میتونی ثبت کنی")
	if len(u1.Data) != 1 || u1.Data[0] != "nav:home" {
		t.Fatalf("U1 buttons: %v", u1.Data)
	}
	if h.net("erfan", "mamad") != 0 {
		t.Fatal("a debt between two other people was recorded")
	}
}

// TestMixedSentenceKeepsOnlyMyParts: the card names the unrecorded share.
func TestMixedSentenceNote(t *testing.T) {
	h := newHarness(t)
	h.say(ali, "عرفان ۹۰۰ شام حساب کرد سه نفری")
	card := h.f.bots(ali)[0]
	contains(t, card.Text, "<i>ℹ️", "سهم ممد")
	h.pressOK(ali)
	if h.net("ali", "erfan") != 300000 || h.net("mamad", "erfan") != 0 {
		t.Fatalf("only Ali's own share may be recorded")
	}
}

// TestForgedCallbacksFailClosed is §3.3 and §3.7: every forged or malformed
// press changes nothing.
func TestForgedCallbacksFailClosed(t *testing.T) {
	h := newHarness(t)
	h.seed(
		store.Entry{Debtor: "erfan", Creditor: "ali", Amount: 100000},
		store.Entry{Debtor: "mamad", Creditor: "erfan", Amount: 70000},
	)
	h.start(ali)
	h.start(erfan)

	// Erfan has a pending card; Ali tries to confirm it and to cancel it.
	h.say(erfan, "ممد به من ۵۰ پیتزا")
	erfanCard := h.f.screen(t, erfan)
	erfanDraft := strings.TrimPrefix(erfanCard.Data[0], "ok:")
	h.say(ali, "/start")
	aliMenu := h.f.screen(t, ali)

	forged := []string{
		"ok:" + erfanDraft, // someone else's draft
		"no:" + erfanDraft, // cancel somebody else's draft
		"op:" + erfanDraft + ":0",
		"ok:no-such-draft",
		"nav:bal.settle:ali",         // myself
		"nav:bal.settle:ghost",       // unknown member
		"nav:bal.settle:erfan:mamad", // two members: a pair I am not in
		"nav:bal.settle",             // missing argument
		"nav:hist:ali",
		"nav:hist:ghost",
		"nav:add.preview", // a screen with no navigation
		"nav:add.amount",  // a flow step without a flow
		"nav:rem",
		"nav:no-such-screen",
		"fl:t:spend", // type buttons off their screen
		"fl:p:erfan",
		"fl:go",
		"fl:nr",
		"undo:" + erfanDraft,
		"nav:",
		"nav",
		"ok:",
		"op:x:y",
		"op:" + erfanDraft + ":99",
		"zzz:1",
		"",
		strings.Repeat("a", 80),
	}
	for _, data := range forged {
		before := h.f.bots(ali)
		h.pressData(ali, ali, aliMenu.ID, data)
		if h.net("erfan", "ali") != 100000 || h.net("mamad", "erfan") != 70000 || h.net("mamad", "ali") != 0 {
			t.Fatalf("%q changed the ledger", data)
		}
		if len(before) != len(h.f.bots(ali)) {
			t.Fatalf("%q changed the number of bot messages", data)
		}
	}

	// Erfan's card is intact and still works for Erfan.
	h.pressOK(erfan)
	if h.net("mamad", "erfan") != 70000+50000 {
		t.Fatalf("erfan's own confirmation failed: net %d", h.net("mamad", "erfan"))
	}
}

// TestCallbackFromAnotherChatIsIgnored: a button of Ali's chat pressed by
// Erfan (forwarded keyboard, replayed update) acts for nobody.
func TestCallbackFromAnotherChatIsIgnored(t *testing.T) {
	h := newHarness(t)
	h.say(ali, "عرفان به من ۲۰۰ بستنی")
	card := h.f.screen(t, ali)

	h.pressData(erfan, ali, card.ID, card.Data[0])
	if h.net("erfan", "ali") != 0 {
		t.Fatal("Erfan confirmed Ali's card")
	}
	h.pressData(999, 999, card.ID, card.Data[0])
	if h.net("erfan", "ali") != 0 {
		t.Fatal("a stranger confirmed Ali's card")
	}
	// Ali's own card is untouched and still works.
	h.pressOK(ali)
	if h.net("erfan", "ali") != 200000 {
		t.Fatal("Ali's own confirmation was damaged")
	}
}

// TestSettlementIsPairScoped: Ali cannot settle Erfan-Mamad, however he asks.
func TestSettlementIsPairScoped(t *testing.T) {
	h := newHarness(t)
	h.seed(store.Entry{Debtor: "mamad", Creditor: "erfan", Amount: 70000})
	h.start(ali)
	m := h.f.screen(t, ali)

	h.pressData(ali, ali, m.ID, "nav:bal.settle:mamad:erfan")
	h.pressData(ali, ali, m.ID, "nav:bal.settle:mamad") // Ali-Mamad is zero: nothing to settle
	if h.net("mamad", "erfan") != 70000 {
		t.Fatal("Ali touched the Erfan-Mamad pair")
	}
	contains(t, h.f.lastAnswer(), "حسابی بین شما باز نیست ✅")

	// «با همه تسویه کردم» only ever offers Ali's own non-zero pairs.
	h.say(ali, "با همه تسویه کردم")
	contains(t, h.f.screen(t, ali).Text, "حسابی باز نیست ✅")
	h.say(ali, "تسویه")
	contains(t, h.f.screen(t, ali).Text, "حسابی باز نیست ✅")
	h.say(ali, "با ممد تسویه کردم")
	contains(t, h.f.screen(t, ali).Text, "حسابی بین شما باز نیست ✅")
}
