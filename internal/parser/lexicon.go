package parser

// Lexicon tables for tagging (§8.2–§8.5). All words are in normalised form.

var (
	// selfWords resolve to the sender.
	selfWords = map[string]bool{"من": true, "خودم": true, "خود": true}

	// dirToMeWords are «به من» in its attached spellings.
	dirToMeWords = map[string]bool{"به من": true}

	// prepWords are prepositions that take a member object.
	prepTo   = map[string]bool{"به": true}
	prepFrom = map[string]bool{"از": true}
	prepFor  = map[string]bool{"برای": true, "واسه": true, "بابت": true, "جای": true}
	prepWith = map[string]bool{"با": true}

	// conjWords join segments or participants.
	conjWords = map[string]bool{"و": true, "يا": true}

	// verbGive: the sender gives to X → X owes me (§8.2).
	verbGive = map[string]bool{
		"دادم": true, "قرض دادم": true, "ریختم": true, "ريختم": true,
		"کارت به کارت کردم": true, "پرداختم": true, "پول دادم": true,
	}
	// verbReceive: the sender receives from X → I owe X.
	verbReceive = map[string]bool{
		"گرفتم": true, "قرض گرفتم": true, "قرض گرفتن": true,
	}
	// verbTheyGive: X gives to me → I owe X.
	verbTheyGive = map[string]bool{
		"داد": true, "دادن": true, "ریخت": true, "ریختن": true, "پرداخت": true,
	}
	// verbTheyBought: X bought for me → I owe X.
	verbTheyBought = map[string]bool{
		"گرفت": true, "خرید": true, "خریدن": true, "حساب کرد": true, "پرداخت کرد": true,
	}
	// verbIbought: I bought for X → X owes me.
	verbIbought = map[string]bool{
		"گرفتم": true, "خریدم": true, "حساب کردم": true, "پرداختم": true,
	}
	// verbClaim: «از X طلب دارم» → X owes me.
	verbClaim = map[string]bool{
		"طلب دارم": true, "طلبم": true, "طلب داره": true, "طلب دارید": true,
		"طلب دارد": true, "طلب داری": true,
	}
	// verbOwe: X is the debtor.
	verbOwe = map[string]bool{
		"بدهکاره": true, "بدهکارن": true, "بدهکار": true, "بده": true,
		"بدهکارم": true, "بدهکاری": true, "بدهکاریم": true,
		"بدم": true, "بدهیم": true,
	}
	// verbExpense: expense verbs (§8.3).
	verbExpense = map[string]bool{
		"کشیدم": true, "خرج کردم": true, "حساب کردم": true, "پرداختم": true,
		"کردم": true, "خریدم": true,
	}

	// splitWords trigger the expense/split rules E1–E8 (§8.3).
	splitWords = map[string]bool{
		"بین": true, "تقسیم": true, "تقسیم کن": true, "دنگ": true, "دنگی": true,
		"سهم": true, "دو نفری": true, "سه نفری": true, "چهار نفری": true,
		"بین همه": true, "همه": true, "با هم": true, "همگی": true, "سه‌نفره": true,
		"سه نفره": true, "دو نفره": true, "نفری": true, "نصف": true, "نصفش": true,
	}

	// excludeWords remove the sender or restrict participants (E3).
	excludeWords = map[string]bool{
		"بدون من": true, "من نبودم": true, "من نخوردم": true, "سهم من نه": true,
		"فقط": true, "همش": true, "کلش": true, "همه ش": true, "همه‌ش": true,
		"بدون": true,
	}

	// fillerWords are dropped from the reason (§8.5).
	fillerWords = map[string]bool{
		"برای": true, "بابت": true, "واسه": true, "پول": true, "رو": true,
		"را": true, "هزینه": true, "که": true, "دیگه": true, "لطفا": true,
		"حساب کن": true, "ثبت کن": true, "بنویس": true, "مال": true, "باید": true,
		"میشه": true, "شد": true, "کرد": true, "کردم": true,
		// reason introducers (§8.5): they open the reason, they are not in it
		"بخاطر": true, "به خاطر": true, "چون": true,
	}

	// quantityWords make a preceding number part of the reason (§8.4).
	quantityWords = map[string]bool{
		"تا": true, "عدد": true, "دونه": true, "نفر": true, "بار": true,
		"ساعت": true, "شب": true, "روز": true, "ماه": true,
	}

	// perPersonWords introduce a per-person amount (E5 / §8.2).
	perPersonWords = map[string]bool{
		"نفری": true, "هرکدوم": true, "هر کدوم": true, "هرکدام": true, "نفرى": true,
	}

	// negationWords abort parsing (§8.9). «نه» is excluded here because it is
	// also the number nine; it is checked separately on uncovered tokens.
	negationWords = map[string]bool{
		"نیست": true, "نیستم": true, "ندارم": true, "نداره": true,
		"ندادم": true, "نداد": true, "نکردم": true, "نکرد": true,
		"نبودم": true, "نیومد": true, "نشد": true,
	}

	// questionWords force the question hint (§8.9).
	questionWords = map[string]bool{
		"چقدر": true, "کی": true, "کي": true, "چند": true, "آیا": true,
		"ايا": true, "چرا": true, "چطور": true, "چطوري": true,
	}

	// commandWords are unsupported manager commands (§8.9).
	commandWords = map[string]bool{
		"حذف": true, "پاک": true, "ویرایش": true, "اصلاح": true,
		"حذف کن": true, "پاک کن": true, "ویرایش کن": true, "دیلیت": true,
		"delete": true, "edit": true,
	}

	// greetingWords are chit-chat with no intent (§8.9).
	greetingWords = map[string]bool{
		"سلام": true, "سلامتی": true, "خوبی": true, "خوبید": true, "چطوری": true,
		"چطورید": true, "ممنون": true, "ممنونم": true, "مرسی": true, "مرسیم": true,
		"عالی": true, "باشه": true, "بله": true, "آره": true, "اره": true,
		"خب": true, "خداحافظ": true, "شب بخیر": true, "صبح بخیر": true,
		"سلام علیک": true, "hi": true, "hello": true, "ok": true, "thanks": true,
		"good": true, "yes": true, "no": true, "salam": true, "merci": true,
		"mamnun": true, "خواهش": true, "خواهش میکنم": true, "میلی": true,
	}

	// stopList words must never fuzzy-match a member alias (§8.5).
	stopList = map[string]bool{
		"مرد": true, "میز": true, "عرض": true, "سر": true, "من": true,
		"پدر": true, "مادر": true, "برادر": true, "خواهر": true, "بازار": true,
		"کار": true, "خانه": true, "در": true, "سال": true, "ماه": true,
		"روز": true, "شب": true, "قهوه": true, "چای": true, "نان": true,
		"نون": true, "شام": true, "ناهار": true, "صبحانه": true,
	}

	// settleWords trigger the SETTLE intent (§8.7).
	settleWords = map[string]bool{
		"تسویه": true, "تسويه": true, "تسویه کردم": true, "صاف": true,
		"صاف شد": true, "کارت به کارت": true, "کارت‌به‌کارت": true,
		"بدهیمو": true, "طلبمو": true, "بدهیشو": true, "طلبشو": true,
		"بدهکاریمو": true,
	}

	// settleAllWords mean every non-zero pair of the sender (§8.7).
	settleAllWords = map[string]bool{"همه": true, "همگی": true, "همه‌شون": true}
)

// fillers is the union used when deciding whether a token can be a reason.
func isFiller(w string) bool {
	return fillerWords[w] || conjWords[w] || prepTo[w] || prepFrom[w] ||
		prepFor[w] || prepWith[w] || splitWords[w] || excludeWords[w] ||
		verbExpense[w] || verbGive[w] || verbReceive[w] || verbTheyGive[w] ||
		verbTheyBought[w] || verbIbought[w] || verbClaim[w] || verbOwe[w] ||
		perPersonWords[w] || selfWords[w] ||
		"به من" == w || w == "من" || w == "همه"
}

// damerauLevenshtein returns the Damerau–Levenshtein distance between a and b.
func damerauLevenshtein(a, b []rune) int {
	la, lb := len(a), len(b)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	prev2 := make([]int, lb+1)
	prev := make([]int, lb+1)
	cur := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		cur[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			m := min3(cur[j-1]+1, prev[j]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				m = min(m, prev2[j-2]+1)
			}
			cur[j] = m
		}
		copy(prev2, prev)
		copy(prev, cur)
	}
	return prev[lb]
}

func min3(a, b, c int) int {
	if b < a {
		a = b
	}
	if c < a {
		a = c
	}
	return a
}

func min(a, b int) int {
	if b < a {
		return b
	}
	return a
}

// fuzzyLimit is the maximum edit distance accepted for a word of length n
// (§8.5): exact for ≤3 letters, ≤1 for 4–6, ≤2 for ≥7.
func fuzzyLimit(n int) int {
	switch {
	case n <= 3:
		return 0
	case n <= 6:
		return 1
	default:
		return 2
	}
}
