package bot

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/thugbit/hisab-bot/internal/parser"
	"github.com/thugbit/hisab-bot/internal/store"
	"github.com/thugbit/hisab-bot/internal/telegram"
)

// ---- showing screens ----

// show puts the screen the state describes on the chat's message, editing in
// place. A state that no longer describes a screen (a spent draft, a flow that
// vanished) falls back to the main menu instead of showing nothing.
func (b *Bot) show(ctx context.Context, m *store.Member, st *uiState) {
	b.render(ctx, m, st, "", false)
}

// showFresh is show with delete-and-send: the text lifecycle's cards land
// below the user's own message.
func (b *Bot) showFresh(ctx context.Context, m *store.Member, st *uiState) {
	b.render(ctx, m, st, "", true)
}

// reshow puts the current screen back, optionally under a one-line notice.
func (b *Bot) reshow(ctx context.Context, m *store.Member, st *uiState, prefix string) {
	b.render(ctx, m, st, prefix, false)
}

func (b *Bot) render(ctx context.Context, m *store.Member, st *uiState, prefix string, fresh bool) {
	v, ok := b.build(m, st)
	if !ok {
		b.spend(m, st)
		b.dropUsers(ctx, m.ChatID, st, 0)
		st.Screen, st.Arg, st.Flow, st.Err, st.Hint = scHome, "", nil, "", ""
		v, _ = b.build(m, st)
	}
	if prefix != "" {
		v.text = prefix + "\n\n" + v.text
	}
	if fresh {
		b.replace(ctx, m.ChatID, st, v)
	} else {
		b.put(ctx, m.ChatID, st, v)
	}
	if st.Screen == scHome {
		st.Banners = nil // shown once, then gone
	}
}

// toHome ends whatever was going on and shows the main menu: the pending draft
// is spent, the user's own messages deleted, the flow forgotten.
func (b *Bot) toHome(ctx context.Context, m *store.Member, st *uiState, fresh bool) {
	b.spend(m, st)
	b.dropUsers(ctx, m.ChatID, st, 0)
	st.Screen, st.Arg, st.Flow, st.Err, st.Hint = scHome, "", nil, "", ""
	b.render(ctx, m, st, "", fresh)
}

// ---- callbacks ----

// cbCtx makes sure every press is acknowledged exactly once.
type cbCtx struct {
	b    *Bot
	ctx  context.Context
	q    *telegram.CallbackQuery
	done bool
}

func (c *cbCtx) say(text string) {
	if c.done {
		return
	}
	c.done = true
	c.b.answer(c.ctx, c.q, text)
}

// onCallback re-validates every press from scratch (§3). Who pressed comes
// from Telegram's user id, the chat from the message the button sits on, and
// whether the action is still live from the stored state; the callback string
// is only a key into those.
func (b *Bot) onCallback(ctx context.Context, q *telegram.CallbackQuery) {
	cb := &cbCtx{b: b, ctx: ctx, q: q}
	defer cb.say("")

	if q.From == nil || q.Message == nil || q.Message.Chat == nil {
		return
	}
	m, err := b.st.MemberByChatID(q.From.ID)
	if err != nil {
		b.log.Error("callback identity lookup failed", "err", err.Error())
		cb.say("خطای داخلی")
		return
	}
	if m == nil {
		b.log.Info("refused callback from non-member", "user", q.From.ID)
		return
	}
	if q.Message.Chat.ID != m.ChatID {
		b.log.Warn("callback outside the presser's own chat", "member", m.Key)
		return
	}
	b.withState(m, func(st *uiState) { b.handleCallback(ctx, m, st, q, cb) })
}

func (b *Bot) handleCallback(ctx context.Context, m *store.Member, st *uiState, q *telegram.CallbackQuery, cb *cbCtx) {
	// Rule 3: a button on any message but the current one is stale. It never
	// acts: the old message goes away and the current screen is shown again.
	if q.Message.MessageID != st.Msg {
		cb.say("این منو قدیمیه")
		b.del(ctx, m.ChatID, q.Message.MessageID)
		b.reshow(ctx, m, st, "")
		return
	}

	// A row from before screens had ids (or lost state): whatever this message
	// shows, its buttons are not trusted. The main menu takes its place.
	if st.Screen == "" {
		cb.say("این منو قدیمیه")
		b.toHome(ctx, m, st, false)
		return
	}

	cmd, args, ok := splitCallback(q.Data)
	if !ok {
		b.log.Warn("malformed callback", "member", m.Key)
		cb.say("⛔️ نامعتبر")
		return
	}
	b.touch(st)
	if cmd != "undo" {
		st.Undo = nil // the next action of any kind closes the undo window
	}

	switch cmd {
	case "nav":
		b.onNav(ctx, m, st, args, cb)
	case "ok":
		b.onOK(ctx, m, st, args[0], cb)
	case "no":
		b.onNo(ctx, m, st, args[0], cb)
	case "op":
		idx, _ := strconv.Atoi(args[1])
		b.onOption(ctx, m, st, args[0], idx, cb)
	case "fl":
		b.onFlow(ctx, m, st, args, cb)
	case "undo":
		b.onUndo(ctx, m, st, args[0], cb)
	}
}

// callbackArity is the allowed number of arguments per command.
var callbackArity = map[string][2]int{
	"nav":  {1, 2},
	"ok":   {1, 1},
	"no":   {1, 1},
	"op":   {2, 2},
	"fl":   {1, 2},
	"undo": {1, 1},
}

// splitCallback parses "cmd:arg[:arg]". Anything outside the known command
// set, with the wrong arity, empty parts or too long is rejected, never
// guessed at.
func splitCallback(data string) (cmd string, args []string, ok bool) {
	if data == "" || len(data) > 64 {
		return "", nil, false
	}
	parts := strings.Split(data, ":")
	cmd, args = parts[0], parts[1:]
	arity, known := callbackArity[cmd]
	if !known || len(args) < arity[0] || len(args) > arity[1] {
		return "", nil, false
	}
	for _, a := range args {
		if a == "" {
			return "", nil, false
		}
	}
	if cmd == "op" {
		n, err := strconv.Atoi(args[1])
		if err != nil || n < 0 || n > 15 {
			return "", nil, false
		}
	}
	return cmd, args, true
}

// ---- navigation ----

func (b *Bot) onNav(ctx context.Context, m *store.Member, st *uiState, args []string, cb *cbCtx) {
	screen, arg := args[0], ""
	if len(args) > 1 {
		arg = args[1]
	}
	def, known := screenDefs[screen]
	if !known || def.noNav {
		cb.say("⛔️ نامعتبر")
		return
	}
	switch def.arg {
	case argNone:
		if arg != "" {
			cb.say("⛔️ نامعتبر")
			return
		}
	case argMember:
		// The pair is (presser, arg): it must be somebody else, and a member.
		if !b.isOther(m.Key, arg) {
			b.log.Warn("nav with a bad member", "member", m.Key, "screen", screen)
			cb.say("⛔️ نامعتبر")
			return
		}
	case argOptMember:
		if arg != "" && !b.isOther(m.Key, arg) {
			b.log.Warn("nav with a bad member", "member", m.Key, "screen", screen)
			cb.say("⛔️ نامعتبر")
			return
		}
	}

	// The flow screens only make sense with a flow behind them.
	switch screen {
	case scAddWho:
		if st.Flow == nil || st.Flow.Type == "" {
			cb.say("⛔️ نامعتبر")
			return
		}
	case scAddAmount:
		if !b.flowHasParty(m, st.Flow) {
			cb.say("⛔️ نامعتبر")
			return
		}
	case scAddReason:
		if st.Flow == nil || st.Flow.Amount <= 0 {
			cb.say("⛔️ نامعتبر")
			return
		}
	}

	// Leaving a screen retires its card and the user's text that went with it.
	b.spend(m, st)
	b.dropUsers(ctx, m.ChatID, st, 0)
	st.Err, st.Hint = "", ""
	if !strings.HasPrefix(screen, "add.") {
		st.Flow = nil
	}

	if screen == scBalSettle {
		n, err := b.st.NetBalance(m.Key, arg)
		if err != nil {
			cb.say("خطای داخلی")
			return
		}
		if n == 0 {
			cb.say("حسابی بین شما باز نیست ✅")
			screen, arg = scBal, ""
		} else {
			id, err := b.putDraft(m.Key, m.ChatID, payload{Kind: kindSettle, Settle: map[string]int64{arg: n}})
			if err != nil {
				b.log.Error("draft failed", "err", err.Error())
				cb.say("خطای داخلی")
				return
			}
			st.Pending = id
		}
	}
	st.Screen, st.Arg = screen, arg
	b.show(ctx, m, st)
}

// ---- confirm / cancel ----

// expired is what a press on a spent, expired or vanished card gets (§5 rule 8).
func (b *Bot) expired(ctx context.Context, m *store.Member, st *uiState, cb *cbCtx) {
	cb.say("این مورد منقضی شده")
	b.toHome(ctx, m, st, false)
}

// ownCard validates the draft behind a card button: it must be the member's,
// live, and the very card on screen. It reports whether to carry on; the
// refusal (and its UX) has already happened when it returns false.
func (b *Bot) ownCard(ctx context.Context, m *store.Member, st *uiState, id string, cb *cbCtx) (*payload, bool) {
	_, p, f := b.liveDraft(m, id)
	switch f {
	case draftForeign:
		cb.say("⛔️ نامعتبر")
		return nil, false
	case draftGone:
		b.expired(ctx, m, st, cb)
		return nil, false
	}
	if id != st.Pending {
		// A draft of mine, but not the card in front of me: never act on it.
		cb.say("⛔️ نامعتبر")
		return nil, false
	}
	return p, true
}

func (b *Bot) onOK(ctx context.Context, m *store.Member, st *uiState, id string, cb *cbCtx) {
	p, ok := b.ownCard(ctx, m, st, id, cb)
	if !ok {
		return
	}
	if p.Kind != kindAdd && p.Kind != kindSettle {
		cb.say("⛔️ نامعتبر")
		return
	}
	// The idempotency gate: only the first press of «✅ تایید» gets the draft.
	d, err := b.st.ConsumeDraft(id, m.Key)
	if err != nil {
		b.log.Error("draft consume failed", "err", err.Error())
		cb.say("خطای داخلی")
		return
	}
	if d == nil {
		b.expired(ctx, m, st, cb)
		return
	}
	st.Pending = ""
	if p.Kind == kindAdd {
		b.commitAdd(ctx, m, st, p, cb)
	} else {
		b.commitSettle(ctx, m, st, p, cb)
	}
}

func (b *Bot) onNo(ctx context.Context, m *store.Member, st *uiState, id string, cb *cbCtx) {
	if _, ok := b.ownCard(ctx, m, st, id, cb); !ok {
		return
	}
	cb.say("لغو شد")
	b.toHome(ctx, m, st, true)
}

// ---- clarification options ----

func (b *Bot) onOption(ctx context.Context, m *store.Member, st *uiState, id string, idx int, cb *cbCtx) {
	p, ok := b.ownCard(ctx, m, st, id, cb)
	if !ok {
		return
	}
	if p.Kind != kindClar || p.Clar == nil {
		cb.say("⛔️ نامعتبر")
		return
	}
	next, note, err := b.resolveOption(m, p.Clar, idx)
	if err != nil {
		b.log.Warn("clarification option rejected", "member", m.Key, "err", err.Error())
		cb.say("⛔️ نامعتبر")
		return
	}
	if d, err := b.st.ConsumeDraft(id, m.Key); err != nil || d == nil {
		cb.say("قبلاً استفاده شده")
		return
	}
	st.Pending = ""
	if next == nil {
		// e.g. the pair was settled in the meantime
		st.Screen, st.Hint = scNote, note
		b.show(ctx, m, st)
		return
	}
	nid, err := b.putDraft(m.Key, m.ChatID, *next)
	if err != nil {
		b.log.Error("draft failed", "err", err.Error())
		cb.say("خطای داخلی")
		b.toHome(ctx, m, st, false)
		return
	}
	st.Pending = nid
	st.Screen = scConf
	if next.Kind == kindClar {
		st.Screen = scClar
	}
	b.show(ctx, m, st) // the clarification card becomes the confirmation card in place
}

var errBadOption = errors.New("option out of range")

// resolveOption turns the picked option into the next draft: a confirmation
// card (add or settle) or, after the small-toman scale, the direction question.
// A nil draft with a note means "nothing to do any more".
func (b *Bot) resolveOption(m *store.Member, c *clarData, idx int) (*payload, string, error) {
	me := m.Key
	for _, k := range c.Keys {
		if !b.isOther(me, k) {
			return nil, "", fmt.Errorf("bad member %q", k)
		}
	}
	name := func(k string) string { return b.displayName(k) }

	switch c.Case {
	case parser.CaseSettleNoMember:
		if idx >= len(c.Keys) {
			return nil, "", errBadOption
		}
		nets := b.openNets(me, []string{c.Keys[idx]})
		if len(nets) == 0 {
			return nil, "حسابی بین شما باز نیست ✅", nil
		}
		return &payload{Kind: kindSettle, Settle: nets}, "", nil

	case parser.CaseSmallToman:
		if len(c.Keys) != 1 || idx > 1 || c.Small <= 0 {
			return nil, "", errBadOption
		}
		amt := c.Small * 1000
		if idx == 1 {
			amt = c.Small * 1_000_000
		}
		if amt <= 0 || amt > b.maxAmount() {
			return nil, "", errBadOption
		}
		if c.Dir != parser.ClarDirUnknown {
			// The sentence already said who owes whom: straight to the card.
			reason := orReason(c.Reason)
			l := plLine{D: c.Keys[0], C: me, A: amt, R: reason}
			if c.Dir == parser.ClarDirIOweThem {
				l.D, l.C = me, c.Keys[0]
			}
			return b.checked(me, payload{Kind: kindAdd, Lines: []plLine{l},
				Groups: []cardGroup{{Reason: reason, Total: amt, Idx: []int{0}}}})
		}
		return &payload{Kind: kindClar, Clar: &clarData{
			Case: parser.CaseAmbiguousMember, Keys: c.Keys, Amount: amt, Reason: c.Reason}}, "", nil

	case parser.CaseAmbiguousMember:
		if len(c.Keys) != 1 || c.Amount <= 0 || idx > 2 {
			return nil, "", errBadOption
		}
		x := c.Keys[0]
		reason := orReason(c.Reason)
		var p payload
		switch idx {
		case 0:
			p.Lines = []plLine{{D: x, C: me, A: c.Amount, R: reason}}
			p.Groups = []cardGroup{{Reason: reason, Total: c.Amount, Idx: []int{0}}}
		case 1:
			share := ceilShare(c.Amount, 2)
			p.Lines = []plLine{{D: x, C: me, A: share, R: reason}}
			p.Groups = []cardGroup{{Spend: true, Reason: reason, Total: c.Amount,
				Names: []string{"تو", name(x)}, Share: share, Idx: []int{0}}}
		case 2:
			p.Lines = []plLine{{D: me, C: x, A: c.Amount, R: reason}}
			p.Groups = []cardGroup{{Reason: reason, Total: c.Amount, Idx: []int{0}}}
		}
		p.Kind = kindAdd
		return b.checked(me, p)

	case parser.CaseSplitAmongList:
		if len(c.Keys) < 2 || c.Amount <= 0 || idx > 1 {
			return nil, "", errBadOption
		}
		reason := orReason(c.Reason)
		// «هر نفر N»: everybody listed owes N. «N بین‌شون تقسیم»: N is the total.
		each := c.Amount
		if idx == 1 {
			each = ceilShare(c.Amount, len(c.Keys))
		}
		g := cardGroup{Reason: reason, Share: each, PerPerson: idx == 0, Total: each * int64(len(c.Keys))}
		if idx == 1 {
			g.Total = c.Amount
		}
		p := payload{Kind: kindAdd}
		for i, k := range c.Keys {
			l := plLine{D: k, C: me, A: each, R: reason}
			if c.IOwe {
				l.D, l.C = me, k
			}
			p.Lines = append(p.Lines, l)
			g.Idx = append(g.Idx, i)
			g.Names = append(g.Names, name(k))
		}
		p.Groups = []cardGroup{g}
		return b.checked(me, p)
	}
	return nil, "", errBadOption
}

// checked validates every line of a built payload before it becomes a card.
func (b *Bot) checked(me string, p payload) (*payload, string, error) {
	if err := b.checkLines(p.Lines, me); err != nil {
		return nil, "", err
	}
	return &p, "", nil
}
