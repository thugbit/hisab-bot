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
// below is static (no navigation stack), so «🔙 بازگشت» is always the same
// place no matter how the user got there.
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
	scUnint = "unint" // «🤔 متوجه نشدم» card U1
	scNote  = "note"  // a short notice card with only «🏠 منوی اصلی»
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

// parentOf is the screen «🔙 بازگشت» leads to. A member's history hangs off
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

// navRow is the «🔙 بازگشت» (and, two levels down, «🏠 منوی اصلی») row.
func navRow(screen, arg string) []telegram.InlineKeyboardButton {
	row := []telegram.InlineKeyboardButton{btn("🔙 بازگشت", "nav:"+parentOf(screen, arg))}
	if depth(screen, arg) >= 2 {
		row = append(row, btn("🏠 منوی اصلی", "nav:home"))
	}
	return row
}

func homeRow() []telegram.InlineKeyboardButton {
	return []telegram.InlineKeyboardButton{btn("🏠 منوی اصلی", "nav:home")}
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
	sb.WriteString("<b>🧮 حیساب بات</b>\n")
	sb.WriteString("👤 " + esc(m.DisplayName) + "\n\n")
	sb.WriteString("<b>📊 خلاصه حساب‌ها</b>\n")
	sb.WriteString(b.summary(m.Key))
	if m.CardStatus == "needs_review" {
		sb.WriteString("\n⚠️ شماره کارتت معتبر به نظر نمیرسه، از تنظیمات اصلاحش کن\n")
	}
	sb.WriteString("\n✍️ ثبت سریع: فقط بنویس، مثلاً «عرفان به من ۲۰۰ بستنی»")

	kb := [][]telegram.InlineKeyboardButton{
		{btn("💰 موجودی و بدهی‌ها", "nav:"+scBal)},
		{btn("🧰 جزئیات پیشرفته", "nav:"+scAdv)},
	}
	if b.undoLive(st) {
		kb = append(kb, []telegram.InlineKeyboardButton{btn("↩️ لغو آخرین ثبت", "undo:"+st.Undo.Group)})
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
			sb.WriteString("🔴 به " + esc(o.DisplayName) + " " + money.Toman(n) + " بدهکاری\n")
		case n < 0:
			open++
			sb.WriteString("🟢 " + esc(o.DisplayName) + " " + money.Toman(-n) + " بهت بدهکاره\n")
		default:
			sb.WriteString("✅ با " + esc(o.DisplayName) + " حساب صافه\n")
		}
	}
	if open == 0 {
		return "✅ با هیچکس حساب باز نداری\n"
	}
	return sb.String()
}

// ---- balances (§6.2) ----

func (b *Bot) balView(m *store.Member) (view, bool) {
	var sb strings.Builder
	sb.WriteString("<b>💰 موجودی و بدهی‌ها</b>\n")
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
			sb.WriteString("🔴 به " + esc(o.DisplayName) + " " + money.Toman(n) + " بدهکاری\n")
			sb.WriteString(cardLine("کارت "+esc(o.DisplayName), o))
		case n < 0:
			sb.WriteString("🟢 " + esc(o.DisplayName) + " " + money.Toman(-n) + " بهت بدهکاره\n")
			owedToMe = true
		default:
			sb.WriteString("✅ با " + esc(o.DisplayName) + " حساب صافه\n")
			continue
		}
		kb = append(kb, []telegram.InlineKeyboardButton{
			btn("✅ با "+o.DisplayName+" تسویه کردم", "nav:"+scBalSettle+":"+o.Key)})
	}
	if owedToMe {
		// One copy of my own card for whoever owes me, instead of one per block.
		sb.WriteString("\n" + cardLine("کارت تو برای دریافت", *m))
	}
	kb = append(kb, navRow(scBal, ""))
	return view{text: sb.String(), kb: kb}, true
}

// cardLine renders «💳 label: <code>number</code>» with the review flag.
func cardLine(label string, m store.Member) string {
	if m.Card == "" {
		return "💳 " + label + ": کارت ثبت نشده ⚠️\n"
	}
	s := "💳 " + label + ":\n<code>" + esc(money.FormatCard(m.Card)) + "</code>"
	if m.CardStatus == "needs_review" {
		s += " ⚠️"
	}
	return s + "\n"
}

// balSettleView asks «کل حساب با X (N تومان) تسویه بشه؟». The amount shown is
// the one frozen in the draft behind the «✅ بله» button.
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
		dir = "🔴 تو " + money.Toman(n) + " به " + name + " بدهکاری"
	} else {
		dir = "🟢 " + name + " " + money.Toman(-n) + " بهت بدهکاره"
	}
	text := "<b>کل حساب با " + name + " (" + money.Toman(abs64(n)) + ") تسویه بشه؟</b>\n\n" + dir +
		"\nبعد از تسویه حساب شما صفر میشه."
	return view{text: text, kb: [][]telegram.InlineKeyboardButton{
		{btn("✅ بله", "ok:"+st.Pending)},
		navRow(scBalSettle, st.Arg),
	}}, true
}

// ---- advanced menu (§6.3) ----

func (b *Bot) advView() view {
	return view{text: "<b>🧰 جزئیات پیشرفته</b>\n\nثبت دستی، تاریخچه، کارت‌ها و تنظیمات", kb: [][]telegram.InlineKeyboardButton{
		{btn("➕ ثبت حساب", "nav:"+scAdd)},
		{btn("📜 تاریخچه حساب‌ها", "nav:"+scHist)},
		{btn("💳 شماره کارت‌ها", "nav:"+scCards)},
		{btn("⚙️ تنظیمات", "nav:"+scSet)},
		navRow(scAdv, ""),
	}}
}

func (b *Bot) addPickerView() view {
	return view{
		text: "<b>➕ ثبت حساب</b>\n\nچه حسابی می‌خوای ثبت کنی؟",
		kb: [][]telegram.InlineKeyboardButton{
			{btn("💸 من خرج کردم", "fl:t:"+flowSpend)},
			{btn("🟢 کسی به من بدهکاره", "fl:t:"+flowOwed)},
			{btn("🔴 من به کسی بدهکارم", "fl:t:"+flowOwe)},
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
			text: "<b>📜 تاریخچه حساب‌ها</b>\n\nتاریخچه با کی؟",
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
	sb.WriteString("<b>📜 تاریخچه با " + name + "</b>\n")
	if len(rows) == 0 {
		sb.WriteString("\nهنوز حسابی ثبت نشده.\n")
	} else {
		sb.WriteString("(آخرین ۱۰ مورد)\n\n")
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
	sb.WriteString("\n")
	switch {
	case net > 0:
		sb.WriteString("<b>جمع حساب:</b> 🔴 تو " + money.Toman(net) + " به " + name + " بدهکاری")
	case net < 0:
		sb.WriteString("<b>جمع حساب:</b> 🟢 " + name + " " + money.Toman(-net) + " بهت بدهکاره")
	default:
		sb.WriteString("<b>جمع حساب:</b> ✅ حساب صافه")
	}
	return view{text: sb.String(), kb: [][]telegram.InlineKeyboardButton{navRow(scHist, other)}}, true
}

// historyLine is one history row from my point of view:
// «۱۴۰۵/۰۹/۰۷ — عرفان به تو ۲۰۰٬۰۰۰ — بستنی (ثبت: تو)».
func (b *Bot) historyLine(e store.Entry, me string) string {
	day := jalali.FormatTime(e.CreatedAt.In(b.cfg.Location))
	if e.Reason == store.SettleReason {
		return day + " — ✅ تسویه کامل — " + money.Format(e.Amount)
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
	sb.WriteString("<b>💳 شماره کارت‌ها</b>\n")
	for _, x := range b.snapshot() {
		sb.WriteString("\n" + esc(x.DisplayName))
		if x.Key == m.Key {
			sb.WriteString(" (تو)")
		}
		switch {
		case x.Card == "":
			sb.WriteString(" ⚠️\nکارت ثبت نشده\n")
		case x.CardStatus == "needs_review":
			sb.WriteString(" ⚠️\n<code>" + esc(money.FormatCard(x.Card)) + "</code>\n")
		default:
			sb.WriteString("\n<code>" + esc(money.FormatCard(x.Card)) + "</code>\n")
		}
	}
	return view{text: sb.String(), kb: [][]telegram.InlineKeyboardButton{navRow(scCards, "")}}
}

// ---- settings (§6.3.4) ----

func (b *Bot) settingsView(st *uiState) view {
	text := "<b>⚙️ تنظیمات</b>\n\nشماره کارتت رو اینجا عوض کن؛ همه اعضا همین شماره رو برای واریز می‌بینن."
	if st.Hint != "" {
		text += "\n\n" + st.Hint
	}
	return view{text: text, kb: [][]telegram.InlineKeyboardButton{
		{btn("✏️ تغییر شماره کارت من", "nav:"+scSetCard)},
		navRow(scSet, ""),
	}}
}

func (b *Bot) setCardView(m *store.Member, st *uiState) view {
	var sb strings.Builder
	sb.WriteString("<b>✏️ تغییر شماره کارت</b>\n\n")
	if m.Card != "" {
		sb.WriteString("کارت فعلی:\n<code>" + esc(money.FormatCard(m.Card)) + "</code>\n\n")
	}
	sb.WriteString("شماره کارت ۱۶ رقمی جدیدت رو بفرست.")
	if st.Err != "" {
		sb.WriteString("\n\n⚠️ " + esc(st.Err))
	}
	return view{text: sb.String(), kb: [][]telegram.InlineKeyboardButton{navRow(scSetCard, "")}}
}

// ---- notices ----

// unintView is U1: «🤔 متوجه نشدم», one specific hint and an example.
func (b *Bot) unintView(st *uiState) view {
	return view{text: st.Hint, kb: [][]telegram.InlineKeyboardButton{homeRow()}}
}

const unintExample = "دوباره بنویس، مثلاً: «عرفان به من ۲۰۰ بستنی»"

// unintText composes the U1 body around the parser's one-line hint.
func unintText(hint string) string {
	hint = strings.TrimSpace(hint)
	if strings.Contains(hint, "مثلاً") { // already a complete card
		if !strings.HasPrefix(hint, "🤔") {
			hint = "🤔 " + hint
		}
		return esc(hint)
	}
	var sb strings.Builder
	sb.WriteString("<b>🤔 متوجه نشدم</b>\n")
	if hint != "" && !strings.Contains(hint, "متوجه نشدم") {
		sb.WriteString(esc(hint) + "\n")
	}
	sb.WriteString("\n" + unintExample)
	return sb.String()
}

// ---- weekly reminder (§10) ----

// debtsOf lists what me owes, with the creditor, largest first not required:
// member-key order keeps the screen stable.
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
	if len(debts) == 1 {
		d := debts[0]
		sb.WriteString("<b>⏰ یادآوری هفتگی:</b> به " + esc(d.to.DisplayName) + " " + money.Toman(d.amount) + " بدهکاری\n")
		sb.WriteString(cardLine("کارت "+esc(d.to.DisplayName), d.to))
	} else {
		sb.WriteString("<b>⏰ یادآوری هفتگی:</b>\n")
		for _, d := range debts {
			sb.WriteString("\nبه " + esc(d.to.DisplayName) + " " + money.Toman(d.amount) + " بدهکاری\n")
			sb.WriteString(cardLine("کارت "+esc(d.to.DisplayName), d.to))
		}
	}
	for _, d := range debts {
		kb = append(kb, []telegram.InlineKeyboardButton{
			btn("✅ با "+d.to.DisplayName+" تسویه کردم", "nav:"+scBalSettle+":"+d.to.Key)})
	}
	kb = append(kb, homeRow())
	return view{text: sb.String(), kb: kb}, true
}

func abs64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}
