package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thugbit/hisab-bot/internal/parser"
	"github.com/thugbit/hisab-bot/internal/store"
	"github.com/thugbit/hisab-bot/internal/telegram"
)

// ---- fake Telegram ----
//
// The fake keeps every chat as Telegram would: a list of live messages, user
// and bot alike. Tests assert on what is *in the chat*, which is what the
// lifecycle rules are about.

type fmsg struct {
	ID      int64
	FromBot bool
	Text    string
	Data    []string // callback_data in keyboard order
	Labels  []string // button labels in keyboard order
	Silent  bool     // sent with disable_notification
	Rows    []int    // buttons per keyboard row
}

type fakeAPI struct {
	mu      sync.Mutex
	nextID  int64
	chats   map[int64]map[int64]*fmsg
	calls   []string // "method:chat[:id]" in order
	answers []string
	actions map[int64]int // sendChatAction count per chat
	deleted [][]int64     // every deleteMessages batch
	failing map[string]bool
	block   map[int64]chan struct{} // sendMessage to this chat waits for the channel
	flood   int                     // next N deleteMessages calls answer 429
	updates []telegram.Update       // handed out by getUpdates
	t       *testing.T
}

func newFakeAPI(t *testing.T) (*fakeAPI, string) {
	t.Helper()
	f := &fakeAPI{
		chats:   map[int64]map[int64]*fmsg{},
		actions: map[int64]int{},
		failing: map[string]bool{},
		block:   map[int64]chan struct{}{},
		t:       t,
	}
	srv := httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(srv.Close)
	return f, srv.URL + "/bottest-token"
}

func (f *fakeAPI) fail(w http.ResponseWriter, code int, desc string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": code, "description": desc})
}

func (f *fakeAPI) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var req map[string]any
	_ = json.Unmarshal(body, &req)
	method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	chat := int64(0)
	if c, ok := req["chat_id"].(float64); ok {
		chat = int64(c)
	}

	f.mu.Lock()
	gate := f.block[chat]
	f.mu.Unlock()
	if method == "sendMessage" && gate != nil {
		<-gate
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("%s:%d", method, chat))
	if f.failing[method] {
		f.fail(w, 500, "forced failure")
		return
	}

	switch method {
	case "getUpdates":
		out := f.updates
		f.updates = nil
		if len(out) == 0 {
			f.mu.Unlock()
			time.Sleep(5 * time.Millisecond)
			f.mu.Lock()
		}
		writeJSON(w, out)
		return

	case "sendMessage":
		text := str(req["text"])
		f.checkText(text, req)
		f.nextID++
		f.put(chat, &fmsg{ID: f.nextID, FromBot: true, Text: text, Data: callbackData(req), Labels: callbackLabels(req),
			Silent: req["disable_notification"] == true, Rows: rowSizes(req)})
		writeJSON(w, map[string]any{"message_id": f.nextID, "chat": map[string]any{"id": chat, "type": "private"}, "date": 1})

	case "editMessageText":
		id := int64(req["message_id"].(float64))
		cur := f.chats[chat][id]
		if cur == nil {
			f.fail(w, 400, "Bad Request: message to edit not found")
			return
		}
		text := str(req["text"])
		f.checkText(text, req)
		next := &fmsg{ID: id, FromBot: true, Text: text, Data: callbackData(req), Labels: callbackLabels(req), Silent: cur.Silent, Rows: rowSizes(req)}
		if next.Text == cur.Text && strings.Join(next.Data, "|") == strings.Join(cur.Data, "|") &&
			strings.Join(next.Labels, "|") == strings.Join(cur.Labels, "|") {
			f.fail(w, 400, "Bad Request: message is not modified")
			return
		}
		f.chats[chat][id] = next
		writeJSON(w, map[string]any{"message_id": id, "chat": map[string]any{"id": chat, "type": "private"}, "date": 1})

	case "deleteMessage":
		id := int64(req["message_id"].(float64))
		if f.chats[chat][id] == nil {
			f.fail(w, 400, "Bad Request: message to delete not found")
			return
		}
		delete(f.chats[chat], id)
		f.calls[len(f.calls)-1] += fmt.Sprintf(":%d", id)
		writeJSON(w, true)

	case "deleteMessages":
		if f.flood > 0 {
			f.flood--
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 429,
				"description": "Too Many Requests: retry after 1", "parameters": map[string]any{"retry_after": 1}})
			return
		}
		var batch []int64
		for _, v := range req["message_ids"].([]any) {
			id := int64(v.(float64))
			batch = append(batch, id)
			delete(f.chats[chat], id)
		}
		if len(batch) > 100 {
			f.t.Errorf("deleteMessages batch of %d exceeds 100", len(batch))
		}
		f.deleted = append(f.deleted, batch)
		writeJSON(w, true)

	case "sendChatAction":
		f.actions[chat]++
		writeJSON(w, true)

	case "answerCallbackQuery":
		f.answers = append(f.answers, str(req["text"]))
		writeJSON(w, true)

	default:
		writeJSON(w, true)
	}
}

// checkText fails the test when Telegram would reject the message.
func (f *fakeAPI) checkText(text string, req map[string]any) {
	if req["parse_mode"] != "HTML" {
		f.t.Errorf("message not sent with parse_mode HTML: %q", text)
	}
	if err := validHTML(text); err != nil {
		f.t.Errorf("invalid HTML (%v): %q", err, text)
	}
	if n := len([]rune(text)); n == 0 || n > 4096 {
		f.t.Errorf("message length %d out of range", n)
	}
	for _, d := range callbackData(req) {
		if len(d) > 64 {
			f.t.Errorf("callback_data %q is %d bytes (max 64)", d, len(d))
		}
	}
}

// validHTML accepts the subset the bot uses: balanced <b> <i> <code>, and only
// the four HTML entities.
func validHTML(s string) error {
	var stack []string
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '<':
			j := strings.IndexByte(s[i:], '>')
			if j < 0 {
				return fmt.Errorf("unterminated tag at %d", i)
			}
			tag := s[i+1 : i+j]
			switch tag {
			case "b", "i", "code":
				stack = append(stack, tag)
			case "/b", "/i", "/code":
				if len(stack) == 0 || stack[len(stack)-1] != tag[1:] {
					return fmt.Errorf("unbalanced %s", tag)
				}
				stack = stack[:len(stack)-1]
			default:
				return fmt.Errorf("unsupported tag <%s>", tag)
			}
			i += j
		case '&':
			ok := false
			for _, e := range []string{"&amp;", "&lt;", "&gt;", "&quot;"} {
				if strings.HasPrefix(s[i:], e) {
					ok = true
				}
			}
			if !ok {
				return fmt.Errorf("bare & at %d", i)
			}
		case '>':
			return fmt.Errorf("bare > at %d", i)
		}
	}
	if len(stack) > 0 {
		return fmt.Errorf("unclosed %v", stack)
	}
	return nil
}

func (f *fakeAPI) put(chat int64, m *fmsg) {
	if f.chats[chat] == nil {
		f.chats[chat] = map[int64]*fmsg{}
	}
	f.chats[chat][m.ID] = m
}

func writeJSON(w http.ResponseWriter, result any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func keyboard(req map[string]any) [][]any {
	rm, _ := req["reply_markup"].(map[string]any)
	rows, _ := rm["inline_keyboard"].([]any)
	var out [][]any
	for _, r := range rows {
		row, _ := r.([]any)
		out = append(out, row)
	}
	return out
}

func rowSizes(req map[string]any) []int {
	var out []int
	for _, row := range keyboard(req) {
		out = append(out, len(row))
	}
	return out
}

func callbackData(req map[string]any) []string {
	var out []string
	for _, row := range keyboard(req) {
		for _, b := range row {
			bm, _ := b.(map[string]any)
			out = append(out, str(bm["callback_data"]))
		}
	}
	return out
}

func callbackLabels(req map[string]any) []string {
	var out []string
	for _, row := range keyboard(req) {
		for _, b := range row {
			bm, _ := b.(map[string]any)
			out = append(out, str(bm["text"]))
		}
	}
	return out
}

// ---- chat inspection ----

// live returns the messages currently in a chat, oldest first.
func (f *fakeAPI) live(chat int64) []*fmsg {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*fmsg
	for _, m := range f.chats[chat] {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// bots returns the bot's messages in a chat.
func (f *fakeAPI) bots(chat int64) []*fmsg {
	var out []*fmsg
	for _, m := range f.live(chat) {
		if m.FromBot {
			out = append(out, m)
		}
	}
	return out
}

// screen is THE bot message of a chat; it fails when there is not exactly one.
func (f *fakeAPI) screen(t *testing.T, chat int64) *fmsg {
	t.Helper()
	bs := f.bots(chat)
	if len(bs) != 1 {
		t.Fatalf("chat %d has %d bot messages, want exactly 1: %s", chat, len(bs), dump(f.live(chat)))
	}
	return bs[0]
}

func dump(ms []*fmsg) string {
	var parts []string
	for _, m := range ms {
		who := "user"
		if m.FromBot {
			who = "bot"
		}
		t := []rune(m.Text)
		if len(t) > 30 {
			t = t[:30]
		}
		parts = append(parts, fmt.Sprintf("%d/%s/%q", m.ID, who, string(t)))
	}
	return strings.Join(parts, " ")
}

func (f *fakeAPI) count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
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

func (f *fakeAPI) actionCount(chat int64) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.actions[chat]
}

// ---- the bot under test ----

const (
	ali   = int64(111)
	erfan = int64(222)
	mamad = int64(333)
)

// Luhn-valid test cards.
const (
	cardAli   = "6037991234567893"
	cardErfan = "6037999998888777"
	cardNew   = "6274123456789011"
)

const membersJSON = `{
  "members": [
    {"key":"ali","telegram_id":111,"display_name":"علی","aliases":["میگر","پشمک"],"card_number":"6037991234567893"},
    {"key":"erfan","telegram_id":222,"display_name":"عرفان","aliases":["اشک"],"card_number":"6037991111111111","card_needs_review":true},
    {"key":"mamad","telegram_id":333,"display_name":"ممد","aliases":["پمد","محمد","مد"],"card_number":"6037999998888777"}
  ]
}`

type harness struct {
	t     *testing.T
	b     *Bot
	f     *fakeAPI
	dir   string
	mf    string
	clock time.Time
	cfg   Config // what New was given, so restart can boot an identical process
	base  string // the fake Telegram's base URL
}

func newHarness(t *testing.T) *harness {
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
		LogLevel:     slog.LevelDebug,
		Location:     time.UTC,
		Parser:       parser.Options{BareMultiplier: 1000, BareThreshold: 10000, MaxAmount: 1_000_000_000},
		ReminderWeek: time.Friday, ReminderHour: 18, ReminderMin: 0,
		RetainDays: 60, RatePerMin: 20, PollSeconds: 1,
		DraftTTL: 15 * time.Minute,
		Version:  "test",
	}
	b, err := New(cfg)
	if err != nil {
		t.Fatalf("new bot: %v", err)
	}
	f, base := newFakeAPI(t)
	b.tc.SetBaseURL(base)
	h := &harness{t: t, f: f, dir: dir, mf: mf, cfg: cfg, base: base,
		clock: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)}
	h.adopt(b)
	return h
}

// adopt wires a freshly built bot to the fake Telegram and the fake clock.
func (h *harness) adopt(b *Bot) {
	h.b = b
	b.tc.SetBaseURL(h.base)
	b.now = func() time.Time { return h.clock }
	b.typingEvery = 5 * time.Millisecond
	b.announceGap = 0
	b.floodUnit = time.Millisecond
	h.t.Cleanup(func() { b.wait(); b.Close() })
}

// restart stops the bot and boots a new process on the same database, the same
// fake Telegram and the same clock: everything held in memory is gone, only
// what was persisted survives.
func (h *harness) restart() {
	h.t.Helper()
	h.b.wait()
	if err := h.b.Close(); err != nil {
		h.t.Fatalf("close: %v", err)
	}
	b, err := New(h.cfg)
	if err != nil {
		h.t.Fatalf("restart: %v", err)
	}
	h.adopt(b)
}

// advance moves the fake clock.
func (h *harness) advance(d time.Duration) { h.clock = h.clock.Add(d) }

// userMsg registers a message the user sent and returns its id.
func (h *harness) userMsg(chat int64, text string) int64 {
	h.f.mu.Lock()
	h.f.nextID++
	id := h.f.nextID
	h.f.put(chat, &fmsg{ID: id, Text: text})
	h.f.mu.Unlock()
	return id
}

func (h *harness) update(u telegram.Update) {
	h.t.Helper()
	h.b.dispatch(context.Background(), u)
	h.b.wait()
}

// say sends text as chat's user and returns the message id.
func (h *harness) say(chat int64, text string) int64 {
	h.t.Helper()
	id := h.userMsg(chat, text)
	h.update(telegram.Update{Message: textMsg(chat, id, text)})
	return id
}

// edit re-delivers message id with new text, as Telegram's edited_message.
func (h *harness) edit(chat, id int64, text string) {
	h.t.Helper()
	h.f.mu.Lock()
	h.f.chats[chat][id].Text = text
	h.f.mu.Unlock()
	h.update(telegram.Update{EditedMessage: textMsg(chat, id, text)})
}

// sticker sends a message without text.
func (h *harness) sticker(chat int64) int64 {
	h.t.Helper()
	id := h.userMsg(chat, "")
	h.update(telegram.Update{Message: textMsg(chat, id, "")})
	return id
}

func textMsg(chat, id int64, text string) *telegram.Message {
	return &telegram.Message{
		MessageID: id,
		From:      &telegram.User{ID: chat, FirstName: "x"},
		Chat:      &telegram.Chat{ID: chat, Type: "private"},
		Text:      text,
		Date:      time.Now().Unix(),
	}
}

// pressData presses a button by callback data on a given message id.
func (h *harness) pressData(from, chat, msgID int64, data string) {
	h.t.Helper()
	h.update(telegram.Update{CallbackQuery: &telegram.CallbackQuery{
		ID:      "cb",
		From:    &telegram.User{ID: from},
		Message: &telegram.Message{MessageID: msgID, Chat: &telegram.Chat{ID: chat, Type: "private"}},
		Data:    data,
	}})
}

// press taps the button with the given label on the chat's current screen.
func (h *harness) press(chat int64, label string) {
	h.t.Helper()
	s := h.f.screen(h.t, chat)
	for i, l := range s.Labels {
		if strings.Contains(l, label) {
			h.pressData(chat, chat, s.ID, s.Data[i])
			return
		}
	}
	h.t.Fatalf("no button %q on screen %q; buttons: %v", label, s.Text, s.Labels)
}

// pressOK taps the confirm button of the current card.
func (h *harness) pressOK(chat int64) { h.t.Helper(); h.press(chat, "تایید") }

// dataOf returns the callback data of the button with the label.
func (h *harness) dataOf(chat int64, label string) string {
	h.t.Helper()
	s := h.f.screen(h.t, chat)
	for i, l := range s.Labels {
		if strings.Contains(l, label) {
			return s.Data[i]
		}
	}
	h.t.Fatalf("no button %q on %v", label, s.Labels)
	return ""
}

func (h *harness) hasButton(chat int64, label string) bool {
	s := h.f.screen(h.t, chat)
	for _, l := range s.Labels {
		if strings.Contains(l, label) {
			return true
		}
	}
	return false
}

// net is the signed net between a and b (>0: a owes b).
func (h *harness) net(a, b string) int64 {
	h.t.Helper()
	n, err := h.b.st.NetBalance(a, b)
	if err != nil {
		h.t.Fatalf("net: %v", err)
	}
	return n
}

// start opens the main menu for a user and returns it.
func (h *harness) start(chat int64) *fmsg {
	h.t.Helper()
	h.say(chat, "/start")
	return h.f.screen(h.t, chat)
}

// seed writes entries directly, bypassing the UI.
func (h *harness) seed(es ...store.Entry) {
	h.t.Helper()
	for _, e := range es {
		if e.CreatedAt.IsZero() {
			e.CreatedAt = h.clock
		}
		if e.CreatedBy == "" {
			e.CreatedBy = e.Creditor
		}
		if _, err := h.b.st.AddEntries([]store.Entry{e}); err != nil {
			h.t.Fatalf("seed: %v", err)
		}
	}
}

func contains(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("text does not contain %q:\n%s", w, text)
		}
	}
}

func notContains(t *testing.T, text string, bad ...string) {
	t.Helper()
	for _, w := range bad {
		if strings.Contains(text, w) {
			t.Errorf("text must not contain %q:\n%s", w, text)
		}
	}
}

func updateOf(m *telegram.Message) telegram.Update { return telegram.Update{Message: m} }

func ctxBG() context.Context { return context.Background() }

// homeTitle is the brand line every main menu starts with.
var homeTitle = title(glyphBrand, nameApp)
