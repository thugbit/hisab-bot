package bot

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/thugbit/hisab-bot/internal/money"
	"github.com/thugbit/hisab-bot/internal/parser"
	"github.com/thugbit/hisab-bot/internal/store"
	"github.com/thugbit/hisab-bot/internal/telegram"
)

// Draft kinds. A draft's payload is the whole truth behind a card's buttons:
// nothing about a pending action is derived from callback data, so a callback
// is only a key into the store and every press is re-validated against it.
const (
	kindAdd    = "add"    // lines awaiting «تایید»
	kindSettle = "settle" // pairs awaiting a settlement confirmation
	kindClar   = "clar"   // a §8.8 clarification awaiting an option
)

// plLine is one entry line as the store will receive it.
type plLine struct {
	D string `json:"d"`
	C string `json:"c"`
	A int64  `json:"a"`
	R string `json:"r"`
}

// cardGroup is one numbered block of the §8.10 card.
type cardGroup struct {
	Spend     bool     `json:"sp,omitempty"` // an expense split, as opposed to a plain debt
	Reason    string   `json:"r,omitempty"`
	Total     int64    `json:"t,omitempty"`
	Names     []string `json:"n,omitempty"` // participants as shown to the creator
	Share     int64    `json:"s,omitempty"`
	PerPerson bool     `json:"pp,omitempty"`
	Idx       []int    `json:"i,omitempty"` // indices into payload.Lines
	Note      string   `json:"no,omitempty"`
}

// clarData carries a clarification through to the card it turns into.
type clarData struct {
	Case   parser.ClarificationCase `json:"c"`
	Keys   []string                 `json:"k,omitempty"`
	Amount int64                    `json:"a,omitempty"`
	Small  int64                    `json:"sm,omitempty"`
	IOwe   bool                     `json:"io,omitempty"`
	Reason string                   `json:"r,omitempty"`
	// Opts are the parser's literal button labels; empty means "build them".
	Opts []string `json:"o,omitempty"`
	// Dir is the direction the sentence already stated (small-toman only).
	Dir parser.ClarDirection `json:"d,omitempty"`
}

// payload is the JSON body of a store.Draft.
type payload struct {
	Kind   string      `json:"k"`
	Lines  []plLine    `json:"l,omitempty"`
	Groups []cardGroup `json:"g,omitempty"`
	Notes  []string    `json:"n,omitempty"`

	// settle: other member -> signed net the user was shown (>0: user owes)
	Settle map[string]int64 `json:"s,omitempty"`

	Clar *clarData `json:"cl,omitempty"`
}

// putDraft mints a single-use, owner-bound, time-limited draft.
func (b *Bot) putDraft(owner string, chatID int64, p payload) (string, error) {
	raw, err := json.Marshal(p)
	if err != nil {
		return "", fmt.Errorf("bot: payload: %w", err)
	}
	now := b.now()
	id := store.NewID()
	if err := b.st.PutDraft(store.Draft{
		ID:        id,
		Owner:     owner,
		ChatID:    chatID,
		Payload:   string(raw),
		CreatedAt: now,
		ExpiresAt: now.Add(b.cfg.DraftTTL),
	}); err != nil {
		return "", err
	}
	return id, nil
}

// liveDraft loads a draft and applies every ownership and lifetime rule: it
// must exist, belong to this member and chat, be unspent and unexpired.
// reason names the failure for the caller to translate into UX.
type draftFail int

const (
	draftOK draftFail = iota
	draftForeign
	draftGone
)

func (b *Bot) liveDraft(m *store.Member, id string) (*store.Draft, *payload, draftFail) {
	d, err := b.st.GetDraft(id)
	if err != nil {
		b.log.Error("draft read failed", "err", err.Error())
		return nil, nil, draftGone
	}
	if d == nil {
		return nil, nil, draftGone
	}
	if d.Owner != m.Key || d.ChatID != m.ChatID {
		b.log.Warn("draft ownership check failed", "presser", m.Key, "owner", d.Owner)
		return nil, nil, draftForeign
	}
	if d.ConsumedAt != nil || !b.now().Before(d.ExpiresAt) {
		return nil, nil, draftGone
	}
	var p payload
	if err := json.Unmarshal([]byte(d.Payload), &p); err != nil {
		b.log.Error("bad draft payload", "err", err.Error())
		return nil, nil, draftGone
	}
	return d, &p, draftOK
}

// pendingPayload is liveDraft for the draft the state points at, restricted
// to one kind.
func (b *Bot) pendingPayload(m *store.Member, st *uiState, kind string) (*payload, bool) {
	if st.Pending == "" {
		return nil, false
	}
	_, p, f := b.liveDraft(m, st.Pending)
	if f != draftOK || p.Kind != kind {
		return nil, false
	}
	return p, true
}

// cardView renders the card of the draft behind the current screen.
func (b *Bot) cardView(m *store.Member, st *uiState) (view, bool) {
	if st.Pending == "" {
		return view{}, false
	}
	_, p, f := b.liveDraft(m, st.Pending)
	if f != draftOK {
		return view{}, false
	}
	id := st.Pending
	switch p.Kind {
	case kindAdd:
		kb := [][]telegram.InlineKeyboardButton{{btn(btnConfirm, "ok:"+id), btn(btnCancel, "no:"+id)}}
		if st.Screen == scAddPreview {
			kb = [][]telegram.InlineKeyboardButton{
				{btn(btnConfirm, "ok:"+id)},
				{btn(btnBack, "nav:"+scAddReason), btn(btnCancel, "no:"+id)},
			}
		}
		return view{text: b.confirmText(m.Key, p), kb: kb}, true
	case kindSettle:
		return view{text: b.settleText(m.Key, p),
			kb: [][]telegram.InlineKeyboardButton{{btn(btnConfirm, "ok:"+id), btn(btnCancel, "no:"+id)}}}, true
	case kindClar:
		return b.clarView(m, id, p)
	}
	return view{}, false
}

// ---- §8.10 confirmation card ----

// confirmText lays out the confirmation card for me (the creator): numbered
// blocks, italic notes and the before→after net of every affected pair.
func (b *Bot) confirmText(me string, p *payload) string {
	var sb strings.Builder
	sb.WriteString(title(glyphReceipt, "تایید ثبت") + "\n")
	for i, g := range p.Groups {
		sb.WriteString("\n" + b.groupText(me, i+1, g, p.Lines))
	}
	notes := p.Notes
	if len(notes) == 0 {
		for _, g := range p.Groups {
			if g.Note != "" {
				notes = append(notes, g.Note)
			}
		}
	}
	if len(notes) > 0 {
		sb.WriteString("\n")
		for _, n := range notes {
			sb.WriteString("\n<i>" + esc(n) + "</i>")
		}
	}
	if nets := b.netChanges(me, p.Lines); nets != "" {
		sb.WriteString("\n\n" + section("بعد از ثبت") + "\n" + nets)
	}
	return sb.String()
}

func (b *Bot) groupText(me string, n int, g cardGroup, lines []plLine) string {
	var sb strings.Builder
	num := money.Format(int64(n)) + ") "
	if g.Spend {
		sb.WriteString(num + glyphSpend + " خرج" + reasonTag(g.Reason))
		if g.Total > 0 {
			sb.WriteString(" — " + money.Toman(g.Total))
		}
		sb.WriteString("\n")
	} else {
		icon := glyphOwed
		if len(g.Idx) > 0 && g.Idx[0] < len(lines) && lines[g.Idx[0]].D == me {
			icon = glyphOwe
		}
		// A plain debt's total is what the lines add up to: the sender is
		// never one of the debtors, so a parser total that counted «تو»
		// (e.g. «هرکدوم ۲۴۰» → 720) must not reach the card.
		var sum int64
		var parties []string
		for _, i := range g.Idx {
			if i >= 0 && i < len(lines) {
				sum += lines[i].A
				other := lines[i].D
				if other == me {
					other = lines[i].C
				}
				parties = append(parties, esc(b.displayName(other)))
			}
		}
		sb.WriteString(num + icon + " بدهی" + reasonTag(g.Reason))
		if sum > 0 {
			sb.WriteString(" — " + money.Toman(sum))
		}
		sb.WriteString("\n")
		if len(parties) > 1 && g.Share > 0 {
			sb.WriteString("   هرکدوم " + money.Format(g.Share) + " (" + strings.Join(parties, "، ") + ")\n")
		}
	}

	if len(g.Names) > 0 && g.Spend {
		names := make([]string, len(g.Names))
		for i, nm := range g.Names {
			names[i] = esc(nm)
		}
		switch {
		case len(names) == 1:
			sb.WriteString("   فقط " + names[0])
		default:
			sb.WriteString("   " + countWord(len(names)) + " (" + strings.Join(names, "، ") + ")")
		}
		if g.Share > 0 && len(names) > 1 {
			sb.WriteString(arrow + "نفری " + money.Format(g.Share))
		}
		sb.WriteString("\n")
	}
	for _, i := range g.Idx {
		if i < 0 || i >= len(lines) {
			continue
		}
		l := lines[i]
		if l.D == me {
			sb.WriteString("   " + glyphBullet + " تو " + money.Format(l.A) + " به " + esc(b.displayName(l.C)) + " بدهکار میشی\n")
		} else {
			sb.WriteString("   " + glyphBullet + " " + esc(b.displayName(l.D)) + " " + money.Format(l.A) + " به تو بدهکار میشه\n")
		}
	}
	return strings.TrimRight(sb.String(), "\n")
}

// countWord names a party size: «دونفره», «سه‌نفره», «۵ نفره».
func countWord(n int) string {
	switch n {
	case 2:
		return "دونفره"
	case 3:
		return "سه‌نفره"
	case 4:
		return "چهارنفره"
	}
	return money.Format(int64(n)) + " نفره"
}

// netChanges renders «name: before ← after» for every other member the lines
// touch, in order of first appearance. Nets are read live, so the card shows
// what the balance is *now* and what it becomes if the user confirms.
func (b *Bot) netChanges(me string, lines []plLine) string {
	var order []string
	delta := map[string]int64{} // >0: the other member owes me more
	for _, l := range lines {
		other, sign := l.D, int64(1)
		if l.D == me {
			other, sign = l.C, -1
		}
		if _, seen := delta[other]; !seen {
			order = append(order, other)
		}
		delta[other] += sign * l.A
	}
	var sb strings.Builder
	for _, o := range order {
		n, err := b.st.NetBalance(me, o)
		if err != nil {
			continue
		}
		before := -n // >0: the other member owes me
		sb.WriteString(netTransition(esc(b.displayName(o)), before, before+delta[o]) + "\n")
	}
	return strings.TrimRight(sb.String(), "\n")
}

// netTransition formats one pair's change. Both sides on the same side of
// zero collapse to «۱۲۰٬۰۰۰ ← ۳۶۶٬۶۶۷ به تو بدهکار»; anything else spells out
// both states. net > 0 means the other member owes me.
func netTransition(name string, before, after int64) string {
	switch {
	case before > 0 && after > 0:
		return name + ": " + money.Format(before) + arrow + money.Format(after) + " به تو بدهکار"
	case before < 0 && after < 0:
		return name + ": " + money.Format(-before) + arrow + money.Format(-after) + " تو بدهکاری"
	}
	describe := func(n int64, past bool) string {
		switch {
		case n > 0 && past:
			return name + " " + money.Format(n) + " به تو بدهکار بود"
		case n > 0:
			return name + " " + money.Format(n) + " به تو بدهکار"
		case n < 0 && past:
			return "تو " + money.Format(-n) + " بدهکار بودی"
		case n < 0:
			return "تو " + money.Format(-n) + " بدهکاری"
		case past:
			return "حساب صاف بود"
		}
		return "حساب صاف"
	}
	return name + ": " + describe(before, true) + arrow + describe(after, false)
}

// ---- settlement card (§8.7) ----

func (b *Bot) settleText(me string, p *payload) string {
	var sb strings.Builder
	sb.WriteString(title(glyphSettle, "تایید تسویه") + "\n")
	for _, o := range b.others(me) {
		n, ok := p.Settle[o.Key]
		if !ok || n == 0 {
			continue
		}
		name := esc(o.DisplayName)
		if n > 0 {
			sb.WriteString("\n" + glyphOwe + " با " + name + ": تو " + money.Toman(n) + " بهش بدهکاری")
		} else {
			sb.WriteString("\n" + glyphOwed + " با " + name + ": " + name + " " + money.Toman(-n) + " بهت بدهکاره")
		}
		sb.WriteString(arrow + "بعد از تسویه صفر میشه")
	}
	return sb.String()
}

// ---- clarification cards (§8.8) ----

// labels returns the parser's literal button labels when it sent exactly n of
// them, and the bot's own spelling of the same buttons otherwise.
func (c *clarData) labels(n int, own []string) []string {
	if len(c.Opts) == n {
		out := make([]string, n)
		for i, o := range c.Opts {
			out[i] = restyleOption(o)
		}
		return out
	}
	return own
}

func (b *Bot) clarView(m *store.Member, id string, p *payload) (view, bool) {
	c := p.Clar
	if c == nil {
		return view{}, false
	}
	var labels []string
	var sb strings.Builder
	switch c.Case {
	case parser.CaseAmbiguousMember:
		if len(c.Keys) != 1 {
			return view{}, false
		}
		name := b.displayName(c.Keys[0])
		sb.WriteString(title(glyphClarify, "منظورت کدومه؟") + "\n\n" + esc(name) + " — " + money.Toman(c.Amount) + reasonTag(c.Reason))
		labels = c.labels(3, []string{
			glyphOwed + " " + name + " کل " + money.Format(c.Amount) + " رو بهم بدهکاره",
			glyphSplit + " نصف‌نصف (من و " + name + ")",
			glyphOwe + " من به " + name + " بدهکارم",
		})
	case parser.CaseSplitAmongList:
		if len(c.Keys) < 2 {
			return view{}, false
		}
		names := make([]string, len(c.Keys))
		for i, k := range c.Keys {
			names[i] = esc(b.displayName(k))
		}
		sb.WriteString(title(glyphClarify, "سهم هر نفر مشخص نیست") + "\n\n" + strings.Join(names, "، ") + " — " +
			money.Toman(c.Amount) + reasonTag(c.Reason))
		labels = c.labels(2, []string{
			"هر نفر " + money.Format(c.Amount),
			money.Format(c.Amount) + " بین‌شون تقسیم",
		})
	case parser.CaseSmallToman:
		sb.WriteString(title(glyphClarify, "مبلغ دقیقاً چقدره؟") + "\n\n«" + money.Format(c.Small) + " تومان»" + reasonTag(c.Reason))
		labels = c.labels(2, []string{
			money.Format(c.Small) + " هزار تومان",
			money.Format(c.Small) + " میلیون تومان",
		})
	case parser.CaseSettleNoMember:
		sb.WriteString(title(glyphClarify, "با کی تسویه کنیم؟"))
		for _, k := range c.Keys {
			n, err := b.st.NetBalance(m.Key, k)
			if err != nil {
				return view{}, false
			}
			labels = append(labels, "با "+b.displayName(k)+" — "+money.Toman(abs64(n)))
		}
	default:
		return view{}, false
	}
	var kb [][]telegram.InlineKeyboardButton
	for i, l := range labels {
		kb = append(kb, []telegram.InlineKeyboardButton{btn(l, fmt.Sprintf("op:%s:%d", id, i))})
	}
	kb = append(kb, []telegram.InlineKeyboardButton{btn(btnCancel, "no:"+id)})
	return view{text: sb.String(), kb: kb}, true
}

// ---- building lines ----

// ceilShare is ceil(amount / n), the §4 split rule.
func ceilShare(amount int64, n int) int64 {
	if n <= 0 {
		return 0
	}
	d := int64(n)
	return (amount + d - 1) / d
}

func orReason(s string) string {
	if s == "" {
		return dashReason
	}
	return s
}

// payloadFromResult turns an understood parser result into a draft payload.
func payloadFromResult(res parser.Result) payload {
	p := payload{Kind: kindAdd, Notes: res.Notes}
	for _, l := range res.Lines {
		p.Lines = append(p.Lines, plLine{D: l.Debtor, C: l.Creditor, A: l.Amount, R: orReason(l.Reason)})
	}
	for _, g := range res.Groups {
		p.Groups = append(p.Groups, cardGroup{
			Spend:     g.Label == "خروج",
			Reason:    g.Reason,
			Total:     g.Total,
			Names:     g.Participants,
			Share:     g.Share,
			PerPerson: g.PerPerson,
			Idx:       g.LineIdx,
			Note:      g.Note,
		})
	}
	if len(p.Groups) == 0 && len(p.Lines) > 0 {
		// A parser result without views still deserves a card.
		idx := make([]int, len(p.Lines))
		for i := range idx {
			idx[i] = i
		}
		p.Groups = []cardGroup{{Idx: idx}}
	}
	return p
}
