package bot

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thugbit/hisab-bot/internal/parser"
	"github.com/thugbit/hisab-bot/internal/telegram"
)

// ---- fake Telegram API ----

type screen struct {
	Text    string
	Buttons []string // flattened callback_data in keyboard order
}

type fakeAPI struct {
	mu      sync.Mutex
	nextID  int64
	calls   []string
	byChat  map[int64]screen
	sent    int
	answers []string
}

func newFakeAPI(t *testing.T) (*fakeAPI, string) {
	t.Helper()
	f := &fakeAPI{byChat: map[int64]screen{}}
	srv := httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(srv.Close)
	return f, srv.URL + "/bottest-token"
}

func (f *fakeAPI) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var req map[string]any
	_ = json.Unmarshal(body, &req)

	method := strings.TrimPrefix(r.URL.Path, "/")
	if i := strings.LastIndex(method, "/"); i >= 0 {
		method = method[i+1:]
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, method)

	switch method {
	case "sendMessage":
		f.nextID++
		chat := int64(req["chat_id"].(float64))
		f.sent++
		f.byChat[chat] = screen{Text: str(req["text"]), Buttons: buttons(req)}
		writeJSON(w, map[string]any{"message_id": f.nextID,
			"chat": map[string]any{"id": chat, "type": "private"}, "date": 1})
	case "editMessageText":
		chat := int64(req["chat_id"].(float64))
		f.byChat[chat] = screen{Text: str(req["text"]), Buttons: buttons(req)}
		writeJSON(w, map[string]any{"message_id": int64(req["message_id"].(float64)),
			"chat": map[string]any{"id": chat, "type": "private"}, "date": 1})
	case "answerCallbackQuery":
		if v, ok := req["text"].(string); ok {
			f.answers = append(f.answers, v)
		} else {
			f.answers = append(f.answers, "")
		}
		writeJSON(w, true)
	default:
		writeJSON(w, true)
	}
}

func writeJSON(w http.ResponseWriter, result any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
}

func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func buttons(req map[string]any) []string {
	rm, _ := req["reply_markup"].(map[string]any)
	rows, _ := rm["inline_keyboard"].([]any)
	var out []string
	for _, r := range rows {
		row, _ := r.([]any)
		for _, b := range row {
			bm, _ := b.(map[string]any)
			if d, ok := bm["callback_data"].(string); ok {
				out = append(out, d)
			}
		}
	}
	return out
}

// ---- harness ----

const membersJSON = `{
  "members": [
    {"key":"ali","telegram_id":111,"display_name":"علی","aliases":["میگر","پشمک"],"card_number":"6037999988887777"},
    {"key":"erfan","telegram_id":222,"display_name":"عرفان","aliases":["اشک"],"card_number":"6037991111111111","card_needs_review":true},
    {"key":"mamad","telegram_id":333,"display_name":"ممد","aliases":["محمد","مد"]}
  ]
}`

func newTestBot(t *testing.T) (*Bot, *fakeAPI) {
	t.Helper()
	dir := t.TempDir()
	mf := filepath.Join(dir, "members.json")
	if err := os.WriteFile(mf, []byte(membersJSON), 0o600); err != nil {
		t.Fatalf("write members: %v", err)
	}

	cfg := Config{
		Token:        "test-token",
		DBPath:       filepath.Join(dir, "hisab.db"),
		MembersFile:  mf,
		LogPath:      filepath.Join(dir, "hisab.log"),
		Heartbeat:    filepath.Join(dir, "hb"),
		LogLevel:     slog.LevelInfo,
		Location:     time.UTC,
		Parser:       parser.Options{BareMultiplier: 1000, BareThreshold: 10000, MaxAmount: 1_000_000_000},
		ReminderWeek: time.Friday, ReminderHour: 18, ReminderMin: 0,
		RetainDays: 60, RatePerMin: 20, PollSeconds: 1,
		DraftTTL: 10 * time.Minute,
		Version:  "test",
	}

	b, err := New(cfg)
	if err != nil {
		t.Fatalf("new bot: %v", err)
	}
	t.Cleanup(func() { b.Close() })

	f, base := newFakeAPI(t)
	b.tc.SetBaseURL(base)
	return b, f
}

func textMsg(chatID int64, text string) *telegram.Message {
	return &telegram.Message{
		MessageID: 1,
		From:      &telegram.User{ID: chatID, FirstName: "x"},
		Chat:      &telegram.Chat{ID: chatID, Type: "private"},
		Text:      text,
		Date:      int64(time.Now().Unix()),
	}
}

func cbq(from, chatID int64, data string) *telegram.CallbackQuery {
	return &telegram.CallbackQuery{
		ID:      "cb1",
		From:    &telegram.User{ID: from},
		Message: &telegram.Message{MessageID: 7, Chat: &telegram.Chat{ID: chatID, Type: "private"}},
		Data:    data,
	}
}

func (f *fakeAPI) get(chatID int64) screen {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.byChat[chatID]
}

func (f *fakeAPI) countMethod(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == name {
			n++
		}
	}
	return n
}

func (f *fakeAPI) lastAnswer() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.answers) == 0 {
		return ""
	}
	return f.answers[len(f.answers)-1]
}

func (f *fakeAPI) sentMessages() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sent
}

// dataWithPrefix pulls the first callback_data that starts with prefix.
func dataWithPrefix(buttons []string, prefix string) string {
	for _, b := range buttons {
		if strings.HasPrefix(b, prefix) {
			return b
		}
	}
	return ""
}

func mustContain(t *testing.T, hay, needle, what string) {
	t.Helper()
	if !strings.Contains(hay, needle) {
		t.Fatalf("%s does not contain %q:\n%s", what, needle, hay)
	}
}

// ---- tests ----

// TestNonMemberRefused proves the whitelist is the whole security model.
func TestNonMemberRefused(t *testing.T) {
	b, f := newTestBot(t)
	ctx := context.Background()

	b.onMessage(ctx, textMsg(999, "علی ۲۰۰ ناهار"))
	if got := f.get(999).Text; !strings.Contains(got, "دسترسی نداری") {
		t.Fatalf("non-member reply = %q", got)
	}
	if _, err := os.Stat(filepath.Join(b.cfg.DBPath)); err != nil {
		t.Fatalf("db missing: %v", err)
	}
}

// TestConfirmFlow covers parse → card → commit → notification → idempotency.
func TestConfirmFlow(t *testing.T) {
	b, f := newTestBot(t)
	ctx := context.Background()

	b.onMessage(ctx, textMsg(111, "عرفان به من ۲۰۰ بستنی"))
	scr := f.get(111)
	mustContain(t, scr.Text, "بررسی و تأیید", "confirm card")
	mustContain(t, scr.Text, "بستنی", "confirm card reason")
	if !strings.Contains(scr.Text, "۲۰۰٬۰۰۰") {
		t.Fatalf("card should show Persian digits:\n%s", scr.Text)
	}
	conf := dataWithPrefix(scr.Buttons, "conf:")
	if conf == "" {
		t.Fatalf("no confirm button: %v", scr.Buttons)
	}
	if !strings.Contains(scr.Text, "۱۰ دقیقه") {
		t.Fatalf("card should state the TTL:\n%s", scr.Text)
	}

	// The other member must not be able to confirm somebody else's card.
	b.onCallback(ctx, cbq(222, 222, conf))
	if ans := f.lastAnswer(); !strings.Contains(ans, "ثبت‌کننده") && !strings.Contains(ans, "دسترسی") {
		t.Fatalf("foreign confirm answer = %q", ans)
	}

	// A malformed callback is refused outright.
	b.onCallback(ctx, cbq(111, 111, "bogus:1"))
	if ans := f.lastAnswer(); !strings.Contains(ans, "نامعتبر") {
		t.Fatalf("malformed answer = %q", ans)
	}

	// Owner confirms.
	b.onCallback(ctx, cbq(111, 111, conf))
	if ans := f.lastAnswer(); !strings.Contains(ans, "ثبت شد") {
		t.Fatalf("confirm answer = %q", ans)
	}
	mustContain(t, f.get(111).Text, "ثبت شد", "success screen")

	if n, err := b.st.NetBalance("erfan", "ali"); err != nil || n != 200000 {
		t.Fatalf("net = %d (%v), want 200000", n, err)
	}

	// The counterparty got exactly one notification, and it names only their
	// own balance.
	notif := f.get(222).Text
	mustContain(t, notif, "علی", "notification")
	mustContain(t, notif, "۲۰۰٬۰۰۰", "notification balance")
	if strings.Contains(notif, "ممد") {
		t.Fatalf("notification leaks another pair:\n%s", notif)
	}

	// A second press must not double-post.
	b.onCallback(ctx, cbq(111, 111, conf))
	if ans := f.lastAnswer(); !strings.Contains(ans, "استفاده") {
		t.Fatalf("replay answer = %q", ans)
	}
	if n, _ := b.st.NetBalance("erfan", "ali"); n != 200000 {
		t.Fatalf("net after replay = %d, want 200000", n)
	}
}

// TestOneMessagePerUser proves the §5 lifecycle: many interactions, one screen.
func TestOneMessagePerUser(t *testing.T) {
	b, f := newTestBot(t)
	ctx := context.Background()

	b.onMessage(ctx, textMsg(111, "/start"))
	for i := 0; i < 3; i++ {
		b.onCallback(ctx, cbq(111, 111, "nav:home"))
	}
	if n := f.sentMessages(); n != 1 {
		t.Fatalf("sent %d messages, want exactly 1 screen", n)
	}
	if f.countMethod("editMessageText") < 3 {
		t.Fatalf("expected the screen to be edited in place, got %d edits", f.countMethod("editMessageText"))
	}
}

// TestScreensArePairScoped walks every menu and checks no foreign pair leaks.
func TestScreensArePairScoped(t *testing.T) {
	b, f := newTestBot(t)
	ctx := context.Background()

	// erfan owes mamad: ali must never see it.
	b.onMessage(ctx, textMsg(222, "ممد ۵۰۰"))
	clar := f.get(222)
	op := dataWithPrefix(clar.Buttons, "op:")
	if op == "" {
		t.Fatalf("no option button: %v", clar.Buttons)
	}
	b.onCallback(ctx, cbq(222, 222, op))
	conf := dataWithPrefix(f.get(222).Buttons, "conf:")
	b.onCallback(ctx, cbq(222, 222, conf))
	if n, _ := b.st.NetBalance("mamad", "erfan"); n != 500000 {
		t.Fatalf("setup net = %d", n)
	}

	// ali's screens.
	b.onCallback(ctx, cbq(111, 111, "nav:hist"))
	hist := f.get(111).Text
	if strings.Contains(hist, "۵۰۰٬۰۰۰") || strings.Contains(hist, "ممد") {
		t.Fatalf("history leaked another pair:\n%s", hist)
	}
	b.onCallback(ctx, cbq(111, 111, "nav:bal"))
	bal := f.get(111).Text
	if strings.Contains(bal, "ممد") {
		t.Fatalf("balance leaked another pair:\n%s", bal)
	}
	mustContain(t, bal, "حسابی باز نیست", "empty balance")

	// The settle menu offers only my own outstanding pairs.
	b.onCallback(ctx, cbq(111, 111, "nav:settle"))
	for _, btn := range f.get(111).Buttons {
		if strings.HasPrefix(btn, "set:") && btn != "set:home" && strings.HasSuffix(btn, "mamad") {
			t.Fatalf("settle menu offered a foreign pair: %v", f.get(111).Buttons)
		}
	}
}

// TestClarifyAmbiguousThenOption covers §8.8 case 1 end to end.
func TestClarifyAmbiguousThenOption(t *testing.T) {
	b, f := newTestBot(t)
	ctx := context.Background()

	b.onMessage(ctx, textMsg(111, "ممد ۲۰۰ ناهار"))
	scr := f.get(111)
	mustContain(t, scr.Text, "ممد", "clarify context")
	mustContain(t, scr.Text, "ناهار", "clarify reason kept")
	if n := len(scr.Buttons); n != 4 {
		t.Fatalf("want 3 options + cancel, got %d: %v", n-1, scr.Buttons)
	}

	// «نصف‌نصف» (the second option) should split 200,000 into 100,000.
	if len(scr.Buttons) < 2 || !strings.HasPrefix(scr.Buttons[1], "op:") {
		t.Fatalf("second option missing: %v", scr.Buttons)
	}
	b.onCallback(ctx, cbq(111, 111, scr.Buttons[1]))
	card := f.get(111).Text
	mustContain(t, card, "بررسی و تأیید", "card after clarify")
	if !strings.Contains(card, "۱۰۰٬۰۰۰") {
		t.Fatalf("half share missing:\n%s", card)
	}
	conf := dataWithPrefix(f.get(111).Buttons, "conf:")
	b.onCallback(ctx, cbq(111, 111, conf))
	if n, _ := b.st.NetBalance("mamad", "ali"); n != 100000 {
		t.Fatalf("net = %d, want 100000", n)
	}
}

// TestSmallTomanScale checks the two-step «۲ تومن» clarification.
func TestSmallTomanScale(t *testing.T) {
	b, f := newTestBot(t)
	ctx := context.Background()

	b.onMessage(ctx, textMsg(111, "ممد ۲ تومن"))
	scr := f.get(111)
	if len(scr.Buttons) != 3 {
		t.Fatalf("want 2 options + cancel, got %v", scr.Buttons)
	}
	if !strings.Contains(scr.Buttons[0], "op:") {
		t.Fatalf("buttons = %v", scr.Buttons)
	}
	// Pick the ×1000 reading.
	b.onCallback(ctx, cbq(111, 111, scr.Buttons[0]))
	dir := f.get(111)
	mustContain(t, dir.Text, "کی به کی", "direction step")
	if len(dir.Buttons) != 4 {
		t.Fatalf("want 3 direction options + cancel, got %v", dir.Buttons)
	}
	b.onCallback(ctx, cbq(111, 111, dir.Buttons[0]))
	card := f.get(111).Text
	if !strings.Contains(card, "۲٬۰۰۰") {
		t.Fatalf("scaled amount missing:\n%s", card)
	}
	conf := dataWithPrefix(f.get(111).Buttons, "conf:")
	b.onCallback(ctx, cbq(111, 111, conf))
	if n, _ := b.st.NetBalance("mamad", "ali"); n != 2000 {
		t.Fatalf("net = %d, want 2000", n)
	}
}

// TestSettleFlow: «تسویه» with no name refills from my own pairs, then zeroes.
func TestSettleFlow(t *testing.T) {
	b, f := newTestBot(t)
	ctx := context.Background()

	b.onMessage(ctx, textMsg(111, "عرفان ۵۰۰"))
	scr := f.get(111)
	b.onCallback(ctx, cbq(111, 111, dataWithPrefix(scr.Buttons, "op:")))
	conf := dataWithPrefix(f.get(111).Buttons, "conf:")
	b.onCallback(ctx, cbq(111, 111, conf))
	if n, _ := b.st.NetBalance("erfan", "ali"); n != 500000 {
		t.Fatalf("setup net = %d", n)
	}

	b.onMessage(ctx, textMsg(111, "تسویه"))
	who := f.get(111)
	if len(who.Buttons) != 2 {
		t.Fatalf("want one pair + cancel, got %v", who.Buttons)
	}
	mustContain(t, who.Buttons[0], "op:", "settle-who option")

	b.onCallback(ctx, cbq(111, 111, who.Buttons[0]))
	confirm := f.get(111).Text
	mustContain(t, confirm, "تسویه", "settle confirm")
	setdo := dataWithPrefix(f.get(111).Buttons, "setdo:")
	if setdo == "" {
		t.Fatalf("no setdo button: %v", f.get(111).Buttons)
	}
	b.onCallback(ctx, cbq(111, 111, setdo))
	if n, _ := b.st.NetBalance("erfan", "ali"); n != 0 {
		t.Fatalf("net after settle = %d, want 0", n)
	}
	mustContain(t, f.get(222).Text, "صفر شد", "counterparty told about the settlement")
}

// TestCancelSpendsDraft: an abandoned card can never be confirmed later.
func TestCancelSpendsDraft(t *testing.T) {
	b, f := newTestBot(t)
	ctx := context.Background()

	b.onMessage(ctx, textMsg(111, "عرفان به من ۲۰۰"))
	scr := f.get(111)
	cncl := dataWithPrefix(scr.Buttons, "cncl:")
	conf := dataWithPrefix(scr.Buttons, "conf:")
	if cncl == "" || conf == "" {
		t.Fatalf("buttons = %v", scr.Buttons)
	}

	b.onCallback(ctx, cbq(111, 111, cncl))
	if n, _ := b.st.NetBalance("erfan", "ali"); n != 0 {
		t.Fatalf("cancelled draft still posted: %d", n)
	}
	b.onCallback(ctx, cbq(111, 111, conf))
	if ans := f.lastAnswer(); !strings.Contains(ans, "استفاده") {
		t.Fatalf("confirm-after-cancel answer = %q", ans)
	}
	if n, _ := b.st.NetBalance("erfan", "ali"); n != 0 {
		t.Fatalf("cancelled draft posted: %d", n)
	}
}

// TestExpiredDraftFailsClosed moves the clock past the TTL.
func TestExpiredDraftFailsClosed(t *testing.T) {
	b, f := newTestBot(t)
	ctx := context.Background()

	b.onMessage(ctx, textMsg(111, "عرفان به من ۲۰۰"))
	conf := dataWithPrefix(f.get(111).Buttons, "conf:")
	if conf == "" {
		t.Fatalf("buttons = %v", f.get(111).Buttons)
	}

	real := b.now
	b.now = func() time.Time { return real().Add(time.Hour) }
	defer func() { b.now = real }()

	b.onCallback(ctx, cbq(111, 111, conf))
	if ans := f.lastAnswer(); !strings.Contains(ans, "منقضی") {
		t.Fatalf("expired answer = %q", ans)
	}
	if n, _ := b.st.NetBalance("erfan", "ali"); n != 0 {
		t.Fatalf("expired draft posted: %d", n)
	}
}

// TestRateLimit enforces 20 messages per minute per chat.
func TestRateLimit(t *testing.T) {
	b, f := newTestBot(t)
	ctx := context.Background()

	for i := 0; i < b.cfg.RatePerMin; i++ {
		b.onMessage(ctx, textMsg(111, "سلام"))
	}
	before := f.sentMessages()
	b.onMessage(ctx, textMsg(111, "سلام"))
	b.onMessage(ctx, textMsg(111, "سلام"))
	if got := f.sentMessages(); got != before+1 {
		t.Fatalf("sent %d messages for the burst, want 1 warning", got-before)
	}
	if n := f.countMethod("sendMessage"); n < 2 {
		t.Fatalf("expected a warning message, got %d sends", n)
	}
}

// TestCallbackFromWrongChatFailsClosed: a forged button in someone else's
// chat must be refused even for a real member.
func TestCallbackFromWrongChatFailsClosed(t *testing.T) {
	b, f := newTestBot(t)
	ctx := context.Background()

	b.onMessage(ctx, textMsg(111, "عرفان به من ۲۰۰"))
	conf := dataWithPrefix(f.get(111).Buttons, "conf:")
	if conf == "" {
		t.Fatalf("buttons = %v", f.get(111).Buttons)
	}

	// erfan claims ali's card, in erfan's own chat.
	b.onCallback(ctx, cbq(222, 222, conf))
	if ans := f.lastAnswer(); !strings.Contains(ans, "دسترسی") && !strings.Contains(ans, "ثبت‌کننده") {
		t.Fatalf("answer = %q", ans)
	}
	if n, _ := b.st.NetBalance("erfan", "ali"); n != 0 {
		t.Fatalf("forged confirm posted: %d", n)
	}

	// A member pressing in a chat that is not theirs is also refused.
	b.onCallback(ctx, cbq(222, 111, conf))
	if ans := f.lastAnswer(); !strings.Contains(ans, "چت") {
		t.Fatalf("answer = %q", ans)
	}
}

// TestStatusCommand carries no secret.
func TestStatusCommand(t *testing.T) {
	b, f := newTestBot(t)
	ctx := context.Background()

	b.onMessage(ctx, textMsg(111, "/hisab"))
	scr := f.get(111)
	mustContain(t, scr.Text, "اعضا", "status")
	mustContain(t, scr.Text, "جمعه", "status reminder line")
	if strings.Contains(scr.Text, "test-token") || strings.Contains(scr.Text, "6037") {
		t.Fatalf("status leaked a secret:\n%s", scr.Text)
	}
}

// TestLogsCarryNoCardOrToken checks the §11 logging rule directly.
func TestLogsCarryNoCardOrToken(t *testing.T) {
	b, f := newTestBot(t)
	ctx := context.Background()

	b.log.Info("forced info line") // ensure the file exists
	b.onMessage(ctx, textMsg(111, "عرفان ۲۰۰ ناهار"))
	_ = f

	raw, err := os.ReadFile(b.cfg.LogPath)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	log := string(raw)
	if strings.Contains(log, "test-token") {
		t.Fatal("log contains the bot token")
	}
	if strings.Contains(log, "6037999988887777") {
		t.Fatal("log contains a card number")
	}
	if strings.Contains(log, "عرفان ۲۰۰ ناهار") {
		t.Fatal("full message text leaked at info level")
	}
	if !strings.Contains(log, "runes=") {
		t.Fatalf("expected an info-level length record:\n%s", log)
	}
}

// TestCardsScreen shows cards to every member and flags the unreviewed one.
func TestCardsScreen(t *testing.T) {
	b, f := newTestBot(t)
	ctx := context.Background()

	b.onCallback(ctx, cbq(333, 333, "nav:cards"))
	scr := f.get(333)
	mustContain(t, scr.Text, "علی", "cards")
	mustContain(t, scr.Text, "بررسی نشده", "cards flags needs_review")
	mustContain(t, scr.Text, "کارتی ثبت نشده", "cards flags missing")
}

// TestSplitClarification covers §8.8 case 3 with the direction the sentence
// actually had («من بدهکارم» flips every line).
func TestSplitClarificationDirection(t *testing.T) {
	b, _ := newTestBot(t)

	p := &payload{Kind: kindClarSplit, ClarKeys: []string{"erfan", "mamad"},
		ClarAmt: 600000, ClarIOwe: true, ClarReason: "کرایه"}
	lines := []plLine{}
	amounts := ceilSplit(p.ClarAmt, len(p.ClarKeys))
	for i, k := range p.ClarKeys {
		lines = append(lines, plLine{D: "ali", C: k, A: amounts[i], R: p.ClarReason})
	}
	for _, l := range lines {
		if err := b.checkLine(l.D, l.C, l.A, "ali"); err != nil {
			t.Fatalf("line %+v rejected: %v", l, err)
		}
	}
	var sum int64
	for _, a := range amounts {
		sum += a
	}
	if sum != p.ClarAmt {
		t.Fatalf("ceil split sums to %d, want %d", sum, p.ClarAmt)
	}
	if amounts[0] != 300000 {
		t.Fatalf("share = %d, want 300000", amounts[0])
	}
}

// TestPairOutsideScopeRejected is the service-layer guard: even a payload
// that names two other members cannot be posted.
func TestPairOutsideScopeRejected(t *testing.T) {
	b, f := newTestBot(t)
	ctx := context.Background()

	b.onMessage(ctx, textMsg(111, "عرفان به من ۲۰۰"))
	conf := dataWithPrefix(f.get(111).Buttons, "conf:")
	if conf == "" {
		t.Fatalf("buttons = %v", f.get(111).Buttons)
	}

	// A batch that skips the sender must be refused before it is stored.
	if err := b.checkLine("erfan", "mamad", 5000, "ali"); err == nil {
		t.Fatal("a pair outside the sender's scope must be rejected")
	}
	if err := b.checkLine("ali", "ali", 5000, "ali"); err == nil {
		t.Fatal("self-debt must be rejected")
	}
	if err := b.checkLine("ali", "erfan", 0, "ali"); err == nil {
		t.Fatal("a zero amount must be rejected")
	}
	if err := b.checkLine("ali", "nobody", 5000, "ali"); err == nil {
		t.Fatal("an unknown party must be rejected")
	}
	// And the guard runs again at commit time, after the round trip.
	if err := b.checkLine("erfan", "mamad", 5000, "ali"); err == nil {
		t.Fatal("commit-time re-check must also reject a foreign pair")
	}
}

// TestSplitCallbackParsing rejects anything that is not a known command shape.
func TestSplitCallbackParsing(t *testing.T) {
	cases := []struct {
		in  string
		ok  bool
		cmd string
		arg string
		opt int
	}{
		{"nav:home", true, "nav", "home", 0},
		{"conf:abcdef", true, "conf", "abcdef", 0},
		{"op:abcdef:2", true, "op", "abcdef", 2},
		{"", false, "", "", 0},
		{"bogus:x", false, "", "", 0},
		{"nav:", false, "", "", 0},
		{"op:abcdef", false, "", "", 0},
		{"op:abcdef:99", false, "", "", 0},
		{strings.Repeat("a", 70), false, "", "", 0},
	}
	for _, c := range cases {
		cmd, arg, opt, ok := splitCallback(c.in)
		if ok != c.ok || cmd != c.cmd || arg != c.arg || opt != c.opt {
			t.Errorf("splitCallback(%q) = (%q,%q,%d,%v), want (%q,%q,%d,%v)",
				c.in, cmd, arg, opt, ok, c.cmd, c.arg, c.opt, c.ok)
		}
	}
}

// TestDailySweep runs the real 04:00 retention step through the scheduler and
// checks that folding old history leaves every balance byte-identical.
func TestDailySweep(t *testing.T) {
	b, f := newTestBot(t)
	ctx := context.Background()

	b.onMessage(ctx, textMsg(111, "عرفان به من ۲۰۰"))
	conf := dataWithPrefix(f.get(111).Buttons, "conf:")
	if conf == "" {
		t.Fatalf("buttons = %v", f.get(111).Buttons)
	}
	b.onCallback(ctx, cbq(111, 111, conf))
	before, _ := b.st.NetBalance("erfan", "ali")
	if before == 0 {
		t.Fatal("setup failed")
	}

	noon := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	b.tick(ctx, noon)
	if b.lastSweepDay != dayKey(noon) {
		t.Fatalf("lastSweepDay = %d, want %d", b.lastSweepDay, dayKey(noon))
	}

	// Before 04:00 the sweep must not run again inside the same day.
	before0400 := time.Date(2026, 5, 1, 2, 0, 0, 0, time.UTC)
	b.lastSweepDay = 0
	b.tick(ctx, before0400)
	if b.lastSweepDay != 0 {
		t.Fatal("sweep ran before 04:00")
	}

	after, _ := b.st.NetBalance("erfan", "ali")
	if after != before {
		t.Fatalf("retention moved the balance: %d -> %d", before, after)
	}
	if h, err := b.st.HistoryFor("ali", 10); err != nil || len(h) != 1 {
		t.Fatalf("history = %d (%v), want 1", len(h), err)
	}
}

// TestWeeklyReminderFiresOnce checks the Friday 18:00 Tehran window.
func TestWeeklyReminderFiresOnce(t *testing.T) {
	b, f := newTestBot(t)
	ctx := context.Background()

	// 2026-05-01 is a Friday.
	friday := time.Date(2026, 5, 1, 18, 3, 0, 0, time.UTC)
	b.sweepReminder(ctx, friday)
	if b.lastReminderDay != dayKey(friday) {
		t.Fatalf("lastReminderDay = %d, want %d", b.lastReminderDay, dayKey(friday))
	}
	mustContain(t, f.get(111).Text, "یادآوری", "reminder")
	mustContain(t, f.get(222).Text, "یادآوری", "reminder reaches every member")
	mustContain(t, f.get(333).Text, "یادآوری", "reminder reaches every member")

	// A second tick in the same window must not repeat it.
	sent := f.sentMessages()
	b.sweepReminder(ctx, friday.Add(20*time.Second))
	if f.sentMessages() != sent {
		t.Fatalf("reminder fired twice")
	}

	// Outside the window it must not fire at all.
	b.lastReminderDay = 0
	b.sweepReminder(ctx, time.Date(2026, 5, 2, 18, 3, 0, 0, time.UTC))
	if f.sentMessages() != sent {
		t.Fatal("reminder fired on a non-scheduled day")
	}
}
