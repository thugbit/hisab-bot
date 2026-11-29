package bot

import (
	"strings"
	"testing"
	"time"
)

// chatIDs lists the ids of every live message in a chat.
func chatIDs(h *harness, chat int64) []int64 {
	var ids []int64
	for _, m := range h.f.live(chat) {
		ids = append(ids, m.ID)
	}
	return ids
}

// TestConfirmFlow is §5 rule 2.2: T1 stays visible next to C1; confirming
// writes the lines, deletes BOTH, and leaves one fresh main menu.
func TestConfirmFlow(t *testing.T) {
	h := newHarness(t)
	t1 := h.say(ali, "عرفان به من ۲۰۰ بستنی")

	// T1 + C1 only.
	live := h.f.live(ali)
	if len(live) != 2 || live[0].ID != t1 || live[0].FromBot || !live[1].FromBot {
		t.Fatalf("chat should hold T1 and C1: %s", dump(live))
	}
	c1 := live[1]
	contains(t, c1.Text, glyphReceipt, "تایید ثبت", "بستنی", "۲۰۰٬۰۰۰", section("بعد از ثبت"), "عرفان: حساب صاف بود ← عرفان ۲۰۰٬۰۰۰ به تو بدهکار")
	if got := strings.Join(c1.Labels, "|"); got != btnConfirm+"|"+btnCancel {
		t.Fatalf("card buttons = %s", got)
	}
	if n := h.net("erfan", "ali"); n != 0 {
		t.Fatalf("nothing may be written before the press, net = %d", n)
	}
	if h.f.actionCount(ali) == 0 {
		t.Fatal("sendChatAction typing was not sent for the text")
	}

	h.pressOK(ali)

	if n := h.net("erfan", "ali"); n != 200000 {
		t.Fatalf("erfan owes ali %d, want 200000", n)
	}
	if h.f.lastAnswer() != toastConfirmed {
		t.Fatalf("toast = %q", h.f.lastAnswer())
	}
	menu := h.f.screen(t, ali) // exactly one message: T1 and C1 are gone
	if menu.ID == c1.ID {
		t.Fatal("the menu after confirming must be a fresh message")
	}
	contains(t, menu.Text, homeTitle, glyphOwed+" عرفان ۲۰۰٬۰۰۰ تومان بهت بدهکاره")
	if !h.hasButton(ali, "لغو آخرین ثبت") {
		t.Fatal("the undo button is missing right after a confirmation")
	}
}

// TestDoubleConfirmWritesOnce: the same button pressed twice (a double tap) is
// one entry, never two.
func TestDoubleConfirmWritesOnce(t *testing.T) {
	h := newHarness(t)
	h.say(ali, "عرفان به من ۲۰۰ بستنی")
	card := h.f.screen(t, ali)
	ok := card.Data[0]
	h.pressData(ali, ali, card.ID, ok)
	h.pressData(ali, ali, card.ID, ok)
	if n := h.net("erfan", "ali"); n != 200000 {
		t.Fatalf("net after a double tap = %d, want 200000", n)
	}
	if got := h.f.lastAnswer(); got != "این منو قدیمیه" {
		t.Fatalf("second press toast = %q", got)
	}
}

func TestCancelFlow(t *testing.T) {
	h := newHarness(t)
	h.say(ali, "عرفان به من ۲۰۰ بستنی")
	h.press(ali, "لغو")
	if n := h.net("erfan", "ali"); n != 0 {
		t.Fatalf("cancel wrote %d", n)
	}
	menu := h.f.screen(t, ali) // T1 and C1 deleted, only the menu remains
	contains(t, menu.Text, homeTitle, textAllSettled)
	if len(h.f.live(ali)) != 1 {
		t.Fatalf("chat after cancel: %s", dump(h.f.live(ali)))
	}
}

// TestUnintelligibleThenRetry is §5 rule 2.3: U1 keeps T1; the next text
// deletes T1 and U1 and is processed.
func TestUnintelligibleThenRetry(t *testing.T) {
	h := newHarness(t)
	t1 := h.say(ali, "سلام")
	live := h.f.live(ali)
	if len(live) != 2 || live[0].ID != t1 {
		t.Fatalf("chat should hold T1 and U1: %s", dump(live))
	}
	u1 := live[1]
	contains(t, u1.Text, glyphUnint+" <b>متوجه نشدم</b>", "دوباره بنویس، مثلاً: «عرفان به من ۲۰۰ بستنی»")
	if got := strings.Join(u1.Labels, "|"); got != btnHome {
		t.Fatalf("U1 buttons = %s", got)
	}

	t2 := h.say(ali, "عرفان به من ۲۰۰ بستنی")
	live = h.f.live(ali)
	if len(live) != 2 || live[0].ID != t2 {
		t.Fatalf("after the retry the chat should hold T2 and C2 only: %s", dump(live))
	}
	contains(t, live[1].Text, glyphReceipt, "تایید ثبت")
	for _, m := range live {
		if m.ID == t1 || m.ID == u1.ID {
			t.Fatalf("T1/U1 survived: %s", dump(live))
		}
	}
}

// TestUnintelligibleHomeButton: [منوی اصلی] on U1 deletes T1 and shows the menu.
func TestUnintelligibleHomeButton(t *testing.T) {
	h := newHarness(t)
	h.say(ali, "سلام")
	h.press(ali, "منوی اصلی")
	contains(t, h.f.screen(t, ali).Text, homeTitle)
	if len(h.f.live(ali)) != 1 {
		t.Fatalf("T1 was not deleted: %s", dump(h.f.live(ali)))
	}
}

// TestNewTextWhilePending is §5 rule 2.4: a new text is not a confirmation. It
// cancels the draft, deletes T1 and C1, and is processed.
func TestNewTextWhilePending(t *testing.T) {
	h := newHarness(t)
	t1 := h.say(ali, "عرفان به من ۲۰۰ بستنی")
	c1 := h.f.screen(t, ali)

	t2 := h.say(ali, "ممد به من ۳۰۰ قهوه")
	live := h.f.live(ali)
	if len(live) != 2 || live[0].ID != t2 {
		t.Fatalf("chat should hold T2 and C2: %s", dump(live))
	}
	for _, m := range live {
		if m.ID == t1 || m.ID == c1.ID {
			t.Fatalf("T1/C1 survived: %s", dump(live))
		}
	}
	contains(t, live[1].Text, "ممد", "قهوه")

	// C1's button can no longer be used, whatever message id it comes from.
	h.pressData(ali, ali, c1.ID, c1.Data[0])
	if n := h.net("erfan", "ali"); n != 0 {
		t.Fatalf("the superseded card wrote %d", n)
	}
	d, _ := h.b.st.GetDraft(strings.TrimPrefix(c1.Data[0], "ok:"))
	if d == nil || d.ConsumedAt == nil {
		t.Fatal("the superseded draft must be spent")
	}

	h.pressOK(ali)
	if n := h.net("mamad", "ali"); n != 300000 {
		t.Fatalf("mamad owes ali %d, want 300000", n)
	}
}

// TestEditedMessageIsNewText is §5 rule 2.6: the edit re-parses; the edited
// message stays as T and the old card is replaced.
func TestEditedMessageIsNewText(t *testing.T) {
	h := newHarness(t)
	t1 := h.say(ali, "عرفان به من ۲۰۰ بستنی")
	c1 := h.f.screen(t, ali)

	h.edit(ali, t1, "ممد به من ۵۰۰ قهوه")
	live := h.f.live(ali)
	if len(live) != 2 || live[0].ID != t1 {
		t.Fatalf("the edited message must stay as T with one card: %s", dump(live))
	}
	if live[1].ID == c1.ID {
		t.Fatal("the old card must be replaced")
	}
	contains(t, live[1].Text, "ممد", "۵۰۰٬۰۰۰", "قهوه")
	h.pressOK(ali)
	if h.net("mamad", "ali") != 500000 || h.net("erfan", "ali") != 0 {
		t.Fatal("only the edited text may be recorded")
	}
}

// TestStaleButton is §5 rule 3: a press on any message but the current one
// answers «این منو قدیمیه», deletes that message and never acts.
func TestStaleButton(t *testing.T) {
	h := newHarness(t)
	h.say(ali, "عرفان به من ۲۰۰ بستنی")
	c1 := h.f.screen(t, ali)
	h.say(ali, "ممد به من ۳۰۰ قهوه") // C1 is deleted, C2 is current
	c2 := h.f.screen(t, ali)

	h.pressData(ali, ali, c1.ID, c1.Data[0])
	if got := h.f.lastAnswer(); got != "این منو قدیمیه" {
		t.Fatalf("toast = %q", got)
	}
	if h.net("erfan", "ali") != 0 || h.net("mamad", "ali") != 0 {
		t.Fatal("a stale press must never act")
	}
	if cur := h.f.screen(t, ali); cur.ID != c2.ID {
		t.Fatalf("the current screen must survive: %s", dump(h.f.live(ali)))
	}

	// A stale press from a message the bot no longer tracks at all.
	h.pressData(ali, ali, 9999, "nav:bal")
	if got := h.f.lastAnswer(); got != "این منو قدیمیه" {
		t.Fatalf("toast = %q", got)
	}
	contains(t, h.f.screen(t, ali).Text, "تایید ثبت") // still the pending card
}

// TestStaleButtonOnMenuReshowsMenu: after a restart-like state loss, an old
// menu's button deletes itself and the current screen comes back.
func TestStaleButtonWithoutState(t *testing.T) {
	h := newHarness(t)
	old := h.start(ali)
	if err := h.b.st.ClearUI(ali); err != nil {
		t.Fatal(err)
	}
	h.pressData(ali, ali, old.ID, "nav:bal")
	if got := h.f.lastAnswer(); got != "این منو قدیمیه" {
		t.Fatalf("toast = %q", got)
	}
	menu := h.f.screen(t, ali)
	if menu.ID == old.ID {
		t.Fatal("the stale message should have been replaced")
	}
	contains(t, menu.Text, homeTitle)
}

// TestExpiredDraft is §5 rule 8: a press after 15 minutes says «این مورد منقضی
// شده» and shows the main menu without writing anything.
func TestExpiredDraft(t *testing.T) {
	h := newHarness(t)
	h.say(ali, "عرفان به من ۲۰۰ بستنی")
	h.advance(16 * time.Minute)
	h.pressOK(ali)
	if got := h.f.lastAnswer(); got != "این مورد منقضی شده" {
		t.Fatalf("toast = %q", got)
	}
	if h.net("erfan", "ali") != 0 {
		t.Fatal("an expired card must not write")
	}
	contains(t, h.f.screen(t, ali).Text, homeTitle)
	if len(h.f.live(ali)) != 1 {
		t.Fatalf("T1 should be gone too: %s", dump(h.f.live(ali)))
	}
}

// TestNonTextIsDeleted is §5 rule 7: the sticker goes, the screen stays, and
// only the first one of the session gets «فقط متن، لطفاً».
func TestNonTextIsDeleted(t *testing.T) {
	h := newHarness(t)
	h.start(ali)
	s1 := h.sticker(ali)
	for _, m := range h.f.live(ali) {
		if m.ID == s1 {
			t.Fatal("the sticker was not deleted")
		}
	}
	contains(t, h.f.screen(t, ali).Text, "فقط متن، لطفاً", homeTitle)

	h.sticker(ali)
	notContains(t, h.f.screen(t, ali).Text, "فقط متن")
	if len(h.f.live(ali)) != 1 {
		t.Fatalf("chat: %s", dump(h.f.live(ali)))
	}

	// With a card pending, the card and T1 survive the sticker.
	h.say(ali, "عرفان به من ۲۰۰ بستنی")
	h.sticker(ali)
	if len(h.f.live(ali)) != 2 {
		t.Fatalf("T1 and the card must survive a sticker: %s", dump(h.f.live(ali)))
	}
	contains(t, h.f.bots(ali)[0].Text, "تایید ثبت")
}

// TestStartDeletesCommand: /start and /menu show the menu and delete themselves.
func TestStartDeletesCommand(t *testing.T) {
	h := newHarness(t)
	id := h.say(ali, "/start")
	for _, m := range h.f.live(ali) {
		if m.ID == id {
			t.Fatal("/start was not deleted")
		}
	}
	contains(t, h.f.screen(t, ali).Text, homeTitle)

	id = h.say(ali, "/menu@hisab_bot")
	if len(h.f.live(ali)) != 1 {
		t.Fatalf("chat after /menu: %s", dump(h.f.live(ali)))
	}
	_ = id

	// /start with a card pending retires the card and T1.
	h.say(ali, "عرفان به من ۲۰۰ بستنی")
	c1 := h.f.screen(t, ali)
	h.say(ali, "/start")
	if len(h.f.live(ali)) != 1 {
		t.Fatalf("T1/C1 should be gone: %s", dump(h.f.live(ali)))
	}
	h.pressData(ali, ali, c1.ID, c1.Data[0])
	if h.net("erfan", "ali") != 0 {
		t.Fatal("the card of an abandoned text must not be confirmable")
	}

	// Unknown commands are deleted and ignored.
	h.say(ali, "/help")
	if len(h.f.live(ali)) != 1 {
		t.Fatalf("chat after /help: %s", dump(h.f.live(ali)))
	}
}

// TestTypingKeepAlive: typing is sent at once and refreshed until the reply is out.
func TestTypingKeepAlive(t *testing.T) {
	h := newHarness(t)
	gate := make(chan struct{})
	h.f.mu.Lock()
	h.f.block[ali] = gate
	h.f.mu.Unlock()

	id := h.userMsg(ali, "عرفان به من ۲۰۰ بستنی")
	done := make(chan struct{})
	go func() {
		h.update(updateOf(textMsg(ali, id, "عرفان به من ۲۰۰ بستنی")))
		close(done)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for h.f.actionCount(ali) < 3 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if n := h.f.actionCount(ali); n < 3 {
		t.Fatalf("typing sent %d times while the reply was pending, want a keep-alive", n)
	}
	close(gate)
	<-done

	before := h.f.actionCount(ali)
	time.Sleep(30 * time.Millisecond)
	if after := h.f.actionCount(ali); after != before {
		t.Fatalf("typing kept firing after the reply (%d -> %d)", before, after)
	}
}

// TestPerChatSerialisation: a slow handler for one member never blocks another,
// and one member's updates run in arrival order.
func TestPerChatSerialisation(t *testing.T) {
	h := newHarness(t)
	gate := make(chan struct{})
	h.f.mu.Lock()
	h.f.block[ali] = gate
	h.f.mu.Unlock()

	idA := h.userMsg(ali, "عرفان به من ۲۰۰ بستنی")
	h.b.dispatch(ctxBG(), updateOf(textMsg(ali, idA, "عرفان به من ۲۰۰ بستنی")))
	idA2 := h.userMsg(ali, "ممد به من ۳۰۰ قهوه")
	h.b.dispatch(ctxBG(), updateOf(textMsg(ali, idA2, "ممد به من ۳۰۰ قهوه")))

	// Erfan is served while Ali's first handler is stuck inside sendMessage.
	idE := h.userMsg(erfan, "/start")
	h.b.dispatch(ctxBG(), updateOf(textMsg(erfan, idE, "/start")))
	deadline := time.Now().Add(2 * time.Second)
	for len(h.f.bots(erfan)) == 0 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if len(h.f.bots(erfan)) != 1 {
		t.Fatal("a slow handler for one member blocked another member")
	}

	close(gate)
	h.b.wait()
	// Ali's two texts ran in order: the second one replaced the first card.
	live := h.f.live(ali)
	if len(live) != 2 || live[0].ID != idA2 {
		t.Fatalf("texts of one chat must run in order: %s", dump(live))
	}
	contains(t, live[1].Text, "ممد")
}
