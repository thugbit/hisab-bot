package parser

import (
	"fmt"
	"strings"
	"testing"
)

// variantSpec describes one generated rewrite of a golden row. Every rewrite
// must yield the *same* typed result as the base row — that is what proves the
// normalisation, alias and digit-script layers are transparent.
type variantSpec struct {
	name string
	// rewrite returns the new text, or ok=false when it does not apply.
	rewrite func(row goldenRow) (string, bool)
}

// digitScripts maps a Persian digit to the same digit in the other scripts the
// tokenizer must accept.
func digitScripts(s string) []struct{ name, text string } {
	toASCII := func(r rune) rune {
		if r >= '۰' && r <= '۹' {
			return '0' + (r - '۰')
		}
		return r
	}
	toArabic := func(r rune) rune {
		if r >= '۰' && r <= '۹' {
			return '٠' + (r - '۰')
		}
		return r
	}
	var out []struct{ name, text string }
	var ascii, arab strings.Builder
	for _, r := range s {
		ascii.WriteRune(toASCII(r))
		arab.WriteRune(toArabic(r))
	}
	out = append(out, struct{ name, text string }{"ascii_digits", ascii.String()})
	out = append(out, struct{ name, text string }{"arabic_digits", arab.String()})
	// Group-separator swap: «۲۳۴٬۰۰۰» vs «۲۳۴,۰۰۰».
	if strings.Contains(s, "٬") {
		out = append(out, struct{ name, text string }{
			"comma_group", strings.ReplaceAll(s, "٬", ",")})
	}
	return out
}

// aliasForms rewrites each display name in the text to another alias of the
// same member (or a 1-edit typo for names long enough to tolerate one).
func aliasForms(s string) []struct{ name, text string } {
	type repl struct{ from, to string }
	repls := []repl{
		{"عرفان", "اشک"},  // alias
		{"عرفان", "عرفن"}, // 1-edit typo (5 runes → limit 1)
		{"ممد", "محمد"},   // alias
		{"ممد", "مد"},     // short alias
		{"ممد", "مممد"},   // insertion typo
		{"علی", "پشمک"},   // alias
	}
	var out []struct{ name, text string }
	for _, r := range repls {
		if strings.Contains(s, r.from) {
			out = append(out, struct{ name, text string }{
				"alias_" + r.to, strings.ReplaceAll(s, r.from, r.to)})
		}
	}
	return out
}

// zwnjForms re-spell the split phrases with and without ZWNJ.
func zwnjForms(s string) []struct{ name, text string } {
	var out []struct{ name, text string }
	pairs := [][2]string{
		{"سه نفره", "سه‌نفره"},
		{"سه نفری", "سه‌نفری"},
		{"دو نفره", "دو‌نفره"},
		{"دو نفری", "دو‌نفری"},
		{"بین همه", "بین‌همه"},
		{"بدون من", "بدون‌من"},
	}
	for _, p := range pairs {
		if strings.Contains(s, p[0]) {
			out = append(out, struct{ name, text string }{
				"zwnj_" + p[1], strings.ReplaceAll(s, p[0], p[1])})
		}
		if strings.Contains(s, p[1]) {
			out = append(out, struct{ name, text string }{
				"space_" + p[0], strings.ReplaceAll(s, p[1], p[0])})
		}
	}
	return out
}

// whitespaceForms pad and collapse spacing around the message.
func whitespaceForms(s string) []struct{ name, text string } {
	return []struct{ name, text string }{
		{"padded", "   " + s + "   "},
		{"multispace", strings.Join(strings.Fields("  "+s+"  "), "  ")},
	}
}

func collectForms(row goldenRow, f func(string) []struct{ name, text string }) []struct{ name, text string } {
	return f(row.text)
}

// TestGeneratedVariants re-runs every golden row through the normalisation
// rewrites and requires an identical Result. Counting each (row × rewrite)
// pair takes the corpus well past the §8.11 floor of 300 cases.
func TestGeneratedVariants(t *testing.T) {
	m := testMembers()
	rewrites := []struct {
		name string
		fn   func(string) []struct{ name, text string }
	}{
		{"digits", digitScripts},
		{"alias", aliasForms},
		{"zwnj", zwnjForms},
		{"space", whitespaceForms},
	}
	total := 0
	for _, row := range goldenCorpus {
		base := Parse(row.text, row.sender, m, Options{})
		for _, rw := range rewrites {
			for _, form := range collectForms(row, rw.fn) {
				if form.text == row.text {
					continue
				}
				total++
				id := fmt.Sprintf("%s/%s/%s", row.id, rw.name, form.name)
				t.Run(id, func(t *testing.T) {
					got := Parse(form.text, row.sender, m, Options{})
					if !resultsEqual(got, base, m) {
						t.Fatalf("text %q\n got %s (code=%s)\nwant %s (code=%s)",
							form.text, describe(got, m), got.Code,
							describe(base, m), base.Code)
					}
					assertInvariants(t, got, row.sender, m)
				})
			}
		}
	}
	if total < 300 {
		t.Fatalf("generated only %d variant cases, need >= 300", total)
	}
	t.Logf("generated %d variant cases over %d base rows", total, len(goldenCorpus))
}

// TestAllSendersEveryRow re-runs the whole corpus under each of the three real
// senders. The expectation is never a crash and never an invariant breach;
// the exact intent is allowed to change because «من» now means someone else.
func TestAllSendersEveryRow(t *testing.T) {
	m := testMembers()
	for _, sender := range m.Keys() {
		for _, row := range goldenCorpus {
			t.Run(sender+"/"+row.id, func(t *testing.T) {
				r := Parse(row.text, sender, m, Options{})
				if r.Status != Understood && r.Status != Clarify && r.Status != Unintelligible {
					t.Fatalf("impossible status %d", r.Status)
				}
				assertInvariants(t, r, sender, m)
			})
		}
	}
}

// resultsEqual compares two Results semantically: status, intent, code,
// clarification case and the line set as an unordered bag.
func resultsEqual(a, b Result, m *Members) bool {
	if a.Status != b.Status || a.Intent != b.Intent || a.Code != b.Code {
		return false
	}
	if (a.Clarify == nil) != (b.Clarify == nil) {
		return false
	}
	if a.Clarify != nil {
		if a.Clarify.Case != b.Clarify.Case || a.Clarify.Amount != b.Clarify.Amount ||
			a.Clarify.SmallValue != b.Clarify.SmallValue {
			return false
		}
		if strings.Join(a.Clarify.Keys(m), ",") != strings.Join(b.Clarify.Keys(m), ",") {
			return false
		}
	}
	if a.SettleAll != b.SettleAll {
		return false
	}
	sa, sb := append([]string(nil), a.Settle...), append([]string(nil), b.Settle...)
	sortStrings(sa)
	sortStrings(sb)
	if strings.Join(sa, ",") != strings.Join(sb, ",") {
		return false
	}
	if len(a.Lines) != len(b.Lines) {
		return false
	}
	x, y := sortLines(a.Lines), sortLines(b.Lines)
	for i := range x {
		// The reason deliberately keeps the sender's original spelling, so a
		// digit-script rewrite changes it. Compare digits normalised.
		if x[i].Debtor != y[i].Debtor || x[i].Creditor != y[i].Creditor ||
			x[i].Amount != y[i].Amount ||
			foldDigits(x[i].Reason) != foldDigits(y[i].Reason) {
			return false
		}
	}
	return true
}

// foldDigits maps every supported digit script onto Persian digits.
func foldDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune('۰' + (r - '0'))
		case r >= '٠' && r <= '٩':
			b.WriteRune('۰' + (r - '٠'))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// describe renders a Result for failure messages.
func describe(r Result, m *Members) string {
	switch r.Status {
	case Understood:
		if r.Intent == IntentSettle {
			return fmt.Sprintf("SETTLE(all=%v %v)", r.SettleAll, r.Settle)
		}
		return "ADD " + fmtLines(r.Lines)
	case Clarify:
		return fmt.Sprintf("CLARIFY(case=%d keys=%v amt=%d)",
			r.Clarify.Case, r.Clarify.Keys(m), r.Clarify.Amount)
	default:
		return "UNINTELLIGIBLE(" + string(r.Code) + ")"
	}
}
