package parser

import (
	"strings"
	"unicode"
)

// Persian hint lines for unintelligible results (§8.9). Each is ONE short,
// specific line: the bot layer adds the «🤔 متوجه نشدم» header and the
// example sentence around it, so a hint must not repeat either.
const (
	hintTooLong         = "پیام خیلی طولانیه؛ کوتاه‌تر بنویس (هر حساب یک جمله)"
	hintQuestion        = "برای دیدن حساب‌ها از منو استفاده کن"
	hintAccess          = "فقط حساب‌هایی که خودت توشون هستی رو میتونی ثبت کنی"
	hintUnknownName     = "این اسم رو نمیشناسم: " // + the word as the user wrote it
	hintNegation        = "جمله‌ی منفی (نیست، ندارم، نکردم) رو نمیفهمم؛ ساده و مثبت بنویس"
	hintUnsupported     = "حذف و ویرایش پشتیبانی نمیشه؛ فقط ثبت حساب و تسویه"
	hintGreeting        = "اینجا فقط حساب ثبت میشه، نه گپ"
	hintMissingAmount   = "مبلغ رو ننوشتی"
	hintMissingPerson   = "اسم طرف حساب رو ننوشتی"
	hintMultipleAmounts = "چند مبلغ نوشتی؛ برای هر نفر فقط یک مبلغ بنویس"
	hintSelfDebt        = "حساب با خودت نمیشه ثبت کرد"
	hintInvalidAmount   = "مبلغ باید بیشتر از صفر باشه"
	hintNegative        = "مبلغ نمیتونه منفی باشه"
	hintExceedsMax      = "مبلغ خیلی زیاده"
	hintTotalMismatch   = "مبلغ کل با سهم هر نفر جور نیست"
	hintAmbiguous       = "جمله رو کامل‌تر و واضح‌تر بنویس"
	hintConflict        = "جمله دو برداشت متفاوت داره؛ هر حساب رو جدا بنویس"
	hintNoDirection     = "مشخص نیست کی به کی بدهکاره؛ «به من» یا «بدهکارم» رو اضافه کن"
	hintNoAccess        = "⛔️ دسترسی نداری" // non-whitelisted sender (§3.1)
)

// unknownNameHint echoes the user's word safely: first whitespace-separated
// field only, printable runes only, so the hint always stays one clean line.
func unknownNameHint(name string) string {
	clean := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, name)
	if f := strings.Fields(clean); len(f) > 0 {
		clean = f[0]
	} else {
		clean = ""
	}
	if clean == "" {
		return strings.TrimSuffix(hintUnknownName, ": ")
	}
	return hintUnknownName + clean
}
