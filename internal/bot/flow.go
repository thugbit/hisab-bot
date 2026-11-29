package bot

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode"

	"github.com/thugbit/hisab-bot/internal/money"
	"github.com/thugbit/hisab-bot/internal/store"
	"github.com/thugbit/hisab-bot/internal/telegram"
)

// The button entry flow (§7). Every step is a screen whose «بازگشت» leads to
// the previous step (the static parent map) and whose «لغو» is nav:home,
// which forgets the flow. The answers collected so far live in
// uiState.Flow, never in callback data.

const maxReasonRunes = 60 // same cap as the text parser

func flowTitle(t string) string {
	switch t {
	case flowSpend:
		return title(glyphSpend, nameSpend)
	case flowOwed:
		return title(glyphOwed, nameOwed)
	case flowOwe:
		return title(glyphOwe, nameOwe)
	}
	return title(glyphQuick, nameAdd)
}

// flowRow is the «بازگشت» «لغو» pair every flow step ends with.
func flowRow(screen string) []telegram.InlineKeyboardButton {
	return []telegram.InlineKeyboardButton{
		btn(btnBack, "nav:"+parentOf(screen, "")),
		btn(btnCancel, "nav:home"),
	}
}

// flowView renders the participant, amount and reason steps.
func (b *Bot) flowView(m *store.Member, st *uiState) (view, bool) {
	f := st.Flow
	if f == nil || f.Type == "" {
		return view{}, false
	}
	var sb strings.Builder
	sb.WriteString(flowTitle(f.Type) + "\n")

	switch st.Screen {
	case scAddWho:
		var kb [][]telegram.InlineKeyboardButton
		if f.Type == flowSpend {
			sb.WriteString("\n" + section("خرج بین چه کسانی تقسیم بشه؟") + "\nروی اسم‌ها بزن؛ «من» از قبل انتخاب شده.")
			row := []telegram.InlineKeyboardButton{b.toggle(f, m.Key, "من")}
			for _, o := range b.others(m.Key) {
				row = append(row, b.toggle(f, o.Key, o.DisplayName))
			}
			kb = append(kb, row, []telegram.InlineKeyboardButton{btn(btnContinue, "fl:go")})
		} else {
			sb.WriteString("\n" + section("طرف حساب کیه؟"))
			var row []telegram.InlineKeyboardButton
			for _, o := range b.others(m.Key) {
				row = append(row, btn(o.DisplayName, "fl:m:"+o.Key))
			}
			kb = append(kb, row)
		}
		kb = append(kb, flowRow(scAddWho))
		return view{text: sb.String(), kb: kb}, true

	case scAddAmount:
		sb.WriteString(b.flowWho(m, f) + "\n\n")
		what := "حساب"
		if f.Type == flowSpend {
			what = "کل خرج"
		}
		sb.WriteString(section("مبلغ") + "\n" + what +
			" رو بنویس.\nمثلاً: ۲۰۰ یا ۲۵۰٬۰۰۰ یا ۲ میلیون\n<i>عدد کمتر از ۱۰٬۰۰۰ یعنی هزار تومان (۲۰۰ = ۲۰۰٬۰۰۰ تومان)</i>")
		if st.Err != "" {
			sb.WriteString("\n\n" + glyphFlag + " " + esc(st.Err))
		}
		return view{text: sb.String(), kb: [][]telegram.InlineKeyboardButton{flowRow(scAddAmount)}}, true

	case scAddReason:
		sb.WriteString(b.flowWho(m, f) + " " + glyphDot + " " + money.Toman(f.Amount) + "\n\n")
		sb.WriteString(section("بابت چی بوده؟") + "\nبنویس یا «" + btnNoReason + "» رو بزن.")
		if st.Err != "" {
			sb.WriteString("\n\n" + glyphFlag + " " + esc(st.Err))
		}
		return view{text: sb.String(), kb: [][]telegram.InlineKeyboardButton{
			{btn(btnNoReason, "fl:nr")},
			flowRow(scAddReason),
		}}, true
	}
	return view{}, false
}

// toggle is one participant button: «◉ من» when selected, «○ عرفان» when not.
func (b *Bot) toggle(f *flow, key, label string) telegram.InlineKeyboardButton {
	return btn(toggleBtn(slices.Contains(f.Who, key), label), "fl:p:"+key)
}

// flowWho names the people of the flow in the user's own words («تو، ممد»).
func (b *Bot) flowWho(m *store.Member, f *flow) string {
	var names []string
	if slices.Contains(f.Who, m.Key) {
		names = append(names, "تو")
	}
	for _, o := range b.others(m.Key) {
		if slices.Contains(f.Who, o.Key) {
			names = append(names, esc(o.DisplayName))
		}
	}
	return strings.Join(names, "، ")
}

// onFlow handles the fl: buttons. Each one re-checks that the flow is really
// at the step it belongs to, so a replayed press cannot skip ahead.
func (b *Bot) onFlow(ctx context.Context, m *store.Member, st *uiState, args []string, cb *cbCtx) {
	bad := func() { cb.say(toastInvalid) }
	f := st.Flow

	switch args[0] {
	case "t": // choose the kind of entry
		if len(args) != 2 || st.Screen != scAdd {
			bad()
			return
		}
		switch args[1] {
		case flowSpend:
			st.Flow = &flow{Type: flowSpend, Who: []string{m.Key}}
		case flowOwed, flowOwe:
			st.Flow = &flow{Type: args[1]}
		default:
			bad()
			return
		}
		st.Screen = scAddWho

	case "p": // toggle a participant
		if len(args) != 2 || f == nil || f.Type != flowSpend || st.Screen != scAddWho ||
			(args[1] != m.Key && !b.isOther(m.Key, args[1])) {
			bad()
			return
		}
		if i := slices.Index(f.Who, args[1]); i >= 0 {
			f.Who = slices.Delete(f.Who, i, i+1)
		} else {
			f.Who = append(f.Who, args[1])
		}

	case "m": // choose the other party
		if len(args) != 2 || f == nil || f.Type == flowSpend || st.Screen != scAddWho ||
			!b.isOther(m.Key, args[1]) {
			bad()
			return
		}
		f.Who = []string{args[1]}
		st.Screen = scAddAmount

	case "go": // participants chosen
		if len(args) != 1 || f == nil || f.Type != flowSpend || st.Screen != scAddWho {
			bad()
			return
		}
		if !b.flowHasParty(m, f) {
			cb.say(toastNeedPartner)
			return
		}
		st.Screen = scAddAmount

	case "nr": // no reason
		if len(args) != 1 || f == nil || st.Screen != scAddReason {
			bad()
			return
		}
		f.Reason = ""
		b.startPreview(ctx, m, st, cb)
		return

	default:
		bad()
		return
	}
	st.Err = ""
	b.show(ctx, m, st)
}

// flowHasParty reports whether the flow names somebody other than me to owe or
// be owed: the amount step makes no sense without one.
func (b *Bot) flowHasParty(m *store.Member, f *flow) bool {
	if f == nil || f.Type == "" {
		return false
	}
	for _, k := range f.Who {
		if b.isOther(m.Key, k) {
			return true
		}
	}
	return false
}

// onAmountInput reads the typed amount with the same number parser as the
// free-text path, including the bare-number rule.
func (b *Bot) onAmountInput(ctx context.Context, m *store.Member, st *uiState, msg *telegram.Message, text string) {
	b.del(ctx, m.ChatID, msg.MessageID)
	p, err := money.ParseTyped(text, b.moneyOptions())
	switch {
	case err == nil && p.SmallToman:
		st.Err = "مبلغ رو دقیق‌تر بنویس: ۲ هزار تومان یا ۲ میلیون تومان؟"
	case err == nil:
		st.Flow.Amount = p.Value
		st.Err = ""
		st.Screen = scAddReason
	case errors.Is(err, money.ErrTooLarge):
		st.Err = "مبلغ خیلی زیاده (حداکثر " + money.Toman(b.maxAmount()) + ")"
	case errors.Is(err, money.ErrZero), errors.Is(err, money.ErrNegative):
		st.Err = "مبلغ باید بیشتر از صفر باشه"
	default:
		st.Err = "مبلغ رو با عدد بنویس، مثلاً ۲۰۰ یا ۲۵۰٬۰۰۰"
	}
	b.show(ctx, m, st)
}

// onReasonInput reads the typed reason and moves on to the preview.
func (b *Bot) onReasonInput(ctx context.Context, m *store.Member, st *uiState, msg *telegram.Message, text string) {
	b.del(ctx, m.ChatID, msg.MessageID)
	reason := cleanReason(text)
	if n := len([]rune(reason)); n > maxReasonRunes {
		st.Err = "توضیح خیلی طولانیه؛ حداکثر ۴۰ حرف"
		b.show(ctx, m, st)
		return
	}
	st.Flow.Reason = reason
	b.startPreview(ctx, m, st, nil)
}

// cleanReason flattens whitespace and control characters into single spaces.
func cleanReason(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}), " ")
}

// startPreview turns the finished flow into a confirmation draft and shows the
// preview card with every person's share and the resulting nets.
func (b *Bot) startPreview(ctx context.Context, m *store.Member, st *uiState, cb *cbCtx) {
	p, ok := b.flowPayload(m, st.Flow)
	if !ok {
		if cb != nil {
			cb.say(toastInvalid)
		}
		b.toHome(ctx, m, st, false)
		return
	}
	b.spend(m, st)
	id, err := b.putDraft(m.Key, m.ChatID, p)
	if err != nil {
		b.log.Error("draft failed", "err", err.Error())
		if cb != nil {
			cb.say(toastInternal)
		}
		b.toHome(ctx, m, st, false)
		return
	}
	st.Pending, st.Screen, st.Err = id, scAddPreview, ""
	b.show(ctx, m, st)
}

// flowPayload applies the §4.5 split rules to the answers of the flow:
//   - spent, me among n people: every other owes me ceil(amount/n)
//   - spent without me: one other owes the full amount, two others split it
//   - owed: the member owes me the amount; owe: I owe the member
func (b *Bot) flowPayload(m *store.Member, f *flow) (payload, bool) {
	if f == nil || f.Amount <= 0 {
		return payload{}, false
	}
	me := m.Key
	reason := orReason(f.Reason)
	p := payload{Kind: kindAdd}

	switch f.Type {
	case flowSpend:
		// Participants in table order, me first, duplicates and strangers out.
		var who []string
		if slices.Contains(f.Who, me) {
			who = append(who, me)
		}
		for _, o := range b.others(me) {
			if slices.Contains(f.Who, o.Key) {
				who = append(who, o.Key)
			}
		}
		share := ceilShare(f.Amount, len(who))
		g := cardGroup{Spend: true, Reason: reason, Total: f.Amount, Share: share}
		for _, k := range who {
			if k == me {
				g.Names = append(g.Names, "تو")
				continue
			}
			g.Names = append(g.Names, b.displayName(k))
			g.Idx = append(g.Idx, len(p.Lines))
			p.Lines = append(p.Lines, plLine{D: k, C: me, A: share, R: reason})
		}
		if len(p.Lines) == 0 {
			return payload{}, false
		}
		p.Groups = []cardGroup{g}

	case flowOwed, flowOwe:
		if len(f.Who) != 1 {
			return payload{}, false
		}
		l := plLine{D: f.Who[0], C: me, A: f.Amount, R: reason}
		if f.Type == flowOwe {
			l.D, l.C = me, f.Who[0]
		}
		p.Lines = []plLine{l}
		p.Groups = []cardGroup{{Reason: reason, Total: f.Amount, Idx: []int{0}}}

	default:
		return payload{}, false
	}
	if err := b.checkLines(p.Lines, me); err != nil {
		b.log.Warn("flow lines rejected", "member", me, "err", err.Error())
		return payload{}, false
	}
	return p, true
}

// moneyOptions is the bare-number configuration shared with the parser.
func (b *Bot) moneyOptions() money.Options {
	return money.Options{
		BareMultiplier: b.cfg.Parser.BareMultiplier,
		BareThreshold:  b.cfg.Parser.BareThreshold,
		MaxAmount:      b.cfg.Parser.MaxAmount,
	}
}
