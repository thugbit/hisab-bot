package bot

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/thugbit/hisab-bot/internal/store"
	"github.com/thugbit/hisab-bot/internal/telegram"
)

// fillChat puts n old messages (ids 1..n) into a chat, as a long history.
func (h *harness) fillChat(chat int64, n int) {
	h.f.mu.Lock()
	defer h.f.mu.Unlock()
	for i := 1; i <= n; i++ {
		h.f.put(chat, &fmsg{ID: int64(i), FromBot: i%2 == 0, Text: "old"})
	}
	if int64(n) > h.f.nextID {
		h.f.nextID = int64(n)
	}
}

// TestAnnounceWipesHistoryAndSetsTheScreen is the `hisab-bot announce` one-shot.
func TestAnnounceWipesHistoryAndSetsTheScreen(t *testing.T) {
	h := newHarness(t)
	h.fillChat(ali, 250)
	h.fillChat(erfan, 40)

	if err := h.b.Announce(context.Background()); err != nil {
		t.Fatalf("announce: %v", err)
	}

	for _, chat := range []int64{ali, erfan, mamad} {
		bs := h.f.bots(chat)
		if len(bs) != 1 || !strings.Contains(bs[0].Text, "نسخه ۳ حیساب بات آماده‌ست!") ||
			!strings.Contains(bs[0].Text, "/start") {
			t.Fatalf("chat %d after announce: %s", chat, dump(h.f.live(chat)))
		}
		if n := len(h.f.live(chat)); n != 1 {
			t.Fatalf("chat %d still holds %d messages", chat, n)
		}
	}

	// Batches are at most 100 ids, descending from the message below the
	// announcement, and cover the whole history of the long chat.
	covered := 0
	for _, batch := range h.f.deleted {
		if len(batch) > 100 {
			t.Fatalf("batch of %d ids", len(batch))
		}
		for i := 1; i < len(batch); i++ {
			if batch[i] != batch[i-1]-1 {
				t.Fatalf("batch is not a descending run: %v", batch[:5])
			}
		}
		covered += len(batch)
	}
	if covered < 250 {
		t.Fatalf("only %d ids were walked", covered)
	}

	// The announcement is the member's current screen: /start replaces it in place.
	ann := h.f.screen(t, ali)
	h.say(ali, "/start")
	menu := h.f.screen(t, ali)
	if menu.ID != ann.ID || !strings.Contains(menu.Text, "🧮 حیساب بات") {
		t.Fatalf("/start should turn the announcement into the menu: %s", dump(h.f.live(ali)))
	}
}

func TestAnnounceCapsTheWalk(t *testing.T) {
	h := newHarness(t)
	h.f.mu.Lock()
	h.f.nextID = 20000
	h.f.mu.Unlock()
	if err := h.b.Announce(context.Background()); err != nil {
		t.Fatal(err)
	}
	perChat := 0
	for _, batch := range h.f.deleted {
		perChat += len(batch)
	}
	if want := 3 * announceWipeCap; perChat != want {
		t.Fatalf("walked %d ids for three members, want %d (5000 each)", perChat, want)
	}
}

func TestAnnounceRetriesFloodControl(t *testing.T) {
	h := newHarness(t)
	h.fillChat(ali, 150)
	h.f.mu.Lock()
	h.f.flood = 2
	h.f.mu.Unlock()
	if err := h.b.Announce(context.Background()); err != nil {
		t.Fatalf("announce: %v", err)
	}
	if n := len(h.f.live(ali)); n != 1 {
		t.Fatalf("a 429 must be retried, chat holds %s", dump(h.f.live(ali)))
	}
}

// TestLegacyUIStateIsHarmless: the production database already has ui_state
// rows from the previous version; they must load, and not resurrect a draft.
func TestLegacyUIStateIsHarmless(t *testing.T) {
	h := newHarness(t)
	if err := h.b.st.SetUI(ali, "ali", "who", `{"s":4242,"p":"old-draft","d":"{\"amt\":5}"}`); err != nil {
		t.Fatal(err)
	}
	st := h.b.uiLoad(ali)
	if st.Msg != 4242 || st.Pending != "" || st.Flow != nil {
		t.Fatalf("legacy state = %+v", st)
	}
	// A press on the old message (its id is current, its screen unknown) is
	// not trusted whatever the button says: the main menu takes its place.
	h.f.mu.Lock()
	h.f.put(ali, &fmsg{ID: 4242, FromBot: true, Text: "old", Data: []string{"nav:bal"}, Labels: []string{"x"}})
	h.f.nextID = 5000
	h.f.mu.Unlock()
	h.pressData(ali, ali, 4242, "conf:0123456789abcdef")
	if got := h.f.lastAnswer(); got != "این منو قدیمیه" {
		t.Fatalf("toast = %q", got)
	}
	contains(t, h.f.screen(t, ali).Text, "🧮 حیساب بات")

	// Migration is idempotent on an existing database.
	if err := h.b.st.Migrate(); err != nil {
		t.Fatal(err)
	}
	if err := h.b.st.Migrate(); err != nil {
		t.Fatal(err)
	}
}

// TestRunProcessesUpdatesAndStopsGracefully drives the real poll loop.
func TestRunProcessesUpdatesAndStopsGracefully(t *testing.T) {
	h := newHarness(t)
	id := h.userMsg(ali, "/start")
	h.f.mu.Lock()
	h.f.updates = []telegram.Update{{UpdateID: 1, Message: textMsg(ali, id, "/start")}}
	h.f.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- h.b.Run(ctx) }()

	deadline := time.Now().Add(3 * time.Second)
	for len(h.f.bots(ali)) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if len(h.f.bots(ali)) != 1 {
		t.Fatal("the poll loop did not process the update")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not stop after cancel")
	}
}

// TestHTMLEscaping: names and reasons are user text; a tag in them must not
// break the message (the fake rejects any HTML the bot did not mean to send).
func TestHTMLEscaping(t *testing.T) {
	h := newHarness(t)
	h.say(ali, "عرفان به من ۲۰۰ <b>&")
	h.say(ali, "عرفان به من ۲۰۰ a<i>b")
	if err := h.b.st.SetCard("ali", cardAli); err != nil {
		t.Fatal(err)
	}
	h.start(ali)
	h.press(ali, "جزئیات")
	h.press(ali, "ثبت حساب")
	h.press(ali, "کسی به من بدهکاره")
	h.press(ali, "عرفان")
	h.say(ali, "۱۰۰")
	h.say(ali, "<script>&amp;")
	contains(t, h.f.screen(t, ali).Text, "&lt;script&gt;&amp;amp;")
	h.pressOK(ali)
	h.say(ali, "/start")
	h.press(ali, "جزئیات")
	h.press(ali, "تاریخچه")
	h.press(ali, "عرفان")
	contains(t, h.f.screen(t, ali).Text, "&lt;script&gt;&amp;amp;")
}

// TestDraftsAreOwnerBound is the store-level half of §3.4.
func TestDraftsAreOwnerBound(t *testing.T) {
	h := newHarness(t)
	id, err := h.b.putDraft("ali", ali, payload{Kind: kindAdd})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(payload{})
	_ = raw
	if d, _ := h.b.st.ConsumeDraft(id, "erfan"); d != nil {
		t.Fatal("another member consumed Ali's draft")
	}
	if d, _ := h.b.st.ConsumeDraft(id, "ali"); d == nil {
		t.Fatal("the owner could not consume the draft")
	}
	if d, _ := h.b.st.ConsumeDraft(id, "ali"); d != nil {
		t.Fatal("a draft must be consumable only once")
	}
	_ = store.ErrNotFound
}
