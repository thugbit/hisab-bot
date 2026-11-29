package parser

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// FuzzParseNeverPanics is the §8.12 fuzz target. It asserts three things on
// every input, hostile or not:
//
//  1. Parse never panics (it must always return a typed Result).
//  2. Understood lines never violate §3.6 pair scoping: a line whose endpoints
//     are both other people must never be produced.
//  3. Understood lines never violate §4.1: positive amounts within the
//     configured maximum, and never debtor == creditor.
//
// The seed corpus carries the golden rows plus adversarial fragments.
func FuzzParseNeverPanics(f *testing.F) {
	for _, row := range goldenCorpus {
		f.Add(row.text, row.sender)
	}
	seeds := []string{
		"", " ", "\n", "\t", "\x00", "😀", "\u200e\u200f\ufeff",
		"ممد", "۲۰۰", "-۲۰۰", "۲۰۰-", "۰", "۹۹۹۹۹۹۹۹۹۹۹۹۹",
		"۲۳۴٬۵۶۷", "۲.۵", "۲٫۵", "۱/۲",
		"دویست و پنجاه و سیصد", "یک میلیون و دویست",
		"ممد و عرفان و علی و رضا و ممد و عرفان",
		strings.Repeat("ممد ", 200),
		strings.Repeat("۲۰۰ ", 200),
		"\u200e\u200f\u200c\u200d\ufeff\u2060\u180e",
		"يكيكةةۀ", // Arabic variants that must normalise
		"من به من به من به من ۲۰۰",
		"؟؟؟؟", "!!!!!!!!",
		"مد", "ممده", "عرفانم", "بمن", "بهم", "ازم", "برام",
		"تسویه", "صاف شد", "کارت به کارت",
		"۲ تا پیتزا ۴۰۰", "۳ نفر ۹۰۰", "۵ بار ۱۰۰",
		"نه", "نه ۹۹۹", "۹ نه",
		"\u200c\u200d\u200e\u200f",
	}
	for _, s := range seeds {
		f.Add(s, "ali")
		f.Add(s, "erfan")
		f.Add(s, "mamad")
		f.Add(s, "stranger")
	}

	m := testMembers()
	opt := Options{}.withDefaults()
	senders := []string{"ali", "erfan", "mamad", "stranger", "", "\x00", strings.Repeat("x", 500)}

	f.Fuzz(func(t *testing.T, text, sender string) {
		// Mix the fuzzed sender with the known table so both member and
		// non-member paths are exercised.
		s := sender
		if len(senders) > 0 && s == "" {
			s = "ali"
		}
		res := Parse(text, s, m, opt)

		switch res.Status {
		case Understood:
		case Clarify:
			if res.Clarify == nil {
				t.Fatalf("Clarify status without clarification for %q", text)
			}
			if len(res.Lines) != 0 {
				t.Fatalf("clarification carried lines for %q", text)
			}
		case Unintelligible:
			if res.Hint == "" {
				t.Fatalf("unintelligible without hint for %q", text)
			}
		default:
			t.Fatalf("impossible status %d for %q", res.Status, text)
		}

		if res.Status != Understood {
			return
		}
		me := m.Index(s)
		meKey := ""
		if me >= 0 {
			meKey = m.Get(me).Key
		}
		for _, l := range res.Lines {
			if l.Debtor == l.Creditor {
				t.Fatalf("self-debt for %q: %+v", text, l)
			}
			if l.Amount <= 0 || l.Amount > opt.MaxAmount {
				t.Fatalf("amount out of bounds for %q: %d", text, l.Amount)
			}
			if !utf8.ValidString(l.Reason) || len([]rune(l.Reason)) > 40 {
				t.Fatalf("bad reason for %q: %q", text, l.Reason)
			}
			// §3.6 pair scoping: a line must always involve the sender.
			if meKey == "" {
				t.Fatalf("lines for non-member sender %q: %+v", s, l)
			}
			if l.Debtor != meKey && l.Creditor != meKey {
				t.Fatalf("pair-scope violation for %q: %+v (sender %s)", text, l, meKey)
			}
		}
	})
}
