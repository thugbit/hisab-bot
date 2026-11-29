package parser

import "strings"

// Persian hints shared by several failure paths.
const (
	missingPersonHint = "متوجه نشدم؛ کیو میگی؟ مثلاً: عرفان به من ۲۰۰ بستنی"
	missingAmountHint = "مبلغ رو بنویس، مثلاً: عرفان به من ۲۰۰ بستنی"
	accessHint        = "فقط حساب‌هایی که خودت توشون هستی رو میتونی ثبت کنی"
)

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
func unknownCandidate(toks []tok) (string, bool) {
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
		return t.text, true
	}
	return "", false
}

// hasSplitTrigger reports whether the sentence carries an expense, split or
// exclusion marker (§8.3), which is what separates an expense from §8.8
// clarification case 1.
func hasSplitTrigger(toks []tok) bool {
	for _, t := range toks {
		if t.kind == tkSplit || t.kind == tkExclude {
			return true
		}
	}
	return false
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
// پیتزا» stay verbatim, trims, collapses whitespace and caps at 40 runes.
func reasonText(raw string, toks []tok, lo, hi int) string {
	first, last := -1, -1
	for i := lo; i < hi && i < len(toks); i++ {
		if !isReasonToken(toks[i]) {
			continue
		}
		if first < 0 {
			first = i
		}
		last = i
	}
	if first < 0 {
		return ""
	}
	s, e := toks[first].start, toks[last].end
	if s < 0 || e > len(raw) || s >= e {
		return ""
	}
	out := collapseSpace(raw[s:e])
	if r := []rune(out); len(r) > maxReasonLen {
		out = string(r[:maxReasonLen])
	}
	return strings.TrimSpace(out)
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
			return unintelligible(ReasonSelfDebt, "حساب با خودت نمیشه ثبت کرد")
		}
		if l.Debtor != me && l.Creditor != me {
			return unintelligible(ReasonAccess, accessHint)
		}
		if l.Amount <= 0 {
			return unintelligible(ReasonInvalidAmount, "مبلغ نامعتبره")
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
// sender shown as «تو».
func participantNames(p []int, senderIdx int, members *Members) []string {
	out := make([]string, 0, len(p))
	for _, i := range p {
		if i == senderIdx {
			out = append(out, "تو")
		} else {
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
