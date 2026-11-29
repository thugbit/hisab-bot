package parser

import "strings"

// memberMentions returns the distinct member indices named in the stream,
// in order of first appearance. The sender's own name counts as themselves.
func memberMentions(toks []tok) []int {
	var out []int
	seen := map[int]bool{}
	for _, t := range toks {
		if t.kind == tkMember && t.member >= 0 && !seen[t.member] {
			seen[t.member] = true
			out = append(out, t.member)
		}
	}
	return out
}

// nonSelfMembers filters the sender out of a mention list.
func nonSelfMembers(mentions []int, senderIdx int) []int {
	var out []int
	for _, m := range mentions {
		if m != senderIdx {
			out = append(out, m)
		}
	}
	return out
}

// hasSelf reports whether the sender referred to themselves.
func hasSelf(toks []tok, senderIdx int) bool {
	for _, t := range toks {
		if isSelfTok(t, senderIdx) {
			return true
		}
	}
	return false
}

// isSelfMember reports whether a member index is the sender.
func isSelfMember(m, senderIdx int) bool { return m == senderIdx }

// unknownCandidate finds the word that looks like a person's name but is not
// a known alias (§8.9). It only considers tokens that could plausibly be a
// name: plain words that are not fillers, greetings or commands, and that are
// not glued to a count («۲ تا پیتزا» — «پیتزا» is the reason, not a name).
// A word sitting right next to a direction cue («سارا به من», «به سارا»)
// wins over an earlier plain word, which is more likely the reason.
//
// With needCue (messages that carry no amount) the sentence must also look
// like a debt statement; otherwise it is chit-chat and nothing is named.
func unknownCandidate(toks []tok, raw string, needCue bool) (string, bool) {
	cue := false
	for _, t := range toks {
		switch t.kind {
		case tkDirToMe, tkVerb, tkSettlePhrase:
			cue = true
		}
	}
	first := -1
	for i, t := range toks {
		if t.kind != tkWord {
			continue
		}
		if isFiller(t.text) || greetingWords[t.text] || commandWords[t.text] {
			continue
		}
		if i > 0 {
			prev := toks[i-1]
			if prev.kind == tkQuantity || prev.kind == tkNumber ||
				prev.kind == tkUnit || prev.kind == tkPerPerson {
				continue
			}
		}
		if nextToCue(toks, i) {
			return spellingOf(raw, t), true
		}
		if first < 0 {
			first = i
		}
	}
	if first >= 0 && (cue || !needCue) {
		return spellingOf(raw, toks[first]), true
	}
	return "", false
}

// nextToCue reports whether token i touches a direction cue: a «به من»
// marker, a preposition before it, or a predicate right after it.
func nextToCue(toks []tok, i int) bool {
	if i > 0 {
		switch toks[i-1].kind {
		case tkDirToMe, tkPrepTo, tkPrepFrom, tkPrepFor, tkPrepWith:
			return true
		}
	}
	if i+1 < len(toks) {
		switch toks[i+1].kind {
		case tkDirToMe, tkVerb:
			return true
		}
	}
	return false
}

// spellingOf returns the word as the user typed it (normalisation would turn
// Arabic letters into Persian ones), falling back to the token text.
func spellingOf(raw string, t tok) string {
	if t.start >= 0 && t.end <= len(raw) && t.start < t.end {
		if s := strings.TrimSpace(strings.ToValidUTF8(raw[t.start:t.end], "")); s != "" {
			return capRunes(s, 24)
		}
	}
	return capRunes(t.text, 24)
}

// unknownInList finds an unknown word joined to a known member by «و»/«،» —
// «عرفان و سارا …». Such a word is a person we do not know, not a reason, and
// dropping it would silently record a smaller debt than the sender meant.
func unknownInList(toks []tok, raw string) (string, bool) {
	for i := 2; i < len(toks); i++ {
		t := toks[i]
		if t.kind != tkWord || toks[i-1].kind != tkConj || toks[i-2].kind != tkMember {
			continue
		}
		if isFiller(t.text) || greetingWords[t.text] || commandWords[t.text] || !looksLikeName(t.text) {
			continue
		}
		return spellingOf(raw, t), true
	}
	return "", false
}

// looksLikeName filters out words that cannot be a person: single letters.
func looksLikeName(w string) bool { return len([]rune(w)) >= 2 }

// hasSplitTrigger reports whether the sentence carries an expense, split or
// exclusion marker (§8.3), which is what separates an expense from §8.8
// clarification case 1.
func hasSplitTrigger(toks []tok, senderIdx int) bool {
	for _, t := range toks {
		if t.kind == tkSplit || t.kind == tkExclude {
			return true
		}
	}
	return selfInclusion(toks, senderIdx)
}

// selfInclusion reports an explicit participant list that names the sender
// next to another member: «من و ممد», «ممد و من», «با من و ممد» (§8.3).
func selfInclusion(toks []tok, senderIdx int) bool {
	for i, t := range toks {
		if !isSelfTok(t, senderIdx) {
			continue
		}
		if i > 0 && toks[i-1].kind == tkPrepWith {
			return true
		}
		if i+2 < len(toks) && toks[i+1].kind == tkConj && toks[i+2].kind == tkMember &&
			toks[i+2].member != senderIdx {
			return true
		}
		if i >= 2 && toks[i-1].kind == tkConj && toks[i-2].kind == tkMember &&
			toks[i-2].member != senderIdx {
			return true
		}
	}
	return false
}

// hasHalfWord reports E6's «نصف» / «نصفش».
func hasHalfWord(toks []tok) bool {
	return hasWord(toks, "نصف") || hasWord(toks, "نصفش")
}

// allMembersWords force the whole group as participants (E2).
var allMembersWords = map[string]bool{
	"سه نفری": true, "سه نفره": true, "سهنفری": true, "سهنفره": true,
	"چهار نفری": true, "بین همه": true, "بینهمه": true, "همه": true,
	"همگی": true, "همه با هم": true,
}

// twoPersonWords select exactly two participants (E4).
var twoPersonWords = map[string]bool{
	"دو نفری": true, "دو نفره": true, "دونفری": true, "دونفره": true,
}

// participants applies rules E1–E4 to decide who shares an expense.
func participants(toks []tok, mentions []int, senderIdx int, members *Members) []int {
	uniq := dedupe(mentions)
	all := false
	two := false
	excl := false
	for _, t := range toks {
		if allMembersWords[t.text] {
			all = true
		}
		if twoPersonWords[t.text] {
			two = true
		}
		if t.kind == tkExclude {
			excl = true
		}
	}

	switch {
	case all && excl:
		return nil // contradiction: «سه نفری» with «بدون من» (E4)
	case all:
		out := make([]int, 0, members.Len())
		for i := 0; i < members.Len(); i++ {
			out = append(out, i)
		}
		return out
	case two:
		n := len(nonSelfMembers(uniq, senderIdx))
		switch n {
		case 1:
			return union(uniq, []int{senderIdx})
		case 2:
			if hasSelf(toks, senderIdx) {
				return nil // «دو نفری» but three people named: contradiction (E4)
			}
			return uniq
		default:
			return nil
		}
	case excl:
		out := nonSelfMembers(uniq, senderIdx)
		if len(out) == 0 {
			return nil
		}
		return out
	default:
		return union(uniq, []int{senderIdx})
	}
}

// dedupe removes repeated indices while preserving order.
func dedupe(in []int) []int {
	seen := map[int]bool{}
	var out []int
	for _, v := range in {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// union returns a ∪ b, order preserved, duplicates removed.
func union(a, b []int) []int {
	return dedupe(append(append([]int{}, a...), b...))
}

// onlyConjunction reports whether the token window [lo, hi) contains only
// conjunctions and whitespace-carrying tokens — i.e. the two amounts are
// welded by «و» with nothing between them.
func onlyConjunction(toks []tok, lo, hi int) bool {
	if lo >= hi {
		return true
	}
	for i := lo; i < hi && i < len(toks); i++ {
		if toks[i].kind != tkConj {
			return false
		}
	}
	return true
}

// allSame reports whether every entry of dirs equals kind.
func allSame(dirs map[int]dirKind, kind dirKind) bool {
	for _, d := range dirs {
		if d != kind {
			return false
		}
	}
	return len(dirs) > 0
}

// findNearestMemberTok assigns an amount to the closest unclaimed member
// token, preferring the token before the amount and falling back to the next
// one after it (§8.6). It returns the token index, or -1 when every member
// token is already taken.
func findNearestMemberTok(toks []tok, a amountOcc, used []bool, senderIdx int) int {
	for i := a.s - 1; i >= 0; i-- {
		if toks[i].kind == tkMember && !used[i] {
			used[i] = true
			return i
		}
	}
	for i := a.e; i < len(toks); i++ {
		if toks[i].kind == tkMember && !used[i] {
			used[i] = true
			return i
		}
	}
	return -1
}

// isReasonToken reports whether a token survives into the reason (§8.5).
func isReasonToken(t tok) bool {
	switch t.kind {
	case tkReason:
		return true
	case tkMember, tkSelf, tkDirToMe, tkPrepTo, tkPrepFrom, tkPrepFor, tkPrepWith,
		tkConj, tkSplit, tkExclude, tkPerPerson, tkSettlePhrase, tkVerb,
		tkCommand, tkQuestion, tkNegation, tkUnit:
		return false
	}
	if t.amount >= 0 {
		return false // consumed by an amount
	}
	return !isFiller(t.text)
}

// reasonText slices the user's original spelling for the reason (§8.5).
// It keeps the first and last surviving token's span so counts like «۲ تا
// پیتزا» stay verbatim, trims and collapses whitespace. An opaque reason
// clause (tkReason) is its own piece: words before it keep today's
// first-to-last span, the clause follows verbatim, and the introducer word
// that opened it is never part of either. The result is capped by capReason.
func reasonText(raw string, toks []tok, lo, hi int) string {
	var parts []string
	first, last := -1, -1
	span := func(a, b int) {
		if a < 0 || b < a || b >= len(toks) {
			return
		}
		s, e := toks[a].start, toks[b].end
		if s < 0 || e > len(raw) || s >= e {
			return
		}
		if p := collapseSpace(raw[s:e]); p != "" {
			parts = append(parts, p)
		}
	}
	for i := lo; i < hi && i < len(toks); i++ {
		if !isReasonToken(toks[i]) {
			continue
		}
		if toks[i].kind == tkReason {
			span(first, last)
			first, last = -1, -1
			span(i, i)
			continue
		}
		if first < 0 {
			first = i
		}
		last = i
	}
	span(first, last)
	return capReason(strings.Join(parts, " "))
}

// capReason limits a reason to maxReasonLen runes. A longer text is cut at
// the last word boundary that leaves room for «…» (so the result is never
// longer than the cap); a single unbroken word is cut hard.
func capReason(s string) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= maxReasonLen {
		return s
	}
	limit := maxReasonLen - 1 // room for the ellipsis
	cut := limit
	for i := limit; i > 0; i-- {
		if r[i] == ' ' {
			cut = i
			break
		}
	}
	return strings.TrimSpace(string(r[:cut])) + "…"
}

// collapseSpace trims and collapses runs of whitespace into single spaces and
// drops any byte sequence that is not valid UTF-8 (the tokenizer can slice a
// malformed input at a non-rune boundary, and Telegram text is always valid
// UTF-8, so a corrupt reason would only ever be noise).
func collapseSpace(s string) string {
	return strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " ")
}

// mentionedMembers returns the distinct non-sender member indices that appear
// as name tokens, in first-appearance order.
func mentionedMembers(toks []tok, senderIdx int) []int {
	var out []int
	seen := map[int]bool{}
	for _, t := range toks {
		if t.kind != tkMember || t.member < 0 || t.member == senderIdx || seen[t.member] {
			continue
		}
		seen[t.member] = true
		out = append(out, t.member)
	}
	return out
}

// clarify builds an §8.8 clarification result.
func clarify(c ClarificationCase, ctx string, opts []string, ms []int, amt int64) Result {
	return Result{
		Status: Clarify,
		Clarify: &Clarification{
			Case:      c,
			Context:   ctx,
			Options:   opts,
			MemberIdx: append([]int(nil), ms...),
			Amount:    amt,
		},
	}
}

// validate enforces §3.6 (pair scoping) and §4.1 (no self-debt) on the
// finished line set. Any violation is terminal.
func validate(res Result, senderIdx int, members *Members) Result {
	me := members.Get(senderIdx).Key
	for _, l := range res.Lines {
		if l.Debtor == l.Creditor {
			return unintelligible(ReasonSelfDebt, hintSelfDebt)
		}
		if l.Debtor != me && l.Creditor != me {
			return unintelligible(ReasonAccess, hintAccess)
		}
		if l.Amount <= 0 {
			return unintelligible(ReasonInvalidAmount, hintInvalidAmount)
		}
	}
	return res
}

// ceilDiv divides a by b rounding up to 1 toman (§4.1).
func ceilDiv(a, b int64) int64 {
	if b <= 0 {
		return 0
	}
	return (a + b - 1) / b
}

// orDash renders an empty reason as the spec's placeholder.
func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// displayName renders a member key for the card: the sender is «تو».
func displayName(members *Members, key string, senderIdx int) string {
	if key == members.Get(senderIdx).Key {
		return "تو"
	}
	if i := members.Index(key); i >= 0 {
		return members.Get(i).DisplayName
	}
	return key
}

// participantNames renders participants for the confirmation card, with the
// sender shown first as «تو» (§8.10: «سه‌نفره (تو، ممد، عرفان)»).
func participantNames(p []int, senderIdx int, members *Members) []string {
	out := make([]string, 0, len(p))
	for _, i := range p {
		if i == senderIdx {
			out = append(out, "تو")
		}
	}
	for _, i := range p {
		if i != senderIdx {
			out = append(out, members.Get(i).DisplayName)
		}
	}
	return out
}

// hasWord reports whether any token carries the exact text.
func hasWord(toks []tok, w string) bool {
	for _, t := range toks {
		if t.text == w {
			return true
		}
	}
	return false
}

// capRunes truncates s to at most n runes.
func capRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
