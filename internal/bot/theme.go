package bot

import "strings"

// The bot's visual language lives here and nowhere else. Shape carries the
// meaning, colour only the direction of money:
//
//	🔹 somebody owes me      🔸 I owe somebody      ▫️ nothing is open
//
// Section headers are a thin bar («▍<b>…</b>»), never an emoji. Every glyph,
// recurring button label and title is a constant below, so a restyle is one
// file; theme_test.go fails the build if an old-style emoji creeps back into
// any non-test file of the package.

// ---- glyphs ----

const (
	glyphBrand    = "🪙"
	glyphBar      = "▍"
	glyphOwed     = "🔹"  // somebody owes me
	glyphOwe      = "🔸"  // I owe somebody
	glyphSettled  = "▫️" // nothing open
	glyphQuick    = "🖋"
	glyphAdvanced = "🗂"
	glyphHistory  = "🗓"
	glyphCards    = "🏦"
	glyphSettings = "🎛"
	glyphEdit     = "✎"
	glyphUndo     = "↺"
	glyphBack     = "↩︎" // ↩︎ with the text-style selector, so it never turns into a colour emoji
	glyphHome     = "⌂"
	glyphOK       = "✓"
	glyphNo       = "✕"
	glyphNext     = "◂"
	glyphSettle   = "🤝"
	glyphFlag     = "⚑" // needs a second look: a card that failed review, an input error
	glyphReceipt  = "🧾"
	glyphSpend    = "🛍"
	glyphClarify  = "🧭"
	glyphUnint    = "🧩"
	glyphBanner   = "🛎"
	glyphReminder = "⏳"
	glyphLock     = "🔒"
	glyphOn       = "◉"
	glyphOff      = "○"
	glyphSplit    = "➗"
	glyphBullet   = "•"
	glyphDot      = "·"
)

// arrow joins a before and an after («۱۲۰٬۰۰۰ ← ۳۶۶٬۶۶۷»); in right-to-left
// text it points the way the sentence reads.
const arrow = " ← "

// ---- names of the screens and the buttons that lead to them ----

const (
	nameApp      = "حیساب بات"
	nameBalances = "موجودی و بدهی‌ها"
	nameAdvanced = "جزئیات پیشرفته"
	nameAdd      = "ثبت حساب"
	nameHistory  = "تاریخچه حساب‌ها"
	nameCards    = "شماره کارت‌ها"
	nameSettings = "تنظیمات"
	nameEditCard = "تغییر شماره کارت"
	nameReminder = "یادآوری هفتگی"
	nameSpend    = "من خرج کردم"
	nameOwed     = "کسی به من بدهکاره"
	nameOwe      = "من به کسی بدهکارم"
)

// ---- recurring button labels ----

const (
	btnBack     = glyphBack + " بازگشت"
	btnHome     = glyphHome + " منوی اصلی"
	btnConfirm  = glyphOK + " تایید"
	btnCancel   = glyphNo + " لغو"
	btnYes      = glyphOK + " بله"
	btnContinue = "ادامه " + glyphNext
	btnNoReason = "بدون توضیح"

	btnBalances = glyphBrand + " " + nameBalances
	btnAdvanced = glyphAdvanced + " " + nameAdvanced
	btnUndo     = glyphUndo + " لغو آخرین ثبت"

	btnAdd      = glyphQuick + " " + nameAdd
	btnHistory  = glyphHistory + " " + nameHistory
	btnCards    = glyphCards + " " + nameCards
	btnSettings = glyphSettings + " " + nameSettings
	btnEditCard = glyphEdit + " " + nameEditCard + " من"

	btnSpend = glyphSpend + " " + nameSpend
	btnOwed  = glyphOwed + " " + nameOwed
	btnOwe   = glyphOwe + " " + nameOwe
)

// settleBtn is «🤝 با NAME تسویه کردم» (name is plain text, not HTML).
func settleBtn(name string) string { return glyphSettle + " با " + name + " تسویه کردم" }

// toggleBtn is one participant button: «◉ NAME» selected, «○ NAME» not.
func toggleBtn(on bool, label string) string {
	if on {
		return glyphOn + " " + label
	}
	return glyphOff + " " + label
}

// ---- titles and section headers ----

// title is a screen's heading: its glyph and the name in bold.
func title(glyph, name string) string { return glyph + " <b>" + name + "</b>" }

// section is a thin-bar header: «▍<b>name</b>».
func section(name string) string { return glyphBar + "<b>" + name + "</b>" }

// ---- toasts, notices and fixed lines ----

const (
	toastConfirmed   = "ثبت شد " + glyphOK
	toastSettled     = "تسویه شد " + glyphOK
	toastCancelled   = "لغو شد"
	toastUndone      = glyphUndo + " لغو شد"
	toastStaleMenu   = "این منو قدیمیه"
	toastExpired     = "این مورد منقضی شده"
	toastInvalid     = "نامعتبر"
	toastInternal    = "خطای داخلی"
	toastNoOpenPair  = "حسابی بین شما باز نیست"
	toastNeedPartner = "حداقل یک نفر دیگه رو انتخاب کن"

	noticeNoOpen     = glyphSettled + " حسابی باز نیست"
	noticeNoOpenPair = glyphSettled + " " + toastNoOpenPair
	noticeCardSaved  = glyphOK + " شماره کارتت ذخیره شد"

	textAccessDenied = glyphLock + " دسترسی نداری"
	textTextOnly     = "<i>فقط متن، لطفاً</i>"
	textCardFlagged  = glyphFlag + " شماره کارتت معتبر به نظر نمیرسه، از تنظیمات اصلاحش کن"

	textAllSettled = glyphSettled + " با هیچکس حساب باز نداری"

	textAnnounce = glyphBrand + " <b>نسخه ۳ " + nameApp + " آماده‌ست</b>\n\nبرای شروع /start رو بزن."
)

// quickEntryHint is the one-line pointer at the bottom of the main menu.
const quickEntryHint = glyphQuick + " ثبت سریع: <i>فقط بنویس، مثلاً «عرفان به من ۲۰۰ بستنی»</i>"

// ---- direction lines ----
//
// The same three sentences appear on the main menu, the balances screen, the
// settle question and the history total, so they are built in one place.
// name must already be HTML-escaped; amount is the formatted «N تومان».

// oweLine: I owe name.
func oweLine(name, amount string) string {
	return glyphOwe + " به " + name + " " + amount + " بدهکاری"
}

// owedLine: name owes me.
func owedLine(name, amount string) string {
	return glyphOwed + " " + name + " " + amount + " بهت بدهکاره"
}

// evenLine: nothing open with name.
func evenLine(name string) string { return glyphSettled + " با " + name + " حساب صافه" }

// youOweLine is oweLine in the second-person word order the settle question
// and the history total use («تو ۱۰۰ به ممد بدهکاری»).
func youOweLine(name, amount string) string {
	return glyphOwe + " تو " + amount + " به " + name + " بدهکاری"
}

// dirGlyph picks the direction glyph: owedToMe true is «🔹», false is «🔸».
func dirGlyph(owedToMe bool) string {
	if owedToMe {
		return glyphOwed
	}
	return glyphOwe
}

// restyleOption maps the parser's literal clarification button labels onto
// the bot's palette: a leading green circle becomes «🔹», a red one «🔸». The
// text after it is the parser's and stays untouched; labels that already use
// the new glyphs (or none, like «➗ …») pass through.
func restyleOption(label string) string {
	switch {
	case strings.HasPrefix(label, parserGreen):
		return glyphOwed + strings.TrimPrefix(label, parserGreen)
	case strings.HasPrefix(label, parserRed):
		return glyphOwe + strings.TrimPrefix(label, parserRed)
	}
	return label
}

// The parser's own direction glyphs, spelled as escapes so that no retired
// emoji appears literally anywhere in the package (theme_test.go greps for
// them).
const (
	parserGreen = "\U0001F7E2" // green circle
	parserRed   = "\U0001F534" // red circle
)
