package bot

import (
	"strings"

	"github.com/thugbit/hisab-bot/internal/jalali"
	"github.com/thugbit/hisab-bot/internal/money"
	"github.com/thugbit/hisab-bot/internal/parser"
	"github.com/thugbit/hisab-bot/internal/store"
	"github.com/thugbit/hisab-bot/internal/telegram"
)

// This file is the Persian copy and the card layouts. Keeping it in one place
// makes it obvious that nothing here decides anything: text in, string out.

func (b *Bot) homeText(key string) string {
	name := b.displayName(key)
	return "سلام " + name + " 👋\n\n" +
		"هر حساب رو در یک جمله بنویس، مثلاً:\n" +
		"«عرفان ۲۰۰ ناهار» یا «ممد به من ۵۰ تومن بدهکاره»\n\n" +
		"اینجا فقط حساب‌های خودت رو می‌بینی."
}

func homeKeyboard() [][]telegram.InlineKeyboardButton {
	return [][]telegram.InlineKeyboardButton{
		{{Text: "📊 مانده حساب", CallbackData: "nav:bal"}, {Text: "📋 تاریخچه", CallbackData: "nav:hist"}},
		{{Text: "✅ تسویه", CallbackData: "nav:settle"}, {Text: "🃏 کارت‌ها", CallbackData: "nav:cards"}},
		{{Text: "❓ راهنما", CallbackData: "nav:help"}},
	}
}

func backKeyboard() [][]telegram.InlineKeyboardButton {
	return [][]telegram.InlineKeyboardButton{{{Text: "⬅️ بازگشت", CallbackData: "nav:home"}}}
}

func (b *Bot) helpText() string {
	return "❓ راهنما\n\n" +
		"• بدهی: «عرفان ۲۰۰ ناهار» یا «ممد ۵۰ تومان به من بدهکاره»\n" +
		"• سهم: «۶۰۰ بین من و عرفان» یا «نفری ۳۰۰ ممد»\n" +
		"• تسویه: «تسویه با عرفان» یا از منوی تسویه\n" +
		"• اعداد را با یا بدون جداکننده بنویس؛ زیر ۱۰٬۰۰۰ در رقم، ×۱۰۰۰ حساب می‌شود\n" +
		"• هر حساب یک جمله باشد (حداکثر ۱۵۰ کاراکتر)\n" +
		"• بعد از نوشتن، کارت تأیید می‌آید؛ با «تأیید» ثبت می‌شود\n\n" +
		"⏳ کارت‌های تأیید ۱۰ دقیقه معتبرند.\n" +
		"🗄 تاریخچه ۶۰ روز نگه داشته می‌شود."
}

func (b *Bot) balanceText(key string) (string, error) {
	bs, err := b.st.PairBalances(key)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	sb.WriteString("📊 ماندهٔ حساب — " + b.displayName(key) + "\n\n")
	if len(bs) == 0 {
		sb.WriteString("✅ حسابی باز نیست.\n")
	} else {
		for _, p := range bs {
			if p.Debtor == key {
				sb.WriteString("🔻 تو " + money.Toman(p.Net) + " به " + b.displayName(p.Creditor) + " بدهکاری\n")
			} else {
				sb.WriteString("🔺 " + b.displayName(p.Debtor) + " " + money.Toman(p.Net) + " به تو بدهکاره\n")
			}
		}
	}
	sb.WriteString("\n———\nفقط جفت‌های خودت نمایش داده می‌شود.")
	return sb.String(), nil
}

func (b *Bot) historyText(key string) (string, error) {
	rows, err := b.st.HistoryFor(key, historyLimit)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	sb.WriteString("📋 تاریخچه — " + b.displayName(key) + "\n")
	sb.WriteString("(فقط ۶۰ روز اخیر)\n\n")
	if len(rows) == 0 {
		sb.WriteString("هنوز حسابی ثبت نشده.\n")
		return sb.String(), nil
	}
	for _, e := range rows {
		day := jalali.FormatTime(e.CreatedAt.In(b.cfg.Location))
		sb.WriteString(day + " • " + b.entryLine(e, key) + "\n")
	}
	return sb.String(), nil
}

const historyLimit = 10

// entryLine renders one history row from my point of view, so a row always
// names exactly one direction that involves me.
func (b *Bot) entryLine(e store.Entry, me string) string {
	amt := money.Toman(e.Amount)
	var s string
	switch {
	case e.Debtor == e.Creditor:
		s = "—"
	case e.Debtor == me:
		s = "تو ← " + b.displayName(e.Creditor) + " : " + amt
	case e.Creditor == me:
		s = b.displayName(e.Debtor) + " ← تو : " + amt
	default:
		s = b.displayName(e.Debtor) + " ← " + b.displayName(e.Creditor) + " : " + amt
	}
	if e.Reason != "" && e.Reason != dashReason {
		s += " (" + e.Reason + ")"
	}
	return s
}

const dashReason = "—"

func (b *Bot) cardsText() string {
	var sb strings.Builder
	sb.WriteString("🃏 کارت‌های بانکی\n\n")
	for _, m := range b.snapshot() {
		sb.WriteString(m.DisplayName + "\n")
		switch m.CardStatus {
		case "missing":
			sb.WriteString("   ⚠️ کارتی ثبت نشده\n")
		case "needs_review":
			sb.WriteString("   " + maskCard(m.Card) + "  ⚠️ بررسی نشده\n")
		default:
			sb.WriteString("   " + maskCard(m.Card) + "\n")
		}
		sb.WriteString("\n")
	}
	sb.WriteString("برای اصلاح کارت، به مدیر پیام بده.")
	return sb.String()
}

// maskCard groups a card number into fours for readability. It is not a
// secrecy measure: cards are visible to all three members by design.
func maskCard(c string) string {
	d := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, c)
	if d == "" {
		return "—"
	}
	var sb strings.Builder
	for i, r := range d {
		if i > 0 && i%4 == 0 {
			sb.WriteByte(' ')
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

// settleListText lists my own outstanding pairs, each with a button.
func (b *Bot) settleListText(key string) (string, error) {
	bs, err := b.st.PairBalances(key)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	sb.WriteString("✅ تسویه — " + b.displayName(key) + "\n\n")
	if len(bs) == 0 {
		sb.WriteString("✅ حسابی باز نیست.\n")
		return sb.String(), nil
	}
	for _, p := range bs {
		sb.WriteString(pairSentence(b, key, p) + "\n")
	}
	sb.WriteString("\n «تسویه کردم» کل مبلغِ آن جفت را صفر می‌کند.")
	return sb.String(), nil
}

func pairSentence(b *Bot, me string, p store.Balance) string {
	if p.Debtor == me {
		return "تو " + money.Toman(p.Net) + " به " + b.displayName(p.Creditor) + " بدهکاری"
	}
	return b.displayName(p.Debtor) + " " + money.Toman(p.Net) + " به تو بدهکاره"
}

func (b *Bot) settleConfirmText(me, other string) (string, error) {
	n, err := b.st.NetBalance(me, other)
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "✅ حساب تو با " + b.displayName(other) + " باز نیست.", nil
	}
	amt := n
	dir := b.displayName(other) + " " + money.Toman(amt) + " به تو بدهکاره"
	if n < 0 {
		amt = -n
		dir = "تو " + money.Toman(amt) + " به " + b.displayName(other) + " بدهکاری"
	}
	return "✅ تسویه با " + b.displayName(other) + "\n\n" + dir + "\n\n" +
		"با تأیید، کل " + money.Toman(amt) + " صفر می‌شود و در تاریخچه «تسویه» ثبت خواهد شد.", nil
}

// confirmText lays out the §8.10 confirmation card from the parser's view.
// creator is rendered as «تو»: the card is always shown in their own chat.
func (b *Bot) confirmText(res parser.Result, creator string) string {
	name := func(key string) string { return b.nameFor(key, creator) }
	var sb strings.Builder
	sb.WriteString("🧾 بررسی و تأیید\n\n")
	for i, g := range res.Groups {
		sb.WriteString("🔸 " + g.Label + "\n")
		for _, l := range b.groupLines(res, g) {
			sb.WriteString("   " + name(l.Debtor) + " ← " + name(l.Creditor) +
				" : " + money.Toman(l.Amount) + "\n")
		}
		lines := b.groupLines(res, g)
		if g.Total > 0 && len(lines) > 1 {
			sb.WriteString("   کل: " + money.Toman(g.Total) + "\n")
		}
		if g.Share > 0 {
			per := "   سهم هر نفر: " + money.Toman(g.Share)
			if g.PerPerson {
				per += " (نفری)"
			}
			sb.WriteString(per + "\n")
		}
		if g.Reason != "" && g.Reason != dashReason {
			sb.WriteString("   دلیل: " + g.Reason + "\n")
		}
		if g.Note != "" {
			sb.WriteString("   * " + g.Note + "\n")
		}
		if i < len(res.Groups)-1 {
			sb.WriteString("\n")
		}
	}
	for _, n := range res.Notes {
		sb.WriteString("* " + n + "\n")
	}
	sb.WriteString("\n———\n⏳ تا ۱۰ دقیقه وقت داری.")
	return sb.String()
}

func (b *Bot) groupLines(res parser.Result, g parser.GroupView) []parser.Line {
	var out []parser.Line
	for _, i := range g.LineIdx {
		if i >= 0 && i < len(res.Lines) {
			out = append(out, res.Lines[i])
		}
	}
	return out
}

func confirmKeyboard(draftID string) [][]telegram.InlineKeyboardButton {
	return [][]telegram.InlineKeyboardButton{
		{{Text: "✅ تأیید", CallbackData: "conf:" + draftID}},
		{{Text: "❌ انصراف", CallbackData: "cncl:" + draftID}},
	}
}
