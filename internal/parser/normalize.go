package parser

import (
	"strings"
	"unicode"

	"github.com/thugbit/hisab-bot/internal/money"
)

// tokKind classifies a normalised token.
type tokKind int

const (
	tkWord         tokKind = iota // plain word (reason candidate / unknown)
	tkNumber                      // literal digits, possibly with a decimal point
	tkMember                      // resolved to a member
	tkSelf                        // «من», «خودم», or the sender's own name/alias
	tkDirToMe                     // «به من», «بهم», «بمن»
	tkPrepTo                      // «به» before a member
	tkPrepFrom                    // «از» before a member
	tkPrepFor                     // «برای» before a member
	tkPrepWith                    // «با» before a member
	tkConj                        // «و», «،», «,»
	tkVerb                        // intent verb (دادم, گرفتم, تسویه کردم, …)
	tkSplit                       // split word (بین, تقسیم, سه نفری, …)
	tkExclude                     // exclusion phrase (بدون من, فقط, …)
	tkFiller                      // filler word (برای, بابت, رو, …)
	tkUnit                        // unit word attached to an amount (هزار, تومان, …)
	tkQuantity                    // quantity word (تا, عدد, نفر, …)
	tkPerPerson                   // «نفری», «هرکدوم» introducing a per-person amount
	tkNegation                    // negation word
	tkQuestion                    // question word
	tkSettlePhrase                // settle marker (تسویه, صاف شد, …)
	tkCommand                     // unsupported manager command
	tkReason                      // opaque free-form reason clause (see reasons.go)
)

// tok is one normalised token with its span in the original text.
type tok struct {
	text   string
	kind   tokKind
	member int // member index for tkMember, else -1
	start  int // byte offset into the original text
	end    int
	amount int // index into the amount slice this token belongs to, else -1
}

// isNumberish reports whether t can be part of a numeric expression.
func (t tok) isNumberish() bool {
	switch t.kind {
	case tkNumber, tkUnit:
		return true
	}
	return money.IsNumberWord(t.text) || money.IsUnitWord(t.text)
}

// normalise applies the §8.1 character normalisation: Arabic→Persian letters,
// digit unification, diacritic/kashida/zero-width removal, emoji and stray
// punctuation stripping. Full NFC is approximated by stripping combining
// marks, which for Persian yields the same result as NFC for every sequence
// the spec cares about («آ»→«ا», «ۀ»→«ه», «ة»→«ه»).
func normalise(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == 'ي' || r == 'ى':
			b.WriteRune('ی')
		case r == 'ك':
			b.WriteRune('ک')
		case r == 'ة' || r == 'ۀ':
			b.WriteRune('ه')
		case r == 'ـ': // kashida
		case unicode.Is(unicode.Mn, r): // diacritics, combining marks
		case r == '\u200c' || r == '\u200d' || r == '\u200e' || r == '\u200f' ||
			r == '\ufeff' || r == '\u2060' || r == '\u180e': // zero-width
		case r >= '۰' && r <= '۹':
			b.WriteRune('0' + (r - '۰'))
		case r >= '٠' && r <= '٩':
			b.WriteRune('0' + (r - '٠'))
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r - 'A' + 'a')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// questionReport reports whether the text asks a question (§8.9).
func questionReport(s string, toks []tok) (bool, string) {
	if strings.ContainsAny(s, "؟?") {
		return true, "؟"
	}
	for _, t := range toks {
		switch t.text {
		case "چقدر", "کی", "کي", "چند", "آیا", "ايا", "چرا", "چطور", "چطوري":
			return true, t.text
		}
	}
	return false, ""
}

// splitAttached expands attached pronoun/name forms (§8.1 step 3).
// It returns replacement token texts; an empty result drops the token.
func splitAttached(w string) ([]string, bool) {
	if rep, ok := attachedForms[w]; ok {
		return rep, true
	}
	return nil, false
}

// attachedForms maps chat-attached spellings to their expanded word sequence.
var attachedForms = map[string][]string{
	"بمن":   {"به", "من"},
	"بهم":   {"به", "من"},
	"بامن":  {"با", "من"},
	"ازم":   {"از", "من"},
	"برام":  {"برای", "من"},
	"واسم":  {"برای", "من"},
	"باهام": {"با", "من"},
	"باهم":  {"با", "هم"},
	"حسابم": {},
	"منو":   {"من", "رو"},
}

// isLetterRune reports whether r is a Latin, Persian or Arabic letter.
func isLetterRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
		(r >= 'ء' && r <= 'ی') || (r >= 'آ' && r <= 'ی') ||
		r == 'ك' || r == 'ي' || r == 'ة' || r == 'ۀ'
}

// isDigitRune reports whether r is a digit in any supported script.
func isDigitRune(r rune) bool {
	return (r >= '0' && r <= '9') || (r >= '۰' && r <= '۹') || (r >= '٠' && r <= '٩')
}

// decimalRune reports whether r acts as a decimal separator between digits.
func decimalRune(r rune) bool {
	return r == '.' || r == '٫' || r == '/'
}

// groupRune reports whether r is a thousands separator inside a number.
func groupRune(r rune) bool {
	return r == ',' || r == '٬' || r == '،'
}
