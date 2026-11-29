package bot

import (
	"html"
	"strings"

	"github.com/thugbit/hisab-bot/internal/jalali"
	"github.com/thugbit/hisab-bot/internal/money"
	"github.com/thugbit/hisab-bot/internal/store"
	"github.com/thugbit/hisab-bot/internal/telegram"
)

// Screen ids. Every screen the user can navigate to has one; the parent map
// below is static (no navigation stack), so «بازگشت» is always the same place
// no matter how the user got there.
const (
	scHome       = "home"
	scBal        = "bal"
	scBalSettle  = "bal.settle" // arg: the other member
	scAdv        = "adv"
	scAdd        = "add" // type picker
	scAddWho     = "add.who"
	scAddAmount  = "add.amount"
	scAddReason  = "add.reason"
	scAddPreview = "add.preview"
	scHist       = "hist" // no arg: picker; arg: history with that member
	scCards      = "cards"
	scSet        = "set"
	scSetCard    = "set.card"
	scRem        = "rem" // weekly reminder, pushed by the scheduler

	// Card screens are never navigated to by id; a button on them leads away.
	scConf  = "conf"  // confirmation card C1
	scClar  = "clar"  // clarification card
	scUnint = "unint" // «متوجه نشدم» card U1
	scNote  = "note"  // a short notice card with only «منوی اصلی»
)

type argKind int

const (
	argNone argKind = iota
	argMember
	argOptMember
)

type screenDef struct {
	parent string
	arg    argKind
	noNav  bool // may not be reached through a nav: button
}

var screenDefs = map[string]screenDef{
	scHome:       {},
	scBal:        {parent: scHome},
	scBalSettle:  {parent: scBal, arg: argMember},
	scAdv:        {parent: scHome},
	scAdd:        {parent: scAdv},
	scAddWho:     {parent: scAdd},
	scAddAmount:  {parent: scAddWho},
	scAddReason:  {parent: scAddAmount},
	scAddPreview: {parent: scAddReason, noNav: true},
	scHist:       {parent: scAdv, arg: argOptMember},
	scCards:      {parent: scAdv},
	scSet:        {parent: scAdv},
	scSetCard:    {parent: scSet},
	scRem:        {parent: scHome, noNav: true},
}

// parentOf is the screen «بازگشت» leads to. A member's history hangs off
// the history picker, not off the advanced menu.
func parentOf(screen, arg string) string {
	if screen == scHist && arg != "" {
		return scHist
	}
	return screenDefs[screen].parent
}

// depth counts the hops from the main menu.
func depth(screen, arg string) int {
	d := 0
	for s, a := screen, arg; s != scHome && s != ""; s, a = parentOf(s, a), "" {
		d++
		if d > 8 {
			break
		}
	}
	return d
}

func btn(text, data string) telegram.InlineKeyboardButton {
	return telegram.InlineKeyboardButton{Text: text, CallbackData: data}
}

// navRow is the back row: «بازگشت» and, two levels down, «منوی اصلی».
func navRow(screen, arg string) []telegram.InlineKeyboardButton {
	row := []telegram.InlineKeyboardButton{btn(btnBack, "nav:"+parentOf(screen, arg))}
	if depth(screen, arg) >= 2 {
		row = append(row, btn(btnHome, "nav:home"))
	}
	return row
}

func homeRow() []telegram.InlineKeyboardButton {
	return []telegram.InlineKeyboardButton{btn(btnHome, "nav:home")}
}

// esc makes user-controlled text safe inside an HTML message.
func esc(s string) string { return html.EscapeString(s) }

const dashReason = "—"

// reasonTag renders « «بستنی»» for a real reason and nothing for the dash.
func reasonTag(r string) string {
	if r == "" || r == dashReason {
		return ""
	}
	return " «" + esc(r) + "»"
}

// others lists every member except me, in key order.
func (b *Bot) others(me string) []store.Member {
	var out []store.Member
	for _, m := range b.snapshot() {
		if m.Key != me {
			out = append(out, m)
		}
	}
	return out
}

// isOther reports whether key names a member other than me.
func (b *Bot) isOther(me, key string) bool {
	return key != "" && key != me && b.memberByKey(key) != nil
}

// ---- the screens ----

// build renders whatever st says the chat is looking at. It is a function of
// the stored state and the database only, which is what lets a stale press, a
// stray sticker or a push put the right screen back. ok is false when the
// state no longer describes a screen (a spent draft, a vanished flow).
func (b *Bot) build(m *store.Member, st *uiState) (view, bool) {
	switch st.Screen {
	case scHome:
		return b.homeView(m, st), true
	case scBal:
		return b.balView(m)
	case scBalSettle:
		return b.balSettleView(m, st)
	case scAdv:
		return b.advView(), true
	case scAdd:
		return b.addPickerView(), true
	case scAddWho, scAddAmount, scAddReason:
		return b.flowView(m, st)
	case scAddPreview, scConf, scClar:
		return b.cardView(m, st)
	case scHist:
		return b.histView(m, st.Arg)
	case scCards:
		return b.cardsView(m), true
	case scSet:
		return b.settingsView(st), true
	case scSetCard:
		return b.setCardView(m, st), true
	case scRem:
		return b.reminderView(m)
	case scUnint:
		return b.unintView(st), true
	case scNote:
		return view{text: st.Hint, kb: [][]telegram.InlineKeyboardButton{homeRow()}}, true
	}
	return view{}, false
}

// ---- main menu (§6.1) ----

func (b *Bot) homeView(m *store.Member, st *uiState) view {
	var sb strings.Builder
	for _, bn := range st.Banners {
		sb.WriteString(bn + "\n")
	}
	if len(st.Banners) > 0 {
		sb.WriteString("\n")
	}
	sb.WriteString(title(glyphBrand, nameApp) + " " + glyphDot + " " + esc(m.DisplayName) + "\n\n")
	sb.WriteString(section("خلاصه حساب‌ها") + "\n")
	sb.WriteString(b.summary(m.Key))
	if m.CardStatus == "needs_review" {
		sb.WriteString("\n" + textCardFlagged + "\n")
	}
	sb.WriteString("\n" + quickEntryHint)

	kb := [][]telegram.InlineKeyboardButton{
		{btn(btnBalances, "nav:"+scBal)},
		{btn(btnAdvanced, "nav:"+scAdv)},
	}
	if b.undoLive(st) {
		kb = append(kb, []telegram.InlineKeyboardButton{btn(btnUndo, "undo:"+st.Undo.Group)})
	}
	return view{text: sb.String(), kb: kb}
}

// summary is the one-line-per-member net overview of the main menu.
func (b *Bot) summary(me string) string {
	var sb strings.Builder
	open := 0
	for _, o := range b.others(me) {
		n, err := b.st.NetBalance(me, o.Key)
		if err != nil {
			b.log.Warn("net failed", "err", err.Error())
			continue
		}
		switch {
		case n > 0:
			open++
			sb.WriteString(oweLine(esc(o.DisplayName), money.Toman(n)) + "\n")
		case n < 0:
			open++
			sb.WriteString(owedLine(esc(o.DisplayName), money.Toman(-n)) + "\n")
		default:
			sb.WriteString(evenLine(esc(o.DisplayName)) + "\n")
		}
	}
	if open == 0 {
		return textAllSettled + "\n"
	}
	return sb.String()
}

// ---- balances (§6.2) ----

func (b *Bot) balView(m *store.Member) (view, bool) {
	var sb strings.Builder
	sb.WriteString(title(glyphBrand, nameBalances) + "\n")
	var kb [][]telegram.InlineKeyboardButton
	owedToMe := false
	for _, o := range b.others(m.Key) {
		n, err := b.st.NetBalance(m.Key, o.Key)
		if err != nil {
			return view{}, false
		}
		sb.WriteString("\n")
		switch {
		case n > 0:
			sb.WriteString(oweLine(esc(o.DisplayName), money.Toman(n)) + "\n")
			sb.WriteString(cardLine("", o))
		case n < 0:
			sb.WriteString(owedLine(esc(o.DisplayName), money.Toman(-n)) + "\n")
			owedToMe = true
		default:
			sb.WriteString(evenLine(esc(o.DisplayName)) + "\n")
			continue
		}
		kb = append(kb, []telegram.InlineKeyboardButton{
			btn(settleBtn(o.DisplayName), "nav:"+scBalSettle+":"+o.Key)})
	}
	if owedToMe {
		// One copy of my own card for whoever owes me, instead of one per block.
		sb.WriteString("\n" + cardLine("کارت تو برای دریافت", *m))
	}
	kb = append(kb, navRow(scBal, ""))
	return view{text: strings.TrimRight(sb.String(), "\n"), kb: kb}, true
}

// cardLine renders a member's bank card. Without a label it is the one-liner
// «🏦 <code>number</code>» that sits right under the debt line it belongs to;
// with one, «🏦 label:» heads the number. A card that failed review (or is
// missing) carries the flag.
func cardLine(label string, m store.Member) string {
	flag := ""
	if m.CardStatus == "needs_review" {
		flag = " " + glyphFlag
	}
	switch {
	case m.Card == "" && label == "":
		return glyphCards + " کارت ثبت نشده " + glyphFlag + "\n"
	case m.Card == "":
		return glyphCards + " " + label + ": کارت ثبت نشده " + glyphFlag + "\n"
	case label == "":
		return glyphCards + " <code>" + esc(money.FormatCard(m.Card)) + "</code>" + flag + "\n"
	}
	return glyphCards + " " + label + ":\n<code>" + esc(money.FormatCard(m.Card)) + "</code>" + flag + "\n"
}

// balSettleView asks «کل حساب با X (N تومان) تسویه بشه؟». The amount shown is
// the one frozen in the draft behind the «بله» button.
func (b *Bot) balSettleView(m *store.Member, st *uiState) (view, bool) {
	p, ok := b.pendingPayload(m, st, kindSettle)
	if !ok || !b.isOther(m.Key, st.Arg) {
		return view{}, false
	}
	n := p.Settle[st.Arg]
	if n == 0 {
		return view{}, false
	}
	name := esc(b.displayName(st.Arg))
	var dir string
	if n > 0 {
		dir = youOweLine(name, money.Toman(n))
	} else {
		dir = owedLine(name, money.Toman(-n))
	}
	text := title(glyphSettle, "کل حساب با "+name+" ("+money.Toman(abs64(n))+") تسویه بشه؟") + "\n\n" + dir +
		"\nبعد از تسویه حساب شما صفر میشه."
	return view{text: text, kb: [][]telegram.InlineKeyboardButton{
		{btn(btnYes, "ok:"+st.Pending)},
		navRow(scBalSettle, st.Arg),
	}}, true
}

// ---- advanced menu (§6.3) ----

func (b *Bot) advView() view {
	return view{text: title(glyphAdvanced, nameAdvanced) + "\n\nثبت دستی، تاریخچه، کارت‌ها و تنظیمات", kb: [][]telegram.InlineKeyboardButton{
		{btn(btnAdd, "nav:"+scAdd)},
		{btn(btnHistory, "nav:"+scHist)},
		{btn(btnCards, "nav:"+scCards)},
		{btn(btnSettings, "nav:"+scSet)},
		navRow(scAdv, ""),
	}}
}

func (b *Bot) addPickerView() view {
	return view{
		text: title(glyphQuick, nameAdd) + "\n\nچه حسابی می‌خوای ثبت کنی؟",
		kb: [][]telegram.InlineKeyboardButton{
			{btn(btnSpend, "fl:t:"+flowSpend)},
			{btn(btnOwed, "fl:t:"+flowOwed)},
			{btn(btnOwe, "fl:t:"+flowOwe)},
			navRow(scAdd, ""),
		},
	}
}

// ---- history (§6.3.2) ----

const historyLimit = 10

func (b *Bot) histView(m *store.Member, other string) (view, bool) {
	if other == "" {
		var row []telegram.InlineKeyboardButton
		for _, o := range b.others(m.Key) {
			row = append(row, btn(o.DisplayName, "nav:"+scHist+":"+o.Key))
		}
		return view{
			text: title(glyphHistory, nameHistory) + "\n\nتاریخچه با کی؟",
			kb:   [][]telegram.InlineKeyboardButton{row, navRow(scHist, "")},
		}, true
	}
	if !b.isOther(m.Key, other) {
		return view{}, false
	}
	rows, err := b.st.HistoryBetween(m.Key, other, historyLimit)
	if err != nil {
		b.log.Warn("history failed", "err", err.Error())
		return view{}, false
	}
	carry, err := b.st.PairCarry(m.Key, other)
	if err != nil {
		return view{}, false
	}
	net, err := b.st.NetBalance(m.Key, other)
	if err != nil {
		return view{}, false
	}

	name := esc(b.displayName(other))
	var sb strings.Builder
	sb.WriteString(title(glyphHistory, "تاریخچه با "+name) + "\n")
	if len(rows) == 0 {
		sb.WriteString("\nهنوز حسابی ثبت نشده.\n")
	} else {
		sb.WriteString("<i>(آخرین ۱۰ مورد)</i>\n\n")
		for _, e := range rows {
			sb.WriteString(b.historyLine(e, m.Key) + "\n")
		}
	}
	if carry != 0 {
		// carry > 0: I owed the other member before the retained window.
		if carry > 0 {
			sb.WriteString("\nمانده از قبل: تو " + money.Toman(carry) + " به " + name + " بدهکار بودی\n")
		} else {
			sb.WriteString("\nمانده از قبل: " + name + " " + money.Toman(-carry) + " به تو بدهکار بود\n")
		}
	}
	sb.WriteString("\n" + section("جمع حساب") + "\n")
	switch {
	case net > 0:
		sb.WriteString(youOweLine(name, money.Toman(net)))
	case net < 0:
		sb.WriteString(owedLine(name, money.Toman(-net)))
	default:
		sb.WriteString(glyphSettled + " حساب صافه")
	}
	return view{text: sb.String(), kb: [][]telegram.InlineKeyboardButton{navRow(scHist, other)}}, true
}

// historyLine is one history row from my point of view:
// «۱۴۰۵/۰۹/۰۷ — عرفان به تو ۲۰۰٬۰۰۰ — بستنی (ثبت: تو)».
func (b *Bot) historyLine(e store.Entry, me string) string {
	day := jalali.FormatTime(e.CreatedAt.In(b.cfg.Location))
	if e.Reason == store.SettleReason {
		return day + " — " + glyphSettle + " تسویه کامل — " + money.Format(e.Amount)
	}
	s := day + " — " + b.nameFor(e.Debtor, me) + " به " + b.nameFor(e.Creditor, me) + " " + money.Format(e.Amount)
	if e.Reason != "" && e.Reason != dashReason {
		s += " — " + esc(e.Reason)
	}
	return s + " (ثبت: " + b.nameFor(e.CreatedBy, me) + ")"
}

// ---- cards (§6.3.3) ----

func (b *Bot) cardsView(m *store.Member) view {
	var sb strings.Builder
	sb.WriteString(title(glyphCards, nameCards) + "\n")
	for _, x := range b.snapshot() {
		sb.WriteString("\n" + esc(x.DisplayName))
		if x.Key == m.Key {
			sb.WriteString(" (تو)")
		}
		switch {
		case x.Card == "":
			sb.WriteString(" " + glyphFlag + "\nکارت ثبت نشده\n")
		case x.CardStatus == "needs_review":
			sb.WriteString(" " + glyphFlag + "\n<code>" + esc(money.FormatCard(x.Card)) + "</code>\n")
		default:
			sb.WriteString("\n<code>" + esc(money.FormatCard(x.Card)) + "</code>\n")
		}
	}
	return view{text: strings.TrimRight(sb.String(), "\n"), kb: [][]telegram.InlineKeyboardButton{navRow(scCards, "")}}
}

// ---- settings (§6.3.4) ----

func (b *Bot) settingsView(st *uiState) view {
	text := title(glyphSettings, nameSettings) + "\n\nشماره کارتت رو اینجا عوض کن؛ همه اعضا همین شماره رو برای واریز می‌بینن."
	if st.Hint != "" {
		text += "\n\n" + st.Hint
	}
	return view{text: text, kb: [][]telegram.InlineKeyboardButton{
		{btn(btnEditCard, "nav:"+scSetCard)},
		navRow(scSet, ""),
	}}
}

func (b *Bot) setCardView(m *store.Member, st *uiState) view {
	var sb strings.Builder
	sb.WriteString(title(glyphEdit, nameEditCard) + "\n\n")
	if m.Card != "" {
		sb.WriteString("کارت فعلی:\n<code>" + esc(money.FormatCard(m.Card)) + "</code>\n\n")
	}
	sb.WriteString("شماره کارت ۱۶ رقمی جدیدت رو بفرست.")
	if st.Err != "" {
		sb.WriteString("\n\n" + glyphFlag + " " + esc(st.Err))
	}
	return view{text: sb.String(), kb: [][]telegram.InlineKeyboardButton{navRow(scSetCard, "")}}
}

// ---- notices ----

// unintView is U1: «متوجه نشدم», one specific hint and an example.
func (b *Bot) unintView(st *uiState) view {
	return view{text: st.Hint, kb: [][]telegram.InlineKeyboardButton{homeRow()}}
}

const unintExample = "دوباره بنویس، مثلاً: «عرفان به من ۲۰۰ بستنی»"

// unintText composes the U1 body around the parser's one-line hint.
func unintText(hint string) string {
	hint = strings.TrimSpace(hint)
	if strings.Contains(hint, "مثلاً") { // already a complete card
		if !strings.HasPrefix(hint, glyphUnint) {
			hint = glyphUnint + " " + hint
		}
		return esc(hint)
	}
	var sb strings.Builder
	sb.WriteString(title(glyphUnint, "متوجه نشدم") + "\n")
	if hint != "" && !strings.Contains(hint, "متوجه نشدم") {
		sb.WriteString(esc(hint) + "\n")
	}
	sb.WriteString("\n" + unintExample)
	return sb.String()
}

// ---- weekly reminder (§10) ----

// debtsOf lists everybody me owes, with the amount, in member-key order so
// the screen stays stable.
func (b *Bot) debtsOf(me string) []debt {
	var out []debt
	for _, o := range b.others(me) {
		n, err := b.st.NetBalance(me, o.Key)
		if err == nil && n > 0 {
			out = append(out, debt{to: o, amount: n})
		}
	}
	return out
}

type debt struct {
	to     store.Member
	amount int64
}

func (b *Bot) reminderView(m *store.Member) (view, bool) {
	debts := b.debtsOf(m.Key)
	if len(debts) == 0 {
		return view{}, false
	}
	var sb strings.Builder
	var kb [][]telegram.InlineKeyboardButton
	sb.WriteString(title(glyphReminder, nameReminder) + "\n")
	for _, d := range debts {
		sb.WriteString("\n" + oweLine(esc(d.to.DisplayName), money.Toman(d.amount)) + "\n")
		sb.WriteString(cardLine("", d.to))
		kb = append(kb, []telegram.InlineKeyboardButton{
			btn(settleBtn(d.to.DisplayName), "nav:"+scBalSettle+":"+d.to.Key)})
	}
	kb = append(kb, homeRow())
	return view{text: strings.TrimRight(sb.String(), "\n"), kb: kb}, true
}

func abs64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
