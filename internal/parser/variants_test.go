package parser

import (
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"testing"

	"github.com/thugbit/hisab-bot/internal/money"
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

// ---------------------------------------------------------------------------
// Spec-derived variant generation (§8.11: "plus generated variants to >=300").
//
// Every generated case carries its own expectation, derived from the verbatim
// spec row it came from, so a variant passes only if the parser reaches the
// same interpretation the spec demands - not merely if it agrees with itself.
// ---------------------------------------------------------------------------

// memberAliases lists every spelling per member key (§2), display name first.
var memberAliases = map[string][]string{
	"ali":   {"علی", "میگر", "پشمک"},
	"erfan": {"عرفان", "اشک"},
	"mamad": {"ممد", "پمد", "محمد", "مد"},
}

var memberDisplay = map[string]string{"ali": "علی", "erfan": "عرفان", "mamad": "ممد"}

var allKeys = []string{"ali", "erfan", "mamad"}

// aliasOwner maps an alias spelling to its member key.
var aliasOwner = func() map[string]string {
	out := map[string]string{}
	for k, as := range memberAliases {
		for _, a := range as {
			out[a] = k
		}
	}
	return out
}()

// nameRef is one member mention found in a space-separated message.
type nameRef struct {
	word   int    // index in the Split(" ") slice
	key    string // member key
	alias  string // spelling used
	suffix string // attached «و» (as in «ممدو») or ""
	tail   string // trailing ZWNJ / comma run
}

// findNames locates member mentions word by word.
func findNames(words []string) []nameRef {
	var out []nameRef
	for i, w := range words {
		core := strings.TrimRight(w, "\u200c،,")
		tail := w[len(core):]
		if k, ok := aliasOwner[core]; ok {
			out = append(out, nameRef{word: i, key: k, alias: core, tail: tail})
			continue
		}
		if strings.HasSuffix(core, "و") {
			base := strings.TrimSuffix(core, "و")
			if k, ok := aliasOwner[base]; ok {
				out = append(out, nameRef{word: i, key: k, alias: base, suffix: "و", tail: tail})
			}
		}
	}
	return out
}

// rewriteNames re-spells every member mention through f (keyed by the
// mention's member key and current alias).
func rewriteNames(text string, f func(key, alias string) string) string {
	words := strings.Split(text, " ")
	for _, n := range findNames(words) {
		words[n.word] = f(n.key, n.alias) + n.suffix + n.tail
	}
	return strings.Join(words, " ")
}

// permuteRow maps a row's expectations through a member permutation. The
// sender, every line endpoint, settle targets, clarification keys and the
// member named in a note all move together.
func permuteRow(row specRow, pi map[string]string) specRow {
	out := row
	out.sender = pi[row.who()]
	out.lines = nil
	for _, l := range row.lines {
		out.lines = append(out.lines, Line{Debtor: pi[l.Debtor], Creditor: pi[l.Creditor],
			Amount: l.Amount, Reason: l.Reason})
	}
	out.settle = nil
	for _, k := range row.settle {
		out.settle = append(out.settle, pi[k])
	}
	out.clKeys = nil
	for _, k := range row.clKeys {
		out.clKeys = append(out.clKeys, pi[k])
	}
	if row.note != "" {
		for k, d := range memberDisplay {
			if row.note == d {
				out.note = memberDisplay[pi[k]]
			}
		}
	}
	return out
}

// variantCase is one generated test case.
type variantCase struct {
	id   string
	text string
	row  specRow // expectations for this exact text
}

// permutations of the three keys, identity first.
func keyPermutations() []map[string]string {
	idx := [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}}
	var out []map[string]string
	for _, p := range idx {
		out = append(out, map[string]string{
			"ali": allKeys[p[0]], "erfan": allKeys[p[1]], "mamad": allKeys[p[2]],
		})
	}
	return out
}

// aliasFor picks the n-th spelling of a member, wrapping around.
func aliasFor(key string, n int) string {
	as := memberAliases[key]
	return as[n%len(as)]
}

// ---- text-only rewrites (expectations unchanged) ----

type textVariant struct{ name, text string }

func asciiDigits(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '۰' && r <= '۹':
			return '0' + (r - '۰')
		case r >= '٠' && r <= '٩':
			return '0' + (r - '٠')
		}
		return r
	}, s)
}

func arabicDigits(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '۰' && r <= '۹':
			return '٠' + (r - '۰')
		case r >= '0' && r <= '9':
			return '٠' + (r - '0')
		}
		return r
	}, s)
}

func persianDigits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return '۰' + (r - '0')
		}
		return r
	}, s)
}

func arabicLetters(s string) string {
	return strings.NewReplacer("ی", "ي", "ک", "ك").Replace(s)
}

func isLetterOrMark(r rune) bool {
	return (r >= 'ء' && r <= 'ي') || r == 'ک' || r == 'ی' || r == 'ك' || r == 'ي'
}

// zwnjAfterWords appends a ZWNJ to every letter-ending word except the last
// («عرفان‌ به‌ من ۲۰۰»), the way chat keyboards often leave one behind.
func zwnjAfterWords(s string) string {
	words := strings.Split(s, " ")
	for i := 0; i < len(words)-1; i++ {
		rs := []rune(words[i])
		if len(rs) > 0 && isLetterOrMark(rs[len(rs)-1]) {
			words[i] += "‌"
		}
	}
	return strings.Join(words, " ")
}

// zwnjAsSpace replaces every space between two letter-words with a ZWNJ.
func zwnjAsSpace(s string) string {
	words := strings.Split(s, " ")
	var b strings.Builder
	for i, w := range words {
		if i > 0 {
			prev := []rune(words[i-1])
			cur := []rune(w)
			if len(prev) > 0 && len(cur) > 0 &&
				isLetterOrMark(prev[len(prev)-1]) && isLetterOrMark(cur[0]) {
				b.WriteString("‌")
			} else {
				b.WriteString(" ")
			}
		}
		b.WriteString(w)
	}
	return b.String()
}

// pronounForms re-spells the first-person «به من» between its chat forms.
func pronounForms(s string) []textVariant {
	words := strings.Split(s, " ")
	var out []textVariant
	for i := 0; i < len(words); i++ {
		switch {
		case i+1 < len(words) && words[i] == "به" && words[i+1] == "من":
			for _, rep := range []string{"بهم", "بمن"} {
				nw := append(append(append([]string{}, words[:i]...), rep), words[i+2:]...)
				out = append(out, textVariant{"to_me_" + rep, strings.Join(nw, " ")})
			}
			// one rewrite per occurrence would explode; the first is enough
			return out
		case words[i] == "بهم" || words[i] == "بمن":
			nw := append(append(append([]string{}, words[:i]...), "به", "من"), words[i+1:]...)
			return []textVariant{{"to_me_split", strings.Join(nw, " ")}}
		}
	}
	return out
}

// replaceWord swaps the first space-delimited word equal to from.
func replaceFirstWord(s, from, to string) (string, bool) {
	words := strings.Split(s, " ")
	for i, w := range words {
		if w == from {
			words[i] = to
			return strings.Join(words, " "), true
		}
	}
	return s, false
}

// unitForms rewrites the unit spelling of the amount in ways §8.4 allows.
func unitForms(s string) []textVariant {
	var out []textVariant
	rep := func(name, from, to string) {
		if strings.Contains(s, from) {
			out = append(out, textVariant{name, strings.Replace(s, from, to, 1)})
		}
	}
	rep("tuman_long", "هزار تومن", "هزار تومان")
	rep("drop_tuman", "هزار تومن", "هزار")
	rep("thousand_attached", "۲۵۰ هزار", "۲۵۰هزار")
	rep("tuman_to_long", "تومن", "تومان")
	rep("tuman_to_short", "تومان", "تومن")
	rep("k_space", "۵۰k", "۵۰ k")
	rep("k_caps", "۵۰k", "۵۰K")
	rep("k_as_thousand", "۵۰k", "۵۰ هزار")
	rep("k_attached_thousand", "۵۰k", "۵۰هزار")
	rep("million_alt", "میلیون", "ملیون")
	rep("million_attached", "۲ میلیون", "۲میلیون")
	rep("decimal_arabic", "۱.۵", "۱٫۵")
	rep("decimal_slash", "۱.۵", "۱/۵")
	rep("slash_to_dot", "۱/۵", "۱.۵")
	rep("slash_to_arabic", "۱/۵", "۱٫۵")
	rep("two_hundred_short", "دویست", "دویس")
	rep("words_to_digits", "دویست و پنجاه و سه هزار", "۲۵۳ هزار")
	rep("words_to_plain", "دویست و پنجاه و سه هزار", "۲۵۳۰۰۰")
	rep("attached_vav", "دویست و پنجاه", "دویستو پنجاه")
	rep("words_half", "دو و نیم میلیون", "۲.۵ میلیون")
	rep("group_sep", "۲۵۰۰۰۰", "۲۵۰٬۰۰۰")
	rep("group_comma", "۲۵۰۰۰۰", "۲۵۰,۰۰۰")
	rep("group_latin", "۲۵۰۰۰۰", "250,000")
	return out
}

// bareAmountForms appends a unit after a lone bare amount. A bare number
// below 10,000 means thousands (§4), so «۲۰۰» == «۲۰۰ هزار» == «۲۰۰k»; the
// «تومن/تومان» markers are unit hints only and must not change the value.
func bareAmountForms(row specRow, s string) []textVariant {
	if row.kind == skUnint {
		return nil
	}
	runes := []rune(s)
	// Find exactly one run of Persian digits, 2-4 long, with no unit after it.
	type run struct{ lo, hi int }
	var runs []run
	for i := 0; i < len(runes); {
		if runes[i] >= '۰' && runes[i] <= '۹' {
			j := i
			for j < len(runes) && ((runes[j] >= '۰' && runes[j] <= '۹') || runes[j] == '.' || runes[j] == '٬') {
				j++
			}
			runs = append(runs, run{i, j})
			i = j
			continue
		}
		i++
	}
	if len(runs) != 1 {
		return nil
	}
	r := runs[0]
	digits := string(runes[r.lo:r.hi])
	if len([]rune(digits)) < 2 || len([]rune(digits)) > 4 || strings.ContainsAny(digits, ".٬") {
		return nil
	}
	rest := strings.TrimSpace(string(runes[r.hi:]))
	for _, u := range []string{"هزار", "میلیون", "تومن", "تومان", "k", "ریال", "تا", "نفر"} {
		if strings.HasPrefix(rest, u) {
			return nil
		}
	}
	if r.lo > 0 && runes[r.lo-1] == '-' {
		return nil
	}
	head, tail := string(runes[:r.hi]), string(runes[r.hi:])
	return []textVariant{
		{"bare_thousand", head + " هزار" + tail},
		{"bare_thousand_tuman", head + " هزار تومان" + tail},
		{"bare_tuman", head + " تومن" + tail},
		{"bare_k", head + "k" + tail},
		{"bare_k_attached_tuman", head + "هزار تومن" + tail},
	}
}

// textVariants collects the expectation-preserving rewrites of one text.
func textVariants(row specRow, text string) []textVariant {
	out := []textVariant{
		{"ascii_digits", asciiDigits(text)},
		{"arabic_digits", arabicDigits(text)},
		{"arabic_letters", arabicLetters(text)},
		{"zwnj_after_words", zwnjAfterWords(text)},
		{"zwnj_as_space", zwnjAsSpace(text)},
		{"padded", "  " + text + "  "},
		{"multispace", strings.ReplaceAll(text, " ", "   ")},
		{"trailing_punct", text + " !!"},
		{"leading_emoji", "😀 " + text},
	}
	out = append(out, pronounForms(text)...)
	out = append(out, unitForms(text)...)
	out = append(out, bareAmountForms(row, text)...)
	// pronoun spelling variants for «برام»
	for _, rep := range []string{"برای من", "واسم", "واسه من"} {
		if t, ok := replaceFirstWord(text, "برام", rep); ok {
			out = append(out, textVariant{"pronoun_" + rep, t})
		}
	}
	return out
}

// ---- typo generation ----

// lexiconWord reports whether w is any word the tagger gives a meaning to.
func lexiconWord(w string) bool {
	for _, set := range []map[string]bool{
		selfWords, dirToMeWords, prepTo, prepFrom, prepFor, prepWith, conjWords,
		verbGive, verbReceive, verbTheyGive, verbTheyBought, verbIbought, verbClaim,
		verbOwe, verbExpense, splitWords, excludeWords, fillerWords, quantityWords,
		perPersonWords, negationWords, questionWords, commandWords, greetingWords,
		settleWords, settleAllWords, stopList,
	} {
		if set[w] {
			return true
		}
	}
	return money.IsNumberWord(w) || money.IsUnitWord(w)
}

// typosOf returns one-letter typos of alias that are still unambiguous:
// still >= 4 letters (so fuzzy matching applies), exactly one edit from the
// intended alias, and no closer to any other member's spelling.
func typosOf(key, alias string) []string {
	rs := []rune(alias)
	if len(rs) < 4 {
		return nil
	}
	cand := map[string]bool{}
	// transposition of the 2nd and 3rd letters
	if rs[1] != rs[2] {
		t := append([]rune{}, rs...)
		t[1], t[2] = t[2], t[1]
		cand[string(t)] = true
	}
	// deletion (only keeps length >= 4 for 5+ letter names)
	if len(rs) >= 5 {
		t := append(append([]rune{}, rs[:2]...), rs[3:]...)
		cand[string(t)] = true
	}
	// substitution of the 3rd letter
	for _, sub := range []rune{'ل', 'ز', 'ت'} {
		if rs[2] != sub {
			t := append([]rune{}, rs...)
			t[2] = sub
			cand[string(t)] = true
			break
		}
	}
	// duplication of the 2nd letter
	{
		t := append(append(append([]rune{}, rs[:2]...), rs[1]), rs[2:]...)
		cand[string(t)] = true
	}
	var out []string
	for c := range cand {
		if c == alias || damerauLevenshtein([]rune(c), rs) != 1 || len([]rune(c)) < 4 {
			continue
		}
		if lexiconWord(c) {
			continue
		}
		if _, exact := aliasOwner[c]; exact {
			continue
		}
		ok := true
		for ak, as := range memberAliases {
			if ak == key {
				continue
			}
			for _, a := range as {
				if damerauLevenshtein([]rune(c), []rune(a)) <= max(1, fuzzyLimit(len([]rune(c)))) &&
					len([]rune(a)) >= 3 {
					ok = false
				}
			}
		}
		if ok {
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out
}

// specBase is a base text with the row whose expectations it must meet.
type specBase struct {
	id   string
	text string
	row  specRow
}

// generateSpecVariants expands every base into expectation-carrying cases.
func generateSpecVariants(bases []specBase) []variantCase {
	var out []variantCase
	push := func(id, text string, row specRow) {
		row.hint = "" // variants may re-spell the name echoed in a hint
		out = append(out, variantCase{id: id, text: text, row: row})
	}
	for _, b := range bases {
		row := b.row
		row.text = b.text
		// 1. the base text itself (covers hand-written word-order forms)
		push(b.id+"/base", b.text, row)

		// 2. expectation-preserving text rewrites
		for _, tv := range textVariants(row, b.text) {
			if tv.text == b.text {
				continue
			}
			push(b.id+"/"+tv.name, tv.text, row)
		}

		if row.fixedNames {
			continue // the row's own spelling IS the test: don't re-spell names
		}
		words := strings.Split(b.text, " ")
		names := findNames(words)

		// 3. every alias of every mentioned member
		seen := map[string]bool{}
		for _, n := range names {
			if seen[n.key] {
				continue
			}
			seen[n.key] = true
			for _, a := range memberAliases[n.key] {
				a := a
				nk := n.key
				t := rewriteNames(b.text, func(key, _ string) string {
					if key == nk {
						return a
					}
					return aliasFor(key, 0)
				})
				if t == b.text {
					continue
				}
				push(b.id+"/alias_"+nk+"_"+a, t, row)
			}
		}

		// 4. every other member as sender, names remapped
		for pi, perm := range keyPermutations()[1:] {
			shift := pi + 1
			t := rewriteNames(b.text, func(key, alias string) string {
				// keep the alias *position*, so every spelling gets covered
				pos := 0
				for i, a := range memberAliases[key] {
					if a == alias {
						pos = i
					}
				}
				return aliasFor(perm[key], pos+shift-1)
			})
			push(fmt.Sprintf("%s/sender_%s_%d", b.id, perm[row.who()], pi), t, permuteRow(row, perm))
		}

		// 5. one-letter typos in names of >= 4 letters
		for _, n := range names {
			for _, typo := range typosOf(n.key, n.alias) {
				typo := typo
				nk, na := n.key, n.alias
				t := rewriteNames(b.text, func(key, alias string) string {
					if key == nk && alias == na {
						return typo
					}
					return alias
				})
				push(b.id+"/typo_"+typo, t, row)
			}
		}
	}
	return out
}

// comboCases chains two or three semantic and text rewrites (seeded, so the
// set is stable): an alias swap or sender change followed by digit, ZWNJ or
// letter re-spelling.
func comboCases(bases []specBase) []variantCase {
	var out []variantCase
	perms := keyPermutations()
	for bi, b := range bases {
		row := b.row
		row.text = b.text
		rng := rand.New(rand.NewSource(int64(bi)*7919 + 17))
		for k := 0; k < 4; k++ {
			perm := perms[rng.Intn(len(perms))]
			shift := rng.Intn(4)
			if row.fixedNames {
				perm, shift = perms[0], 0
			}
			text := rewriteNames(b.text, func(key, alias string) string {
				pos := 0
				for i, a := range memberAliases[key] {
					if a == alias {
						pos = i
					}
				}
				return aliasFor(perm[key], pos+shift)
			})
			exp := permuteRow(row, perm)
			exp.hint = ""
			tvs := textVariants(exp, text)
			var picked []string
			for n := 0; n < 1+rng.Intn(2) && len(tvs) > 0; n++ {
				tv := tvs[rng.Intn(len(tvs))]
				text = tv.text
				picked = append(picked, tv.name)
				// re-derive text variants from the rewritten text so the
				// chain keeps composing (digits then ZWNJ, ...)
				tvs = textVariants(exp, text)
			}
			out = append(out, variantCase{
				id:   fmt.Sprintf("%s/combo%d_%s_%s", b.id, k, perm[row.who()], strings.Join(picked, "+")),
				text: text,
				row:  exp,
			})
		}
	}
	return out
}

// specBases returns the verbatim rows (no hand-written extras yet).
func specBases() []specBase {
	var out []specBase
	for _, r := range specCorpus {
		out = append(out, specBase{id: r.id, text: r.text, row: r})
	}
	return out
}

// phraseBases returns the §8.2/§8.3/§8.7 phrase-form rows as variant bases.
func phraseBases() []specBase {
	var out []specBase
	for _, r := range phraseCorpus {
		out = append(out, specBase{id: r.id, text: r.text, row: r})
	}
	return out
}

// TestSpecVariants is the generated half of the §8.11 corpus.
func TestSpecVariants(t *testing.T) {
	m := testMembers()
	bases := append(specBases(), phraseBases()...)
	bases = append(bases, reasonBases()...)
	cases := generateSpecVariants(bases)
	cases = append(cases, comboCases(bases)...)
	if len(cases) < 300 {
		t.Fatalf("only %d spec-derived cases, need >= 300", len(cases))
	}
	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			r := Parse(c.text, c.row.who(), m, Options{})
			func() {
				defer func() {
					if t.Failed() {
						t.Logf("text %q sender %s", c.text, c.row.who())
					}
				}()
				checkSpecRow(t, c.row, r, m)
			}()
			assertInvariants(t, r, c.row.who(), m)
		})
	}
	t.Logf("spec-derived cases: %d verbatim rows + %d phrase rows + %d reason rows + %d generated variants",
		len(specCorpus), len(phraseCorpus), len(reasonRows), len(cases))
}

// TestNoMemberSilentlyDropped: in every understood ADD from the spec-derived
// cases, each other member named in the sentence shows up in a line or the
// card carries a note explaining what was left out (§3.6, E8). A name that
// vanishes without trace would record a smaller debt than the sender wrote.
func TestNoMemberSilentlyDropped(t *testing.T) {
	m := testMembers()
	bases := append(specBases(), phraseBases()...)
	cases := generateSpecVariants(bases)
	cases = append(cases, comboCases(bases)...)
	for _, c := range cases {
		r := Parse(c.text, c.row.who(), m, Options{})
		if r.Status != Understood || r.Intent != IntentAdd || len(r.Notes) > 0 {
			continue
		}
		me := m.Index(c.row.who())
		toks := tag(mergePhrases(expandAttached(tokenize(strings.TrimSpace(c.text)), m)), m, me)
		for _, mm := range mentionedMembers(toks, me) {
			key := m.Get(mm).Key
			found := false
			for _, l := range r.Lines {
				if l.Debtor == key || l.Creditor == key {
					found = true
				}
			}
			if !found {
				t.Errorf("%s named in %q but absent from %s", key, c.text, fmtLines(r.Lines))
			}
		}
	}
}
