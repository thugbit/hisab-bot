package bot

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/thugbit/hisab-bot/internal/store"
)

// tickNow runs one scheduler pass at the fake clock's time.
func (h *harness) tickNow() {
	h.t.Helper()
	h.b.tick(ctxBG(), h.clock)
	h.b.wait()
}

func deletedCount(h *harness, chat, id int64) int {
	return h.f.count(fmt.Sprintf("deleteMessage:%d:%d", chat, id))
}

// TestRefreshAtFortySixHours: a screen is re-sent silently once it is 46 hours
// old, not a minute before, and the old message is deleted.
func TestRefreshAtFortySixHours(t *testing.T) {
	h := newHarness(t)
	h.seed(store.Entry{Debtor: "erfan", Creditor: "ali", Amount: 234000})
	old := h.start(ali)
	if old.Silent {
		t.Fatal("a screen the user asked for must keep its sound")
	}

	h.advance(46*time.Hour - 20*time.Minute)
	h.tickNow()
	if cur := h.f.screen(t, ali); cur.ID != old.ID {
		t.Fatalf("refreshed at 45h40m: %s", dump(h.f.live(ali)))
	}

	h.advance(20 * time.Minute) // exactly 46h, and a sweep is due
	sends := h.f.count("sendMessage")
	h.tickNow()
	cur := h.f.screen(t, ali) // exactly one bot message
	if cur.ID == old.ID {
		t.Fatal("not refreshed at 46h")
	}
	if !cur.Silent {
		t.Fatal("the refresh must be sent with disable_notification")
	}
	if cur.Text != old.Text || fmt.Sprint(cur.Labels) != fmt.Sprint(old.Labels) {
		t.Fatalf("the refresh changed the screen:\n%s\n%s", old.Text, cur.Text)
	}
	if deletedCount(h, ali, old.ID) != 1 {
		t.Fatalf("old message %d was not deleted once: %v", old.ID, h.f.calls)
	}
	if h.f.count("sendMessage") != sends+1 {
		t.Fatal("the refresh must send exactly one message")
	}
	// Nobody else's chat was touched.
	if len(h.f.live(erfan)) != 0 || len(h.f.live(mamad)) != 0 {
		t.Fatal("chats without a screen got a message")
	}

	// The new message works like any screen.
	h.press(ali, "موجودی")
	if got := h.f.screen(t, ali); got.ID != cur.ID {
		t.Fatal("navigation after a refresh should edit the new message in place")
	}

	// And its own clock starts at the new send time: nothing for another 46h.
	h.advance(11 * time.Minute)
	h.tickNow()
	if h.f.screen(t, ali).ID != cur.ID {
		t.Fatal("a fresh refresh must not repeat on the next sweep")
	}
}

// TestRefreshClockIsTheSendTimeNotTheEditTime: Telegram's 48 hours run from
// the send, so an edit a few hours ago must not postpone the refresh.
func TestRefreshClockIsTheSendTimeNotTheEditTime(t *testing.T) {
	h := newHarness(t)
	old := h.start(ali)
	h.advance(40 * time.Hour)
	h.press(ali, "موجودی") // edits the same message in place
	if h.f.screen(t, ali).ID != old.ID {
		t.Fatal("setup: the press should edit in place")
	}

	h.advance(6 * time.Hour) // 46h after the send, 6h after the edit
	h.tickNow()
	cur := h.f.screen(t, ali)
	if cur.ID == old.ID || !cur.Silent {
		t.Fatalf("not refreshed 46h after the send: %s", dump(h.f.live(ali)))
	}
	contains(t, cur.Text, title(glyphBrand, nameBalances)) // same screen, as the user left it
}

// TestRefreshIsThrottled: the scheduler looks at the chats about every ten
// minutes, not on every 20-second tick.
func TestRefreshIsThrottled(t *testing.T) {
	h := newHarness(t)
	old := h.start(ali)

	h.advance(46*time.Hour - 5*time.Minute)
	h.tickNow() // the first sweep finds the screen too young
	h.advance(5 * time.Minute)
	h.tickNow() // 46h old now, but the last sweep was five minutes ago
	if h.f.screen(t, ali).ID != old.ID {
		t.Fatal("a sweep inside the ten-minute throttle must not look at the chats")
	}
	h.advance(6 * time.Minute)
	h.tickNow()
	if cur := h.f.screen(t, ali); cur.ID == old.ID || !cur.Silent {
		t.Fatalf("the next sweep, eleven minutes after the first, should refresh: %s", dump(h.f.live(ali)))
	}
}

// TestRefreshCancelsAStaleCard: a user with a typed message and its card
// waiting for two days gets the flow cancelled, both messages deleted and a
// silent main menu.
func TestRefreshCancelsAStaleCard(t *testing.T) {
	h := newHarness(t)
	h.start(ali)
	t1 := h.say(ali, "عرفان به من ۲۰۰ بستنی")
	card := h.f.bots(ali)[0]
	contains(t, card.Text, "تایید ثبت")
	var draft string
	if st := h.b.uiLoad(ali); st.Pending == "" {
		t.Fatal("setup: no pending draft")
	} else {
		draft = st.Pending
	}

	h.advance(46 * time.Hour)
	h.tickNow()

	live := h.f.live(ali)
	if len(live) != 1 {
		t.Fatalf("want one message (a silent menu), got %s", dump(live))
	}
	menu := live[0]
	if !menu.FromBot || !menu.Silent || menu.ID == card.ID {
		t.Fatalf("the replacement is not a new silent bot message: %+v", menu)
	}
	contains(t, menu.Text, homeTitle)
	notContains(t, menu.Text, "تایید ثبت")
	if deletedCount(h, ali, t1) != 1 || deletedCount(h, ali, card.ID) != 1 {
		t.Fatalf("the typed message and the card must both be deleted: %v", h.f.calls)
	}
	st := h.b.uiLoad(ali)
	if st.Pending != "" || st.Flow != nil || len(st.Users) != 0 || st.Screen != scHome || st.Msg != menu.ID {
		t.Fatalf("state after the refresh: %+v", st)
	}
	// The draft was spent, not left to be confirmed from somewhere.
	if d, err := h.b.st.GetDraft(draft); err != nil || d == nil || d.ConsumedAt == nil {
		t.Fatalf("the pending draft must be consumed: %+v %v", d, err)
	}
	if n := h.net("erfan", "ali"); n != 0 {
		t.Fatalf("nothing was booked: net = %d", n)
	}
}

// TestRefreshCancelsAStaleFlow: the same for the button flow and the typed
// card-number prompt.
func TestRefreshCancelsAStaleFlow(t *testing.T) {
	for name, walk := range map[string]func(h *harness){
		"button flow": func(h *harness) {
			h.press(ali, "جزئیات")
			h.press(ali, "ثبت حساب")
			h.press(ali, "من خرج کردم")
		},
		"card prompt": func(h *harness) {
			h.press(ali, "جزئیات")
			h.press(ali, "تنظیمات")
			h.press(ali, "تغییر شماره")
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			h.start(ali)
			walk(h)
			old := h.f.screen(t, ali)

			h.advance(47 * time.Hour)
			h.tickNow()

			cur := h.f.screen(t, ali)
			if cur.ID == old.ID || !cur.Silent {
				t.Fatalf("not replaced silently: %s", dump(h.f.live(ali)))
			}
			contains(t, cur.Text, homeTitle)
			if st := h.b.uiLoad(ali); st.Flow != nil || st.Screen != scHome {
				t.Fatalf("flow survived: %+v", st)
			}
		})
	}
}

// TestRefreshKeepsSoundForEverythingElse: only the refresh is silent. A pushed
// notification, a screen the user asked for and the weekly reminder all ring.
func TestRefreshKeepsSoundForEverythingElse(t *testing.T) {
	h := newHarness(t)
	h.start(ali)
	h.start(erfan)
	h.advance(46 * time.Hour)
	h.tickNow()
	if !h.f.screen(t, erfan).Silent {
		t.Fatal("setup: the refresh should be silent")
	}

	h.say(ali, "عرفان به من ۲۰۰ بستنی")
	h.pressOK(ali)
	push := h.f.screen(t, erfan)
	contains(t, push.Text, glyphBanner)
	if push.Silent {
		t.Fatal("the notification push must keep its sound")
	}
	if h.f.screen(t, ali).Silent {
		t.Fatal("the user's own confirmed menu must keep its sound")
	}
	h.say(erfan, "/start")
	if h.f.screen(t, erfan).Silent {
		t.Fatal("/start must keep its sound")
	}
}

// TestRefreshStartsTheClockForOldRows: a ui_state row written before send times
// were tracked has no age, so the first sweep only starts its clock.
func TestRefreshStartsTheClockForOldRows(t *testing.T) {
	h := newHarness(t)
	old := h.start(ali)
	st := h.b.uiLoad(ali)
	st.Sent = 0
	h.b.uiSave(ali, "ali", st)

	h.advance(50 * time.Hour)
	h.tickNow()
	if h.f.screen(t, ali).ID != old.ID {
		t.Fatal("an unknown age must not refresh")
	}
	if got := h.b.uiLoad(ali).Sent; got != h.clock.Unix() {
		t.Fatalf("clock not started: sent = %d, want %d", got, h.clock.Unix())
	}
	h.advance(46*time.Hour + 10*time.Minute)
	h.tickNow()
	if h.f.screen(t, ali).ID == old.ID {
		t.Fatal("refresh never happened after the clock started")
	}
}

// TestRefreshFailureKeepsTheOldScreen: when Telegram refuses the send, the old
// message stays (never an empty chat) and the next sweep tries again.
func TestRefreshFailureKeepsTheOldScreen(t *testing.T) {
	h := newHarness(t)
	old := h.start(ali)
	h.advance(46 * time.Hour)

	h.f.mu.Lock()
	h.f.failing["sendMessage"] = true
	h.f.mu.Unlock()
	h.tickNow()
	if cur := h.f.screen(t, ali); cur.ID != old.ID {
		t.Fatalf("the old screen must survive a failed refresh: %s", dump(h.f.live(ali)))
	}
	if st := h.b.uiLoad(ali); st.Msg != old.ID {
		t.Fatalf("state lost the old message: %+v", st)
	}

	h.f.mu.Lock()
	h.f.failing["sendMessage"] = false
	h.f.mu.Unlock()
	h.advance(11 * time.Minute)
	h.tickNow()
	if cur := h.f.screen(t, ali); cur.ID == old.ID || !cur.Silent {
		t.Fatalf("retry did not refresh: %s", dump(h.f.live(ali)))
	}
}

// TestSentTimeIsPersisted: the send time rides in the stored state, so it
// survives a restart.
func TestSentTimeIsPersisted(t *testing.T) {
	h := newHarness(t)
	h.start(ali)
	sent := h.clock.Unix()
	h.advance(10 * time.Hour)
	h.restart()
	if got := h.b.uiLoad(ali).Sent; got != sent {
		t.Fatalf("sent = %d after restart, want %d", got, sent)
	}
	_, _, raw, _, _ := h.b.st.GetUI(ali)
	var probe map[string]any
	if err := json.Unmarshal([]byte(raw), &probe); err != nil || probe["ss"] == nil {
		t.Fatalf("stored state lacks the send time: %s (%v)", raw, err)
	}
}
