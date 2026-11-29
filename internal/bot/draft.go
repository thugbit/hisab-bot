package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/thugbit/hisab-bot/internal/money"
	"github.com/thugbit/hisab-bot/internal/parser"
	"github.com/thugbit/hisab-bot/internal/store"
	"github.com/thugbit/hisab-bot/internal/telegram"
)

// Draft kinds. The payload is the whole truth behind a button: nothing about
// a pending action is derived from the callback string, which keeps the
// callback a pure capability and lets every press be re-validated against the
// store.
const (
	kindAdd    = "add"
	kindSettle = "settle"

	kindClarDir   = "cd" // §8.8 case 1: one member, no direction
	kindClarSplit = "cs" // §8.8 case 3: several members, no «هرکدوم»
	kindClarSmall = "cm" // «۲ تومن»: which scale?
	kindClarWho   = "cw" // bare «تسویه», refilled with my own pairs
)

// flowWho is the only conversation the bot parks on: a small-toman amount
// with nobody named, waiting for the next message to say whose it is.
const flowWho = "who"

// plLine is one entry line as the store will receive it.
type plLine struct {
	D string `json:"d"`
	C string `json:"c"`
	A int64  `json:"a"`
	R string `json:"r"`
}

// payload is the JSON body of a store.Draft.
type payload struct {
	Kind  string   `json:"k"`
	Lines []plLine `json:"l,omitempty"`

	// settle
	Settle    []string `json:"s,omitempty"`
	SettleAll bool     `json:"sa,omitempty"`

	// clarification state, carried through to the resulting card
	ClarKey    string   `json:"ck,omitempty"`
	ClarKeys   []string `json:"cks,omitempty"`
	ClarAmt    int64    `json:"ca,omitempty"`
	ClarSmall  int64    `json:"cm,omitempty"`
	ClarIOwe   bool     `json:"ci,omitempty"`
	ClarReason string   `json:"cr,omitempty"`
	Opts       []string `json:"o,omitempty"`
}

func encodePayload(p payload) (string, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return "", fmt.Errorf("bot: payload: %w", err)
	}
	return string(b), nil
}

func decodePayload(s string) (*payload, error) {
	var p payload
	if err := json.Unmarshal([]byte(s), &p); err != nil {
		return nil, fmt.Errorf("bot: payload: %w", err)
	}
	return &p, nil
}

// putDraft mints a single-use, owner-bound, time-limited draft.
func (b *Bot) putDraft(owner string, chatID int64, p payload) (string, error) {
	raw, err := encodePayload(p)
	if err != nil {
		return "", err
	}
	now := b.now()
	id := store.NewID()
	if err := b.st.PutDraft(store.Draft{
		ID:        id,
		Owner:     owner,
		ChatID:    chatID,
		Payload:   raw,
		CreatedAt: now,
		ExpiresAt: now.Add(b.cfg.DraftTTL),
	}); err != nil {
		return "", err
	}
	return id, nil
}

// beginDraft invalidates whatever the chat was sitting on and records the new
// pending id, so exactly one card can ever be live.
func (b *Bot) beginDraft(ctx context.Context, creator string, chatID int64, st uiState, p payload) (uiState, string, bool) {
	st = b.spendPending(chatID, creator, st)
	st.Flow, st.Payload = "", ""
	id, err := b.putDraft(creator, chatID, p)
	if err != nil {
		b.log.Error("draft failed", "err", err.Error())
		b.fail(ctx, chatID, creator, "خطای داخلی؛ دوباره بنویس")
		return st, "", false
	}
	st.Pending = id
	return st, id, true
}

// startClarify turns a parser clarification into a card of 2–3 buttons.
func (b *Bot) startClarify(ctx context.Context, res parser.Result, creator string, chatID int64, st uiState) {
	c := res.Clarify
	if c == nil {
		b.fail(ctx, chatID, creator, unintelligibleHint)
		return
	}

	switch c.Case {
	case parser.CaseSettleNoMember:
		b.startSettleWho(ctx, creator, chatID, st)

	case parser.CaseAmbiguousMember, parser.CaseSplitAmongList:
		keys := c.Keys(b.members())
		need := 1
		if c.Case == parser.CaseSplitAmongList {
			need = 2
		}
		if len(keys) < need || c.Amount <= 0 || len(c.Options) < 2 {
			b.fail(ctx, chatID, creator, unintelligibleHint)
			return
		}
		kind := kindClarDir
		p := payload{Kind: kindClarDir, ClarKey: keys[0], ClarAmt: c.Amount,
			ClarReason: c.Reason, Opts: c.Options}
		if c.Case == parser.CaseSplitAmongList {
			kind = kindClarSplit
			p = payload{Kind: kindClarSplit, ClarKeys: keys, ClarAmt: c.Amount,
				ClarIOwe: c.IOwe, ClarReason: c.Reason, Opts: c.Options}
		}
		st, id, ok := b.beginDraft(ctx, creator, chatID, st, p)
		if !ok {
			return
		}
		b.log.Debug("clarification card", "member", creator, "kind", kind, "options", len(c.Options))
		b.renderSt(ctx, chatID, creator, st, clarifyIntro(c.Context, c.Reason), optionsKeyboard(id, c.Options))

	case parser.CaseSmallToman:
		b.startSmallToman(ctx, c, creator, chatID, st)

	default:
		b.fail(ctx, chatID, creator, unintelligibleHint)
	}
}

// startSmallToman asks which scale «۲ تومن» meant, then hands over to the
// ordinary direction card. With nobody named it parks a short flow instead.
func (b *Bot) startSmallToman(ctx context.Context, c *parser.Clarification, creator string, chatID int64, st uiState) {
	keys := c.Keys(b.members())
	if len(keys) == 1 {
		opts := []string{
			money.Toman(c.SmallValue * b.cfg.Parser.BareMultiplier),
			money.Toman(c.SmallValue),
		}
		st, id, ok := b.beginDraft(ctx, creator, chatID, st, payload{
			Kind: kindClarSmall, ClarKey: keys[0], ClarSmall: c.SmallValue,
			ClarReason: c.Reason, Opts: opts,
		})
		if !ok {
			return
		}
		b.renderSt(ctx, chatID, creator, st,
			clarifyIntro(c.Context, c.Reason)+"\nکدوم درسته؟", optionsKeyboard(id, opts))
		return
	}

	// Nobody was named: ask which member in the next message rather than guess.
	st = b.spendPending(chatID, creator, st)
	st.Pending = ""
	st.Flow, st.Payload = flowWho, mustJSON(map[string]any{"amt": c.SmallValue, "r": c.Reason})
	b.renderSt(ctx, chatID, creator, st,
		clarifyIntro(c.Context, c.Reason)+"\n\nحالا بگو مال کیه؟ مثلاً: «ممد»",
		[][]telegram.InlineKeyboardButton{{{Text: "❌ انصراف", CallbackData: "nav:home"}}})
}

// startSettleWho refills the bare «تسویه» card from *my* non-zero pairs only —
// another member's outstanding pair is never an option here.
func (b *Bot) startSettleWho(ctx context.Context, creator string, chatID int64, st uiState) {
	bs, err := b.st.PairBalances(creator)
	if err != nil {
		b.log.Error("pairs failed", "err", err.Error())
		b.fail(ctx, chatID, creator, "خطای داخلی؛ دوباره بنویس")
		return
	}
	if len(bs) == 0 {
		b.render(ctx, chatID, creator, "✅ حسابی باز نیست.", homeKeyboard())
		return
	}
	keys := make([]string, 0, len(bs))
	opts := make([]string, 0, len(bs))
	for _, p := range bs {
		other := p.Creditor
		if p.Debtor != creator {
			other = p.Debtor
		}
		keys = append(keys, other)
		opts = append(opts, b.displayName(other))
	}
	st, id, ok := b.beginDraft(ctx, creator, chatID, st,
		payload{Kind: kindClarWho, ClarKeys: keys, Opts: opts})
	if !ok {
		return
	}
	b.renderSt(ctx, chatID, creator, st, "🤔 با کی تسویه کنیم؟", optionsKeyboard(id, opts))
}

// clarifyIntro is the header of every §8.8 card.
func clarifyIntro(context, reason string) string {
	if context == "" {
		context = "متوجه نشدم کی به کی بدهکاره."
	}
	s := "🤔 " + context
	if reason != "" && reason != dashReason {
		s += "\nدلیل: " + reason
	}
	return s
}

func optionsKeyboard(draftID string, opts []string) [][]telegram.InlineKeyboardButton {
	kb := make([][]telegram.InlineKeyboardButton, 0, len(opts)+1)
	for i, o := range opts {
		kb = append(kb, []telegram.InlineKeyboardButton{
			{Text: o, CallbackData: fmt.Sprintf("op:%s:%d", draftID, i)},
		})
	}
	kb = append(kb, []telegram.InlineKeyboardButton{{Text: "❌ انصراف", CallbackData: "cncl:" + draftID}})
	return kb
}

// dirOptions is the §8.8 case-1 button set for one member and one amount.
// The parser produces the same three labels; the bot rebuilds them only when
// it arrives here through a different door (the small-toman scale step).
func dirOptions(name string, amt int64) []string {
	return []string{
		name + " کل " + money.Toman(amt) + " رو بهم بدهکاره",
		"نصف‌نصف (من و " + name + ")",
		"من به " + name + " بدهکارم",
	}
}

// ceilSplit divides amount into n parts whose sum is exactly amount, with
// the remainder spread over the first cells (§8.3 ceil split).
func ceilSplit(amount int64, n int) []int64 {
	if n <= 0 {
		return nil
	}
	out := make([]int64, n)
	base := amount / int64(n)
	rem := amount - base*int64(n)
	for i := range out {
		out[i] = base
		if int64(i) < rem {
			out[i]++
		}
	}
	return out
}

const unintelligibleHint = "🤔 متوجه نشدم. دوباره بنویس، مثلاً: «عرفان به من ۲۰۰ بستنی»"

// mustJSON never fails: it only ever marshals literals built above.
func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// ceilShare rounds a division up: ceil(amount/n).
func ceilShare(amount int64, n int) int64 {
	if n <= 0 {
		return 0
	}
	d := int64(n)
	return (amount + d - 1) / d
}

// mult is the bare-number multiplier the parser was configured with.
func (b *Bot) mult() int64 {
	if b.cfg.Parser.BareMultiplier > 0 {
		return b.cfg.Parser.BareMultiplier
	}
	return money.DefaultBareMultiplier
}

// clarifyRes builds the confirmation view for lines that were produced by a
// clarification rather than straight from the parser. It is the same shape
// the parser hands over, so the card renders identically.
func clarifyRes(p *payload, lines []plLine, share int64, perPerson bool) parser.Result {
	res := parser.Result{Status: parser.Understood, Intent: parser.IntentAdd}
	var total int64
	idx := make([]int, 0, len(lines))
	for _, l := range lines {
		res.Lines = append(res.Lines, parser.Line{
			Debtor: l.D, Creditor: l.C, Amount: l.A, Reason: orReason(l.R),
		})
		total += l.A
		idx = append(idx, len(res.Lines)-1)
	}
	label := "بدهی"
	if len(lines) > 1 {
		label = "سهم"
	}
	res.Groups = []parser.GroupView{{
		Label:     label,
		Total:     total,
		Reason:    orReason(p.ClarReason),
		Share:     share,
		PerPerson: perPerson,
		LineIdx:   idx,
	}}
	return res
}

// orReason maps an empty purpose onto the display dash (§8.5).
func orReason(s string) string {
	if s == "" {
		return dashReason
	}
	return s
}

// expiry is the deadline every new draft gets.
func (b *Bot) expiry() time.Time { return b.now().Add(b.cfg.DraftTTL) }
