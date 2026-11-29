package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/thugbit/hisab-bot/internal/money"
	"github.com/thugbit/hisab-bot/internal/parser"
	"github.com/thugbit/hisab-bot/internal/store"
	"github.com/thugbit/hisab-bot/internal/telegram"
)

// onMessage handles one incoming private message: identity first (from the
// Telegram user id, never from the text), then quota, then the parser.
func (b *Bot) onMessage(ctx context.Context, m *telegram.Message) {
	if m == nil || m.Chat == nil || m.From == nil {
		return
	}
	chatID := m.Chat.ID
	if m.Chat.Type != "private" {
		// The whitelist is a set of private chats; a group would put every
		// balance in front of everyone.
		_, _ = b.tc.SendMessage(ctx, chatID, "⛔️ فقط در چت خصوصی.", nil)
		return
	}

	member, err := b.st.MemberByChatID(m.From.ID)
	if err != nil {
		b.log.Error("member lookup failed", "chat", chatID, "err", err.Error())
		return
	}
	if member == nil {
		b.log.Info("refused non-member", "chat", chatID, "user", m.From.ID)
		_, _ = b.tc.SendMessage(ctx, chatID, "⛔️ دسترسی نداری.", nil)
		return
	}

	if !b.rl.allow(chatID, b.now()) {
		if b.rl.shouldWarn(chatID, b.now()) {
			_, _ = b.tc.SendMessage(ctx, chatID, "⏳ کمی آروم‌تر؛ چند لحظه صبر کن.", nil)
		}
		return
	}

	text := strings.TrimSpace(m.Text)
	if text == "" {
		return
	}

	// Full text only ever reaches the log at debug level: no card numbers,
	// no token, and info-level logs carry length only.
	b.log.Debug("message", "chat", chatID, "member", member.Key, "text", text)
	b.log.Info("message", "chat", chatID, "member", member.Key, "runes", len([]rune(text)))

	if strings.HasPrefix(text, "/") {
		b.onCommand(ctx, member, chatID, text)
		return
	}
	_ = b.tc.SendChatAction(ctx, chatID, "typing")

	st := b.uiLoad(chatID)
	if st.Flow == flowWho {
		if key, ok := b.resolveName(text); ok {
			b.answerWho(ctx, member, chatID, st, key)
			return
		}
		// Not a name: drop the parked question and parse normally so the
		// user is never stuck behind a prompt they did not want.
		st.Flow, st.Payload = "", ""
		b.uiSave(chatID, member.Key, st)
	}
	b.handleText(ctx, member, chatID, text, st)
}

// resolveName maps free text onto a member key, trying the whole string and
// then each word. Returns ok=false for anything that is not clearly a name.
func (b *Bot) resolveName(text string) (string, bool) {
	mem := b.members()
	if i := mem.Resolve(text); i >= 0 {
		return mem.Get(i).Key, true
	}
	for _, w := range strings.Fields(text) {
		if i := mem.Resolve(w); i >= 0 {
			return mem.Get(i).Key, true
		}
	}
	return "", false
}

// answerWho closes the parked «مال کیه؟» flow by turning the named member
// into the ordinary direction card.
func (b *Bot) answerWho(ctx context.Context, member *store.Member, chatID int64, st uiState, key string) {
	var p struct {
		Amt int64  `json:"amt"`
		R   string `json:"r"`
	}
	_ = json.Unmarshal([]byte(st.Payload), &p)
	if p.Amt <= 0 {
		st.Flow, st.Payload = "", ""
		b.uiSave(chatID, member.Key, st)
		b.render(ctx, chatID, member.Key, unintelligibleHint, homeKeyboard())
		return
	}
	if key == member.Key {
		st.Flow, st.Payload = "", ""
		b.uiSave(chatID, member.Key, st)
		b.render(ctx, chatID, member.Key, "⛔️ حساب با خودت نمیشه ثبت کرد.", homeKeyboard())
		return
	}

	opts := dirOptions(b.displayName(key), p.Amt)
	st, id, ok := b.beginDraft(ctx, member.Key, chatID, st, payload{
		Kind: kindClarDir, ClarKey: key, ClarAmt: p.Amt, ClarReason: p.R, Opts: opts,
	})
	if !ok {
		return
	}
	b.renderSt(ctx, chatID, member.Key, st, "🤔 کی به کی بدهکاره؟", optionsKeyboard(id, opts))
}

// handleText runs the parser and turns its result into a screen.
func (b *Bot) handleText(ctx context.Context, member *store.Member, chatID int64, text string, st uiState) {
	res := parser.Parse(text, member.Key, b.members(), b.cfg.Parser)
	switch res.Status {
	case parser.Unintelligible:
		b.render(ctx, chatID, member.Key,
			res.Hint+"\n\nاز منو انتخاب کن:", homeKeyboard())
	case parser.Understood:
		if res.Intent == parser.IntentSettle {
			b.startSettleFromResult(ctx, res, member.Key, chatID, st)
			return
		}
		b.startAdd(ctx, res, member.Key, chatID, st)
	case parser.Clarify:
		b.startClarify(ctx, res, member.Key, chatID, st)
	}
}

// startAdd validates, mints the confirmation draft and shows the §8.10 card.
func (b *Bot) startAdd(ctx context.Context, res parser.Result, creator string, chatID int64, st uiState) {
	lines, err := b.linesOf(res, creator)
	if err != nil {
		b.log.Warn("rejected parsed lines", "member", creator, "err", err.Error())
		b.fail(ctx, chatID, creator, "⛔️ این حساب قابل ثبت نیست؛ دوباره بنویس.")
		return
	}
	st, id, ok := b.beginDraft(ctx, creator, chatID, st, payload{Kind: kindAdd, Lines: lines})
	if !ok {
		return
	}
	b.renderSt(ctx, chatID, creator, st, b.confirmText(res, creator), confirmKeyboard(id))
}

// startSettleFromResult turns «تسویه با عرفان» (or «تسویه با همه») into the
// confirmation screen, keeping only pairs the sender actually has.
func (b *Bot) startSettleFromResult(ctx context.Context, res parser.Result, me string, chatID int64, st uiState) {
	want := res.Settle
	if res.SettleAll {
		want = nil
		bs, err := b.st.PairBalances(me)
		if err != nil {
			b.log.Error("pairs failed", "err", err.Error())
			b.fail(ctx, chatID, me, "خطای داخلی؛ دوباره بنویس")
			return
		}
		for _, p := range bs {
			if p.Debtor == me {
				want = append(want, p.Creditor)
			} else {
				want = append(want, p.Debtor)
			}
		}
	}
	keys := b.outstanding(me, want)
	if len(keys) == 0 {
		b.render(ctx, chatID, me, "✅ حسابی باز نیست.", homeKeyboard())
		return
	}
	_ = st
	b.renderSettleConfirm(ctx, me, chatID, keys)
}

// outstanding filters down to pairs that really have a non-zero net, dropping
// names that are not members at all (fail closed, never settle blindly).
func (b *Bot) outstanding(me string, keys []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, k := range keys {
		if k == me || seen[k] || b.memberByKey(k) == nil {
			continue
		}
		seen[k] = true
		n, err := b.st.NetBalance(me, k)
		if err != nil || n == 0 {
			continue
		}
		out = append(out, k)
	}
	return out
}

// renderSettleConfirm shows the «تسویه کردم» confirmation screen.
func (b *Bot) renderSettleConfirm(ctx context.Context, me string, chatID int64, keys []string) {
	var text string
	target := "all"
	if len(keys) == 1 {
		target = keys[0]
		t, err := b.settleConfirmText(me, keys[0])
		if err != nil {
			b.log.Error("settle confirm failed", "err", err.Error())
			b.fail(ctx, chatID, me, "خطای داخلی؛ دوباره بنویس")
			return
		}
		text = t
	} else {
		var sb strings.Builder
		sb.WriteString("✅ تسویهٔ همه\n\n")
		for _, k := range keys {
			n, err := b.st.NetBalance(me, k)
			if err != nil || n == 0 {
				continue
			}
			sb.WriteString("• " + b.displayName(k) + " : " + money.Toman(abs64(n)) + "\n")
		}
		sb.WriteString("\nبا تأیید، همه صفر می‌شوند و در تاریخچه «تسویه» ثبت می‌شود.")
		text = sb.String()
	}
	b.render(ctx, chatID, me, text, [][]telegram.InlineKeyboardButton{
		{{Text: "✅ تأیید تسویه", CallbackData: "setdo:" + target}},
		{{Text: "⬅️ بازگشت", CallbackData: "nav:settle"}},
	})
}

// onCommand handles the slash commands. Anything unrecognised is refused
// instead of falling through to the parser.
func (b *Bot) onCommand(ctx context.Context, member *store.Member, chatID int64, text string) {
	head := strings.Fields(text)[0]
	if at := strings.Index(head, "@"); at > 0 {
		head = head[:at]
	}
	head = strings.ToLower(head)

	switch head {
	case "/start", "/menu":
		b.renderHome(ctx, chatID, member.Key)
	case "/help":
		b.render(ctx, chatID, member.Key, b.helpText(), backKeyboard())
	case "/hisab":
		rest := strings.TrimSpace(strings.TrimPrefix(strings.ToLower(text), head))
		if strings.HasPrefix(rest, "reload") {
			if err := b.ReloadMembers(); err != nil {
				b.log.Error("reload failed", "err", err.Error())
				b.render(ctx, chatID, member.Key, "⛔️ خطا در خواندن members.json", backKeyboard())
				return
			}
		}
		b.render(ctx, chatID, member.Key, b.statusText(), backKeyboard())
	default:
		b.render(ctx, chatID, member.Key, "❓ دستور ناشناخته.\n\n/help برای راهنما.", homeKeyboard())
	}
}

// ---- validation, duplicated here so the bot never trusts the parser blindly

func (b *Bot) linesOf(res parser.Result, me string) ([]plLine, error) {
	if len(res.Lines) == 0 {
		return nil, errors.New("no lines")
	}
	out := make([]plLine, 0, len(res.Lines))
	for _, l := range res.Lines {
		if err := b.checkLine(l.Debtor, l.Creditor, l.Amount, me); err != nil {
			return nil, err
		}
		out = append(out, plLine{D: l.Debtor, C: l.Creditor, A: l.Amount, R: l.Reason})
	}
	return out, nil
}

func (b *Bot) checkLine(debtor, creditor string, amount int64, me string) error {
	if debtor == "" || creditor == "" {
		return errors.New("missing party")
	}
	if debtor == creditor {
		return errors.New("self debt")
	}
	if amount <= 0 {
		return errors.New("non-positive amount")
	}
	if max := b.maxAmount(); amount > max {
		return fmt.Errorf("amount %d above limit %d", amount, max)
	}
	if b.memberByKey(debtor) == nil || b.memberByKey(creditor) == nil {
		return errors.New("unknown party")
	}
	if debtor != me && creditor != me {
		return fmt.Errorf("pair outside %s's scope", me)
	}
	return nil
}

func (b *Bot) maxAmount() int64 {
	if b.cfg.Parser.MaxAmount > 0 {
		return b.cfg.Parser.MaxAmount
	}
	return money.DefaultMaxAmount
}

func abs64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
