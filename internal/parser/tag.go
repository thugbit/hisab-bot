package parser

import (
	"strings"

	"github.com/thugbit/hisab-bot/internal/money"
)

// expandAttached rewrites chat-attached pronoun and name forms (§8.1 step 3).
// Each replacement keeps the original span so the reason still slices to the
// user's own spelling.
func expandAttached(toks []tok, members *Members) []tok {
	out := make([]tok, 0, len(toks)+4)
	for _, t := range toks {
		if t.kind != tkWord {
			out = append(out, t)
			continue
		}
		if rep, ok := attachedForms[t.text]; ok {
			for _, w := range rep {
				nt := t
				nt.text = w
				nt.kind = tkWord
				nt.member = -1
				out = append(out, nt)
			}
			continue
		}
		// A member name plus a trailing possessive/conjunction suffix:
		// «ممده» → «ممد», «عرفانم» → «عرفان», «ممدو» → «ممد» + «و».
		if suffix, base, ok := splitNameSuffix(t.text, members); ok {
			nt := t
			nt.text = base
			nt.kind = tkWord
			nt.member = -1
			out = append(out, nt)
			if suffix == "و" {
				ct := t
				ct.text = "و"
				ct.kind = tkConj
				ct.member = -1
				out = append(out, ct)
			}
			continue
		}
		// A number word glued to the conjunction: «سیصدو پنجاه» → «سیصد و پنجاه».
		if base, ok := splitNumberConj(t.text); ok {
			nt := t
			nt.text = base
			nt.kind = tkWord
			nt.member = -1
			out = append(out, nt)
			ct := t
			ct.text = "و"
			ct.kind = tkConj
			ct.member = -1
			out = append(out, ct)
			continue
		}
		out = append(out, t)
	}
	return out
}

// splitNumberConj detects «<number word>و» written as one word.
func splitNumberConj(w string) (string, bool) {
	runes := []rune(w)
	if len(runes) < 3 || runes[len(runes)-1] != 'و' {
		return "", false
	}
	base := string(runes[:len(runes)-1])
	if money.IsNumberWord(base) {
		return base, true
	}
	return "", false
}

// nameSuffixes are the possessive/conjunction endings stripped from an
// attached member name (§8.1 step 3).
var nameSuffixes = []string{"ام", "اش", "م", "ه", "و", "ی"}

// splitNameSuffix detects «name + suffix» where name resolves to a known
// member and suffix is one of the endings the spec lists. An exact alias
// always wins; otherwise the base may be one fuzzy edit away («ممده» →
// «ممد», «عرفنم» → «عرفن» → «عرفان»). The base must be at least two runes
// so ordinary words ending in «م/ه/و/ی» never collapse into a name.
func splitNameSuffix(w string, members *Members) (suffix, base string, ok bool) {
	runes := []rune(w)
	if len(runes) < 3 {
		return "", "", false
	}
	if members.HasAlias(w) {
		return "", "", false
	}
	for _, s := range nameSuffixes {
		sr := []rune(s)
		if len(runes)-len(sr) < 2 {
			continue
		}
		if !strings.HasSuffix(w, s) {
			continue
		}
		b := string(runes[:len(runes)-len(sr)])
		if members.Resolve(b) >= 0 {
			return s, b, true
		}
	}
	return "", "", false
}

// phraseKinds maps a space-joined phrase to the kind it becomes. Multiword
// phrases are reassembled by mergePhrases, which also accepts the ZWNJ-less
// spelling produced by normalisation («سهنفره» for «سه‌نفره»).
var phraseKinds = map[string]tokKind{
	"به من":             tkDirToMe,
	"سه نفری":           tkSplit,
	"دو نفری":           tkSplit,
	"چهار نفری":         tkSplit,
	"سه نفره":           tkSplit,
	"دو نفره":           tkSplit,
	"سهنفری":            tkSplit,
	"دونفری":            tkSplit,
	"سهنفره":            tkSplit,
	"دونفره":            tkSplit,
	"بین همه":           tkSplit,
	"بینهمه":            tkSplit,
	"با هم":             tkSplit,
	"باحهم":             tkSplit,
	"همه با هم":         tkSplit,
	"بدون من":           tkExclude,
	"بدونمن":            tkExclude,
	"من نبودم":          tkExclude,
	"مننبودم":           tkExclude,
	"من نخوردم":         tkExclude,
	"مننخوردم":          tkExclude,
	"سهم من نه":         tkExclude,
	"سهممننه":           tkExclude,
	"کارت به کارت":      tkSettlePhrase,
	"کارت به کارت کردم": tkSettlePhrase,
	"کارت به کارت کردن": tkSettlePhrase,
	"صاف شد":            tkSettlePhrase,
	"صافشد":             tkSettlePhrase,
	"حساب صاف":          tkSettlePhrase,
	"حسابصاف":           tkSettlePhrase,
	"طلب دارم":          tkVerb,
	"طلبدارم":           tkVerb,
	"طلب داره":          tkVerb,
	"طلبداره":           tkVerb,
	"خرج کردم":          tkVerb,
	"خرجکردم":           tkVerb,
	"حساب کردم":         tkVerb,
	"حسابکردم":          tkVerb,
	"حساب کرد":          tkVerb,
	"حسابکرد":           tkVerb,
	"خرج کرد":           tkVerb,
	"خرجکرد":            tkVerb,
	"طلب دارد":          tkVerb,
	"طلب داری":          tkVerb,
	"هر کدوم":           tkPerPerson,
	"هر کدام":           tkPerPerson,
	"همه ش":             tkExclude,
	"همهش":              tkExclude,
	"بدهی مو":           tkSettlePhrase,
	"طلب مو":            tkSettlePhrase,
	"بدهی شو":           tkSettlePhrase,
	"طلب شو":            tkSettlePhrase,
	"قرض دادم":          tkVerb,
	"قرضدادم":           tkVerb,
	"قرض گرفتم":         tkVerb,
	"قرضگرفتم":          tkVerb,
	"تقسیم کن":          tkVerb,
	"تقسیمکن":           tkVerb,
	"به خاطر":           tkFiller,
	"حساب کن":           tkFiller,
	"ثبت کن":            tkFiller,
	"حذف کن":            tkCommand,
	"پاک کن":            tkCommand,
	"ویرایش کن":         tkCommand,
}

// mergePhrases reassembles two- and three-word phrases into single tokens.
// It runs before tagging, so words are still plain tkWord.
func mergePhrases(toks []tok) []tok {
	if len(toks) < 2 {
		return toks
	}
	out := make([]tok, 0, len(toks))
	i := 0
	for i < len(toks) {
		matched := false
		// Longest-first: try 3 tokens, then 2.
		for n := 4; n >= 2 && !matched; n-- {
			if i+n > len(toks) {
				continue
			}
			parts := make([]string, 0, n)
			ok := true
			for k := 0; k < n; k++ {
				if toks[i+k].kind != tkWord && toks[i+k].kind != tkConj {
					ok = false
					break
				}
				parts = append(parts, toks[i+k].text)
			}
			if !ok {
				continue
			}
			joined := joinWords(parts)
			kind, found := phraseKinds[joined]
			if !found {
				continue
			}
			nt := toks[i]
			nt.text = joined
			nt.kind = kind
			nt.member = -1
			nt.end = toks[i+n-1].end // the phrase spans every word it merged
			out = append(out, nt)
			i += n
			matched = true
		}
		if !matched {
			out = append(out, toks[i])
			i++
		}
	}
	return out
}

// joinWords joins phrase parts with a single space.
func joinWords(parts []string) string {
	s := ""
	for i, p := range parts {
		if i > 0 {
			s += " "
		}
		s += p
	}
	return s
}

// tag assigns a kind to every plain word token. Order matters: member and
// self resolution happen before keyword classification so a name never leaks
// into the reason.
func tag(toks []tok, members *Members, senderIdx int) []tok {
	for i := range toks {
		t := &toks[i]
		if t.kind != tkWord {
			continue
		}
		w := t.text
		switch {
		case selfWords[w]:
			t.kind = tkSelf
		case w == "من":
			t.kind = tkSelf

		case dirToMeWords[w]:
			t.kind = tkDirToMe

		case prepTo[w]:
			t.kind = tkPrepTo
		case prepFrom[w]:
			t.kind = tkPrepFrom
		case prepFor[w]:
			t.kind = tkPrepFor
		case prepWith[w]:
			t.kind = tkPrepWith

		case conjWords[w] || w == "و":
			t.kind = tkConj

		case commandWords[w]:
			t.kind = tkCommand

		case questionWords[w]:
			t.kind = tkQuestion
		case negationWords[w]:
			t.kind = tkNegation

		case perPersonWords[w]:
			t.kind = tkPerPerson
		case quantityWords[w]:
			t.kind = tkQuantity
		case splitWords[w]:
			t.kind = tkSplit
		case excludeWords[w]:
			t.kind = tkExclude
		case settleWords[w] || settleAllWords[w]:
			t.kind = tkSettlePhrase

		case verbGive[w] || verbReceive[w] || verbTheyGive[w] ||
			verbTheyBought[w] || verbIbought[w] || verbClaim[w] ||
			verbOwe[w] || verbExpense[w]:
			t.kind = tkVerb

		case w == "صفر":
			t.kind = tkNumber
			t.text = "0"
		case money.IsNumberWord(w):
			t.kind = tkNumber
		case money.IsUnitWord(w):
			t.kind = tkUnit

		default:
			idx := members.Resolve(w)
			if idx >= 0 {
				t.kind = tkMember
				t.member = idx
			} else {
				t.kind = tkWord // reason candidate or unknown name
			}
		}
	}
	return toks
}

// hasNegation reports a negation word (§8.9). The parser never inverts a
// meaning by guessing, so any negation aborts. «من نبودم» and friends are
// merged into tkExclude before tagging, so legitimate exclusions survive.
func hasNegation(toks []tok) bool {
	for _, t := range toks {
		if t.kind == tkNegation {
			return true
		}
	}
	return false
}

// hasCommand reports an unsupported manager command (§8.9).
func hasCommand(toks []tok) bool {
	for _, t := range toks {
		if t.kind == tkCommand {
			return true
		}
	}
	return false
}

// isGreeting reports a message made only of chit-chat words (§8.9).
func isGreeting(toks []tok, amounts []amountOcc) bool {
	if len(amounts) > 0 {
		return false
	}
	sawWord := false
	for _, t := range toks {
		switch t.kind {
		case tkWord:
			if !greetingWords[t.text] {
				return false
			}
			sawWord = true
		case tkMember, tkSelf, tkDirToMe:
			return false
		}
	}
	return sawWord
}
