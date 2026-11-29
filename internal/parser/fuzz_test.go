package parser

import (
	"math/rand"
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
	for _, row := range specCorpus {
		f.Add(row.text, row.who())
	}
	for _, row := range phraseCorpus {
		f.Add(row.text, row.who())
	}
	for _, row := range reasonRows {
		f.Add(row.text, row.who())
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
		// parseText has no recover(): an internal panic fails the fuzz run
		// instead of being masked as an unintelligible result.
		res := parseText(text, s, m, opt)
		checkParseInvariants(t, m, opt, text, s, res)
	})
}

// checkParseInvariants asserts what must hold for ANY input: a well-formed
// Result whose lines never break §3.6 (pair scoping) or §4.1 (amount bounds,
// no self-debt), and whose card grouping is coherent.
func checkParseInvariants(t *testing.T, m *Members, opt Options, text, s string, res Result) {
	t.Helper()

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
		if len(res.Lines) != 0 || len(res.Settle) != 0 {
			t.Fatalf("unintelligible result carries data for %q", text)
		}
		// §8.9: the hint is one short specific line; the bot adds the
		// «🤔 متوجه نشدم» header and the example itself.
		if strings.Contains(res.Hint, "\n") || strings.Contains(res.Hint, "🤔") ||
			!utf8.ValidString(res.Hint) || len([]rune(res.Hint)) > 100 {
			t.Fatalf("malformed hint %q for %q", res.Hint, text)
		}
	default:
		t.Fatalf("impossible status %d for %q", res.Status, text)
	}

	if res.Status != Understood {
		return
	}
	for _, n := range res.Notes {
		if !utf8.ValidString(n) {
			t.Fatalf("invalid UTF-8 note for %q", text)
		}
	}
	// Every group must point at real lines and every line belong to one
	// group, or the bot would render a card that misstates the entry.
	if res.Intent == IntentAdd {
		seen := make([]int, len(res.Lines))
		for _, g := range res.Groups {
			for _, i := range g.LineIdx {
				if i < 0 || i >= len(res.Lines) {
					t.Fatalf("group line index %d out of range for %q", i, text)
				}
				seen[i]++
			}
		}
		for i, c := range seen {
			if c != 1 {
				t.Fatalf("line %d of %q is in %d groups", i, text, c)
			}
		}
		if len(res.Lines) == 0 {
			t.Fatalf("understood ADD without lines for %q", text)
		}
	} else if len(res.Lines) != 0 {
		t.Fatalf("SETTLE result carries lines for %q", text)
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
		if !utf8.ValidString(l.Reason) || len([]rune(l.Reason)) > maxReasonLen {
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
}

// TestRandomSentenceInvariants throws deterministic pseudo-random sentences
// built from the parser's own vocabulary (names, markers, verbs, numbers,
// units, glue) at every sender. It reaches the resolution paths byte-level
// fuzzing rarely does and must satisfy the same invariants.
func TestRandomSentenceInvariants(t *testing.T) {
	vocab := []string{
		"علی", "عرفان", "ممد", "اشک", "پمد", "محمد", "مد", "میگر", "پشمک", "سارا", "مرد",
		"من", "به", "از", "برای", "با", "و", "،", "بهم", "ازم", "برام", "بمن",
		"دادم", "گرفتم", "قرض", "کشیدم", "حساب", "کرد", "داد", "خرج", "پرداختم", "بدهکارم",
		"بدهکاره", "طلب", "دارم", "داره", "بده", "تسویه", "کردم", "صاف", "شد", "پول", "رو",
		"بین", "همه", "سه", "نفری", "دو", "فقط", "بدون", "نصف", "هرکدوم", "تقسیم", "نبودم",
		"۲۰۰", "۵۰", "۱۰۰۰", "۰", "-۱۰", "۱.۵", "۱/۵", "250", "٣٠٠", "دویست", "پنجاه",
		"هزار", "میلیون", "تومن", "تومان", "k", "ریال", "نیم", "تا", "شام", "قهوه", "بنزین",
		"نیست", "؟", "!", "🍦", "‌",
	}
	m := testMembers()
	opt := Options{}.withDefaults()
	rng := rand.New(rand.NewSource(20240607))
	for i := 0; i < 20000; i++ {
		n := 1 + rng.Intn(10)
		parts := make([]string, n)
		for j := range parts {
			parts[j] = vocab[rng.Intn(len(vocab))]
		}
		text := strings.Join(parts, " ")
		for _, sender := range []string{"ali", "erfan", "mamad"} {
			res := parseText(text, sender, m, opt)
			checkParseInvariants(t, m, opt, text, sender, res)
			if t.Failed() {
				t.Fatalf("sender %s, text %q", sender, text)
			}
		}
	}
}
