package bot

import (
	"context"
	"strconv"
	"strings"

	"github.com/thugbit/hisab-bot/internal/money"
	"github.com/thugbit/hisab-bot/internal/parser"
	"github.com/thugbit/hisab-bot/internal/store"
	"github.com/thugbit/hisab-bot/internal/telegram"
)

// onCallback re-validates every press from scratch (§4.2).
//
// Three things are never taken from the callback data: who pressed (that is
// MemberByChatID(q.From.ID)), which chat it belongs to (that is
// q.Message.Chat.ID), and whether the action is still live (that is the
// store row). The callback string is only a key into the store.
func (b *Bot) onCallback(ctx context.Context, q *telegram.CallbackQuery) {
	if q == nil || q.From == nil {
		return
	}
	presser, err := b.st.MemberByChatID(q.From.ID)
	if err != nil {
		b.log.Error("callback identity lookup failed", "err", err.Error())
		b.answer(ctx, q, "خطای داخلی")
		return
	}
	if presser == nil {
		b.log.Info("refused callback from non-member", "user", q.From.ID)
		b.answer(ctx, q, "⛔️ دسترسی نداری")
		return
	}
	if q.Message == nil || q.Message.Chat == nil || q.Message.Chat.ID != presser.ChatID {
		b.log.Warn("callback outside the presser's own chat", "user", q.From.ID)
		b.answer(ctx, q, "⛔️ این دکمه برای این چت نیست")
		return
	}
	chatID := presser.ChatID

	cmd, arg, opt, ok := splitCallback(q.Data)
	if !ok {
		b.log.Warn("malformed callback", "member", presser.Key)
		b.answer(ctx, q, "⛔️ نامعتبر")
		return
	}

	switch cmd {
	case "nav":
		b.answer(ctx, q, "")
		b.onNav(ctx, presser, chatID, arg)
	case "conf":
		b.onConfirm(ctx, presser, chatID, arg, q)
	case "cncl":
		b.onCancel(ctx, presser, chatID, arg, q)
	case "op":
		b.onOption(ctx, presser, chatID, arg, opt, q)
	case "set":
		b.answer(ctx, q, "")
		b.onSettleAsk(ctx, presser, chatID, arg)
	case "setdo":
		b.answer(ctx, q, "")
		b.onSettleDo(ctx, presser, chatID, arg)
	default:
		b.answer(ctx, q, "⛔️ نامعتبر")
	}
}

var callbackCmds = map[string]bool{
	"nav": true, "conf": true, "cncl": true, "op": true, "set": true, "setdo": true,
}

// splitCallback parses "cmd:arg[:opt]". Anything outside the known command
// set, or with the wrong arity, is rejected rather than guessed at.
func splitCallback(data string) (cmd, arg string, opt int, ok bool) {
	if data == "" || len(data) > 64 {
		return "", "", 0, false
	}
	parts := strings.Split(data, ":")
	cmd = parts[0]
	if !callbackCmds[cmd] {
		return "", "", 0, false
	}
	want := 2
	if cmd == "op" {
		want = 3
	}
	if len(parts) != want || parts[1] == "" {
		return "", "", 0, false
	}
	arg = parts[1]
	if cmd == "op" {
		n, err := strconv.Atoi(parts[2])
		if err != nil || n < 0 || n > 15 {
			return "", "", 0, false
		}
		opt = n
	}
	return cmd, arg, opt, true
}

// takeDraft loads a draft, re-checks owner, chat, expiry and single-use, and
// marks it consumed. Every failure answers the callback and returns false, so
// a caller can never act on a draft it was not entitled to.
func (b *Bot) takeDraft(ctx context.Context, presser *store.Member, chatID int64, id string, q *telegram.CallbackQuery) (*store.Draft, bool) {
	raw, err := b.st.GetDraft(id)
	if err != nil {
		b.log.Error("draft read failed", "err", err.Error())
		b.answer(ctx, q, "خطای داخلی")
		return nil, false
	}
	if raw == nil {
		b.answer(ctx, q, "این کارت دیگه معتبر نیست")
		return nil, false
	}
	if raw.Owner != presser.Key || raw.ChatID != chatID {
		b.log.Warn("draft ownership check failed", "presser", presser.Key, "owner", raw.Owner)
		b.answer(ctx, q, "⛔️ فقط خودِ ثبت‌کننده می‌تونه این کار رو بکنه")
		return nil, false
	}
	if raw.ConsumedAt != nil {
		b.answer(ctx, q, "قبلاً استفاده شده")
		return nil, false
	}
	if !b.now().Before(raw.ExpiresAt) {
		_, _ = b.st.ConsumeDraft(id, presser.Key)
		b.answer(ctx, q, "این کارت منقضی شده")
		return nil, false
	}
	d, err := b.st.ConsumeDraft(id, presser.Key)
	if err != nil {
		b.log.Error("draft consume failed", "err", err.Error())
		b.answer(ctx, q, "خطای داخلی")
		return nil, false
	}
	if d == nil {
		b.answer(ctx, q, "قبلاً استفاده شده")
		return nil, false
	}
	return d, true
}

// ---- navigation ----

func (b *Bot) onNav(ctx context.Context, presser *store.Member, chatID int64, screen string) {
	st := b.uiLoad(chatID)
	st.Pending, st.Flow, st.Payload = "", "", ""

	switch screen {
	case "bal":
		t, err := b.balanceText(presser.Key)
		if err == nil {
			b.renderSt(ctx, chatID, presser.Key, st, t, backKeyboard())
			return
		}
	case "hist":
		t, err := b.historyText(presser.Key)
		if err == nil {
			b.renderSt(ctx, chatID, presser.Key, st, t, backKeyboard())
			return
		}
	case "cards":
		b.renderSt(ctx, chatID, presser.Key, st, b.cardsText(), backKeyboard())
		return
	case "help":
		b.renderSt(ctx, chatID, presser.Key, st, b.helpText(), backKeyboard())
		return
	case "settle":
		t, err := b.settleListText(presser.Key)
		if err == nil {
			b.renderSt(ctx, chatID, presser.Key, st, t, b.settleKeyboard(presser.Key))
			return
		}
	}
	if screen == "home" {
		b.renderSt(ctx, chatID, presser.Key, st, b.homeText(presser.Key), homeKeyboard())
		return
	}
	b.log.Warn("nav render failed", "screen", screen)
	b.renderSt(ctx, chatID, presser.Key, st, "خطای داخلی؛ دوباره تلاش کن.", homeKeyboard())
}

// settleKeyboard lists a «تسویه کردم» button per outstanding pair — always
// my own pairs, because PairBalances is scoped by construction.
func (b *Bot) settleKeyboard(me string) [][]telegram.InlineKeyboardButton {
	var kb [][]telegram.InlineKeyboardButton
	bs, err := b.st.PairBalances(me)
	if err == nil {
		for _, p := range bs {
			other := p.Creditor
			if p.Debtor != me {
				other = p.Debtor
			}
			kb = append(kb, []telegram.InlineKeyboardButton{
				{Text: "✅ تسویه با " + b.displayName(other), CallbackData: "set:" + other},
			})
		}
	}
	kb = append(kb, []telegram.InlineKeyboardButton{{Text: "⬅️ بازگشت", CallbackData: "nav:home"}})
	return kb
}

// ---- confirmation ----

func (b *Bot) onConfirm(ctx context.Context, presser *store.Member, chatID int64, id string, q *telegram.CallbackQuery) {
	d, ok := b.takeDraft(ctx, presser, chatID, id, q)
	if !ok {
		return
	}
	p, err := decodePayload(d.Payload)
	if err != nil {
		b.log.Error("bad payload", "err", err.Error())
		b.answer(ctx, q, "⛔️ نامعتبر")
		return
	}

	switch p.Kind {
	case kindAdd:
		b.commitAdd(ctx, presser, chatID, p, q)
	case kindSettle:
		b.commitSettle(ctx, presser, chatID, p, q)
	default:
		b.answer(ctx, q, "⛔️ نامعتبر")
	}
}

// commitAdd writes the batch in one transaction, then tells the counterparties.
func (b *Bot) commitAdd(ctx context.Context, presser *store.Member, chatID int64, p *payload, q *telegram.CallbackQuery) {
	if len(p.Lines) == 0 {
		b.answer(ctx, q, "⛔️ نامعتبر")
		return
	}
	entries := make([]store.Entry, 0, len(p.Lines))
	for _, l := range p.Lines {
		// Re-check after the round trip through storage: the member table or
		// the limits may have changed since the card was minted.
		if err := b.checkLine(l.D, l.C, l.A, presser.Key); err != nil {
			b.log.Warn("stored line rejected", "member", presser.Key, "err", err.Error())
			b.answer(ctx, q, "⛔️ این حساب قابل ثبت نیست")
			b.fail(ctx, chatID, presser.Key, "⛔️ کارت نامعتبر شد؛ دوباره بنویس.")
			return
		}
		entries = append(entries, store.Entry{
			Debtor:    l.D,
			Creditor:  l.C,
			Amount:    l.A,
			Reason:    l.R,
			CreatedBy: presser.Key,
			CreatedAt: b.now(),
		})
	}
	gid, err := b.st.AddEntries(entries)
	if err != nil {
		b.log.Error("add entries failed", "err", err.Error())
		b.answer(ctx, q, "خطای داخلی")
		b.fail(ctx, chatID, presser.Key, "⛔️ ثبت نشد؛ دوباره تلاش کن.")
		return
	}
	b.answer(ctx, q, "✅ ثبت شد")

	st := b.uiLoad(chatID)
	st.Pending = ""
	b.renderSt(ctx, chatID, presser.Key, st, b.doneAddText(presser.Key, entries), homeKeyboard())
	b.notifyEntries(ctx, presser.Key, gid, entries)
}

func (b *Bot) commitSettle(ctx context.Context, presser *store.Member, chatID int64, p *payload, q *telegram.CallbackQuery) {
	keys := p.Settle
	if p.SettleAll {
		keys = nil
	}
	keys = b.outstanding(presser.Key, keys)
	if len(keys) == 0 {
		b.answer(ctx, q, "✅ حسابی باز نیست")
		b.renderHome(ctx, chatID, presser.Key)
		return
	}

	paid := map[string]int64{}
	var total int64
	var settled []string
	for _, k := range keys {
		n, err := b.st.Settle(presser.Key, k, b.now())
		if err != nil {
			b.log.Error("settle failed", "pair", k, "err", err.Error())
			continue
		}
		total += n
		if n > 0 {
			settled = append(settled, k)
			paid[k] = n
		}
	}
	if len(settled) == 0 {
		b.answer(ctx, q, "✅ حسابی باز نیست")
		b.renderHome(ctx, chatID, presser.Key)
		return
	}
	b.answer(ctx, q, "✅ تسویه شد")

	st := b.uiLoad(chatID)
	st.Pending = ""
	var text string
	if len(settled) == 1 {
		text = "✅ " + money.Toman(total) + " تسویه شد؛ حساب تو و " +
			b.displayName(settled[0]) + " صفر شد.\n\n"
	} else {
		text = "✅ کل " + money.Toman(total) + " تسویه شد؛ همه حساب‌ها صفر شدند.\n\n"
	}
	text += "در تاریخچه با عنوان «تسویه» ثبت شد."
	b.renderSt(ctx, chatID, presser.Key, st, text, homeKeyboard())
	b.notifySettle(ctx, presser.Key, paid)
}

func (b *Bot) onCancel(ctx context.Context, presser *store.Member, chatID int64, id string, q *telegram.CallbackQuery) {
	raw, err := b.st.GetDraft(id)
	if err != nil {
		b.answer(ctx, q, "خطای داخلی")
		return
	}
	if raw == nil {
		b.answer(ctx, q, "این کارت دیگه معتبر نیست")
		return
	}
	if raw.Owner != presser.Key || raw.ChatID != chatID {
		b.log.Warn("cancel ownership check failed", "presser", presser.Key, "owner", raw.Owner)
		b.answer(ctx, q, "⛔️ دسترسی نداری")
		return
	}
	if _, err := b.st.ConsumeDraft(id, presser.Key); err != nil {
		b.answer(ctx, q, "خطای داخلی")
		return
	}
	b.answer(ctx, q, "لغو شد")
	b.renderHome(ctx, chatID, presser.Key)
}

// ---- clarification options ----

func (b *Bot) onOption(ctx context.Context, presser *store.Member, chatID int64, id string, idx int, q *telegram.CallbackQuery) {
	d, ok := b.takeDraft(ctx, presser, chatID, id, q)
	if !ok {
		return
	}
	p, err := decodePayload(d.Payload)
	if err != nil {
		b.log.Error("bad payload", "err", err.Error())
		b.answer(ctx, q, "⛔️ نامعتبر")
		return
	}

	switch p.Kind {
	case kindClarDir:
		b.optionDir(ctx, presser, chatID, p, idx, q)
	case kindClarSplit:
		b.optionSplit(ctx, presser, chatID, p, idx, q)
	case kindClarSmall:
		b.optionSmall(ctx, presser, chatID, p, idx, q)
	case kindClarWho:
		if idx < 0 || idx >= len(p.ClarKeys) {
			b.answer(ctx, q, "⛔️ نامعتبر")
			return
		}
		other := p.ClarKeys[idx]
		if b.memberByKey(other) == nil || other == presser.Key {
			b.answer(ctx, q, "⛔️ نامعتبر")
			return
		}
		b.answer(ctx, q, "")
		b.renderSettleConfirm(ctx, presser.Key, chatID, []string{other})
	default:
		b.answer(ctx, q, "⛔️ نامعتبر")
	}
}

// optionDir handles the three §8.8 case-1 buttons.
func (b *Bot) optionDir(ctx context.Context, presser *store.Member, chatID int64, p *payload, idx int, q *telegram.CallbackQuery) {
	if p.ClarAmt <= 0 || b.memberByKey(p.ClarKey) == nil || p.ClarKey == presser.Key {
		b.answer(ctx, q, "⛔️ نامعتبر")
		return
	}
	var lines []plLine
	switch idx {
	case 0:
		lines = []plLine{{D: p.ClarKey, C: presser.Key, A: p.ClarAmt, R: p.ClarReason}}
	case 1:
		share := ceilShare(p.ClarAmt, 2)
		lines = []plLine{{D: p.ClarKey, C: presser.Key, A: share, R: p.ClarReason}}
	case 2:
		lines = []plLine{{D: presser.Key, C: p.ClarKey, A: p.ClarAmt, R: p.ClarReason}}
	default:
		b.answer(ctx, q, "⛔️ نامعتبر")
		return
	}
	b.offerAdd(ctx, presser, chatID, lines, clarifyRes(p, lines, 0, false), q)
}

// optionSplit handles «هر نفر X» versus «بین‌شون تقسیم».
func (b *Bot) optionSplit(ctx context.Context, presser *store.Member, chatID int64, p *payload, idx int, q *telegram.CallbackQuery) {
	if p.ClarAmt <= 0 || len(p.ClarKeys) == 0 || idx < 0 || idx > 1 {
		b.answer(ctx, q, "⛔️ نامعتبر")
		return
	}
	amounts := make([]int64, len(p.ClarKeys))
	if idx == 0 {
		for i := range amounts {
			amounts[i] = p.ClarAmt
		}
	} else {
		amounts = ceilSplit(p.ClarAmt, len(p.ClarKeys))
	}

	lines := make([]plLine, 0, len(p.ClarKeys))
	for i, k := range p.ClarKeys {
		if b.memberByKey(k) == nil || k == presser.Key {
			b.answer(ctx, q, "⛔️ نامعتبر")
			return
		}
		l := plLine{A: amounts[i], R: p.ClarReason}
		if p.ClarIOwe {
			l.D, l.C = presser.Key, k
		} else {
			l.D, l.C = k, presser.Key
		}
		lines = append(lines, l)
	}
	share := int64(0)
	perPerson := false
	if idx == 0 {
		share, perPerson = p.ClarAmt, true
	}
	b.offerAdd(ctx, presser, chatID, lines, clarifyRes(p, lines, share, perPerson), q)
}

// optionSmall picks the scale of a «۲ تومن» amount and hands over to the
// ordinary direction card.
func (b *Bot) optionSmall(ctx context.Context, presser *store.Member, chatID int64, p *payload, idx int, q *telegram.CallbackQuery) {
	if p.ClarSmall <= 0 || b.memberByKey(p.ClarKey) == nil || p.ClarKey == presser.Key {
		b.answer(ctx, q, "⛔️ نامعتبر")
		return
	}
	var amt int64
	switch idx {
	case 0:
		amt = p.ClarSmall * b.mult()
	case 1:
		amt = p.ClarSmall
	default:
		b.answer(ctx, q, "⛔️ نامعتبر")
		return
	}
	if amt <= 0 || amt > b.maxAmount() {
		b.answer(ctx, q, "مبلغ نامعتبره")
		b.fail(ctx, chatID, presser.Key, "⛔️ مبلغ خارج از محدوده است.")
		return
	}

	opts := dirOptions(b.displayName(p.ClarKey), amt)
	st := b.uiLoad(chatID)
	st.Pending, st.Flow, st.Payload = "", "", ""
	id, err := b.putDraft(presser.Key, chatID, payload{
		Kind: kindClarDir, ClarKey: p.ClarKey, ClarAmt: amt,
		ClarReason: p.ClarReason, Opts: opts,
	})
	if err != nil {
		b.log.Error("draft failed", "err", err.Error())
		b.answer(ctx, q, "خطای داخلی")
		return
	}
	st.Pending = id
	b.answer(ctx, q, "")
	b.renderSt(ctx, chatID, presser.Key, st, "🤔 کی به کی بدهکاره؟", optionsKeyboard(id, opts))
}

// offerAdd turns clarified lines into the normal confirmation card.
func (b *Bot) offerAdd(ctx context.Context, presser *store.Member, chatID int64, lines []plLine, res parser.Result, q *telegram.CallbackQuery) {
	for _, l := range lines {
		if err := b.checkLine(l.D, l.C, l.A, presser.Key); err != nil {
			b.log.Warn("clarified line rejected", "member", presser.Key, "err", err.Error())
			b.answer(ctx, q, "⛔️ این حساب قابل ثبت نیست")
			b.fail(ctx, chatID, presser.Key, "⛔️ این حساب قابل ثبت نیست؛ دوباره بنویس.")
			return
		}
	}
	st := b.uiLoad(chatID)
	st.Pending, st.Flow, st.Payload = "", "", ""
	id, err := b.putDraft(presser.Key, chatID, payload{Kind: kindAdd, Lines: lines})
	if err != nil {
		b.log.Error("draft failed", "err", err.Error())
		b.answer(ctx, q, "خطای داخلی")
		return
	}
	st.Pending = id
	b.answer(ctx, q, "")
	b.renderSt(ctx, chatID, presser.Key, st, b.confirmText(res, presser.Key), confirmKeyboard(id))
}

// ---- settle buttons ----

func (b *Bot) onSettleAsk(ctx context.Context, presser *store.Member, chatID int64, other string) {
	if b.memberByKey(other) == nil || other == presser.Key {
		b.fail(ctx, chatID, presser.Key, "⛔️ جفت نامعتبر است.")
		return
	}
	keys := b.outstanding(presser.Key, []string{other})
	if len(keys) == 0 {
		b.render(ctx, chatID, presser.Key, "✅ حسابی باز نیست.", homeKeyboard())
		return
	}
	b.renderSettleConfirm(ctx, presser.Key, chatID, keys)
}

func (b *Bot) onSettleDo(ctx context.Context, presser *store.Member, chatID int64, target string) {
	var keys []string
	if target != "all" {
		keys = []string{target}
	}
	b.commitSettle(ctx, presser, chatID, &payload{Settle: keys, SettleAll: target == "all"}, nil)
}
