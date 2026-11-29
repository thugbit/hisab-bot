package parser

// Free-form reasons.
//
// A reason may be a whole sentence: «… به من بخاطر اون شبی که رفتیم اسکالا
// پیستال رو گرفتیم و بعدش خوابیدیم». The words inside such a sentence look
// like structure (verbs, «و», quantity words, names, negation) but are only
// text. peelReasons finds the clause, cuts it out and leaves ONE opaque
// tkReason token in its place, so no later stage can misread a word of it.
//
// Two kinds of clause are recognised, and both need a COMPLETE segment in front
// of them (members, amount and a direction or split reading):
//
//  1. Introduced: «بخاطر», «به خاطر», «بابت», «برای», «واسه», «چون», or «که»
//     at the start of a clause. The introducer is dropped, everything after it
//     is the reason, and nothing inside is tagged: not verbs, connectors,
//     quantity words, negation, question words, split or exclusion words,
//     fillers, member names, numbers. It ends at the end of the message or
//     where a new segment clearly starts (a member right next to an amount).
//  2. Trailing free text without an introducer («ممد ۲۰۰ به من شام دیشب که
//     رفتیم و برگشتیم»). It is treated the same way, but the gates stay on:
//     a negation word or a question word inside it keeps the message
//     unintelligible, and it never swallows split or exclusion words from a
//     split-derived segment.
//
// «Complete» is decided by actually interpreting the message with the clause
// collapsed, so a clause that would take the direction or the people with it
// («۷۴۰ کشیدم برای بنزین بین ممد و عرفان», T3/T10) is never opened. A clause
// that holds split or exclusion words is additionally refused when it would
// change who pays («۷۰۰ ممد و عرفان بابت شام بدون من»): swallowing «بدون من»
// would silently turn ÷2 into ÷3.

// reasonIntroducers are the words that open an introduced reason. «که» is
// handled separately because it is only an introducer at the start of a clause.
var reasonIntroducers = map[string]bool{
	"بخاطر": true, "به خاطر": true, "بابت": true, "برای": true, "واسه": true, "چون": true,
}

// weakNumberWords are number words that are ordinary prose inside a sentence
// («بابت یه شام», «دو تا»); on their own they are never a second amount.
var weakNumberWords = map[string]bool{
	"یک": true, "یه": true, "دو": true, "سه": true, "چهار": true, "پنج": true,
	"شش": true, "شیش": true, "هفت": true, "هشت": true, "نه": true, "ده": true,
	"نیم": true, "ربع": true, "چارک": true,
}

// maxPeelTrials bounds the work per message: every trial interprets the whole
// message once.
const maxPeelTrials = 12

// peelReasons replaces every reason clause that follows a complete segment by
// a single tkReason token (see the package notes above).
func peelReasons(toks []tok, raw string, members *Members, senderIdx int, opt Options) []tok {
	if len(toks) < 3 {
		return toks
	}
	cur := toks
	trials := 0
	// Later clauses can make an earlier one complete (a global «به من» at the
	// end of the sentence), so rejected candidates get a second look.
	for pass := 0; pass < 3; pass++ {
		changed := false
		for i := 0; i < len(cur); i++ {
			if trials >= maxPeelTrials {
				return cur
			}
			next, at, tried, ok := tryPeel(cur, i, raw, members, senderIdx, opt)
			if tried {
				trials++
			}
			if ok {
				cur = next
				i = at // the tkReason token; the loop moves past it
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	return cur
}

// tryPeel tests the candidate clause that would start at token i. It returns
// the collapsed token slice and the index of the new tkReason token.
func tryPeel(cur []tok, i int, raw string, members *Members, senderIdx int,
	opt Options) (next []tok, at int, tried, ok bool) {

	introduced := isIntroducer(cur, i)
	if !introduced && !isFreeTextStart(cur, i) {
		return nil, 0, false, false
	}
	// Cheap precondition: something numeric must precede the clause.
	if !anyNumberish(cur[:i]) {
		return nil, 0, false, false
	}

	begin := i
	if introduced {
		begin = i + 1
	}
	for begin < len(cur) && cur[begin].kind == tkConj && cur[begin].text == "," {
		begin++
	}
	if begin >= len(cur) {
		return nil, 0, false, false
	}
	end := clauseEnd(cur, begin, opt)
	if !introduced {
		end = trimStructuralTail(cur, begin, end)
	}
	for end > begin && cur[end-1].kind == tkConj && cur[end-1].text == "," {
		end--
	}
	if end <= begin {
		return nil, 0, false, false
	}
	tail := cur[begin:end]

	// A second amount inside the clause is never silently swallowed: the
	// message stays what it was (multiple amounts, §8.4).
	if hasStrongAmount(cur, begin, end, opt) {
		return nil, 0, false, false
	}
	if !introduced {
		// Without an introducer the clause is only recognised when there is
		// something to neutralise, and never when a gate word lives in it.
		interior, gate := false, false
		for _, t := range tail {
			if t.kind != tkWord {
				interior = true
			}
			switch t.kind {
			case tkNegation, tkQuestion, tkCommand:
				gate = true
			}
			if t.text == "نه" {
				gate = true
			}
		}
		if !interior || gate {
			return nil, 0, false, false
		}
	}

	// The introducer (token i) is consumed together with the clause; for a
	// clause without one the replacement starts at i == begin.
	next = collapseTail(cur, i, begin, end)
	probe := make([]tok, len(next))
	copy(probe, next)
	res := interpret(probe, raw, members, senderIdx, opt)
	complete, splitDerived := segmentComplete(res)
	if !complete {
		return nil, 0, true, false
	}
	// Split or exclusion words belong to a split-derived expense: swallowing
	// them must not change who pays. A debt that names its direction or its
	// per-person amount outright is not affected by them; an expense is only
	// opened when reading the clause as structure would have produced the very
	// same lines.
	if splitDerived && hasSplitWords(tail) {
		orig := make([]tok, len(cur))
		copy(orig, cur)
		if !sameLines(interpret(orig, raw, members, senderIdx, opt), res) {
			return nil, 0, true, false
		}
	}
	return next, i, true, true
}

// sameLines reports two results that record the same debts (reasons aside).
func sameLines(a, b Result) bool {
	if a.Status != Understood || b.Status != Understood || len(a.Lines) != len(b.Lines) {
		return false
	}
	used := make([]bool, len(b.Lines))
	for _, x := range a.Lines {
		found := false
		for j, y := range b.Lines {
			if !used[j] && x.Debtor == y.Debtor && x.Creditor == y.Creditor && x.Amount == y.Amount {
				used[j], found = true, true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// isIntroducer reports whether toks[i] opens an introduced reason.
func isIntroducer(toks []tok, i int) bool {
	t := toks[i]
	switch t.kind {
	case tkWord, tkPrepFor, tkFiller:
	default:
		return false
	}
	if t.text == "که" {
		// «که» only opens a clause right after structure; after a reason word
		// («شام که رفتیم») it is part of the sentence.
		if i == 0 {
			return false
		}
		p := toks[i-1]
		return !(p.kind == tkWord && !isFiller(p.text))
	}
	if !reasonIntroducers[t.text] {
		return false
	}
	// «برای ممد», «برای من»: a beneficiary, not a reason (§8.5).
	if (t.text == "برای" || t.text == "واسه") && i+1 < len(toks) {
		switch toks[i+1].kind {
		case tkMember, tkSelf:
			return false
		}
	}
	return true
}

// isFreeTextStart reports the first plain word of a run of plain words, where
// a trailing reason without an introducer could begin.
func isFreeTextStart(toks []tok, i int) bool {
	t := toks[i]
	if t.kind != tkWord || isFiller(t.text) {
		return false
	}
	if i > 0 {
		p := toks[i-1]
		if p.kind == tkWord && !isFiller(p.text) {
			return false
		}
	}
	return true
}

// anyNumberish reports whether the tokens hold a number or a unit.
func anyNumberish(toks []tok) bool {
	for _, t := range toks {
		if t.isNumberish() {
			return true
		}
	}
	return false
}

// strongAmountTok reports a token that can only be part of a real amount: a
// digit literal, a unit/multiplier word, or a number word above ten.
func strongAmountTok(t tok) bool {
	if t.kind == tkReason {
		return false
	}
	if isLiteralNumber(t.text) {
		return true
	}
	if weakNumberWords[t.text] {
		return false
	}
	return t.isNumberish()
}

// strongAmount reports an amount occurrence made of at least one strong token.
func strongAmount(toks []tok, a amountOcc) bool {
	for i := a.s; i < a.e && i < len(toks); i++ {
		if strongAmountTok(toks[i]) {
			return true
		}
	}
	return false
}

// hasStrongAmount reports a real amount that starts inside [lo, hi).
func hasStrongAmount(toks []tok, lo, hi int, opt Options) bool {
	amounts, _ := findAmounts(toks, opt.moneyOptions())
	for _, a := range amounts {
		if a.s >= lo && a.s < hi && strongAmount(toks, a) {
			return true
		}
	}
	return false
}

// bridgeKind reports tokens that may sit between a member and its amount
// without breaking the pair: «ممد به من ۱۰۰», «ممد هرکدوم ۱۰۰», «به ممد ۱۰۰».
func bridgeKind(k tokKind) bool {
	switch k {
	case tkDirToMe, tkPerPerson, tkPrepTo, tkPrepFrom, tkPrepFor, tkPrepWith, tkSelf:
		return true
	}
	return false
}

// clauseEnd returns the token index where the clause starting at begin ends:
// the start of the next segment (a member right next to an amount, with the
// words that introduce it), or the end of the message.
func clauseEnd(toks []tok, begin int, opt Options) int {
	amounts, _ := findAmounts(toks, opt.moneyOptions())
	for _, a := range amounts {
		if a.s < begin || !strongAmount(toks, a) {
			continue
		}
		// «ممد ۱۰۰», «ممد به من ۱۰۰», «ممد هرکدوم ۱۰۰»: member before the amount.
		j := a.s - 1
		for j >= begin && bridgeKind(toks[j].kind) {
			j--
		}
		if j >= begin && toks[j].kind == tkMember {
			if s := leadStart(toks, j, begin); s > begin {
				return s
			}
			return begin
		}
		// «۱۰۰ ممد», «۱۰۰ به ممد»: member after the amount.
		j = a.e
		for j < len(toks) && bridgeKind(toks[j].kind) {
			j++
		}
		if j < len(toks) && toks[j].kind == tkMember {
			if s := leadStart(toks, a.s, begin); s > begin {
				return s
			}
			return begin
		}
	}
	return len(toks)
}

// leadStart walks back from token idx over the words that introduce a segment
// (connectors, «من», prepositions, «به من») and over a member list, never
// further than floor.
func leadStart(toks []tok, idx, floor int) int {
	i := idx
	for i-1 >= floor {
		p := toks[i-1]
		switch {
		case p.kind == tkConj || bridgeKind(p.kind):
			i--
			continue
		case p.kind == tkMember && i < len(toks) && toks[i].kind == tkConj:
			i--
			continue
		}
		break
	}
	return i
}

// trimStructuralTail shortens a clause without an introducer so it ends at its
// last reason-like token: trailing markers («بدهکاره», «بدون من», a name)
// stay structure, exactly as they are read today.
func trimStructuralTail(toks []tok, begin, end int) int {
	for end > begin {
		switch toks[end-1].kind {
		case tkWord, tkNumber, tkQuantity:
			return end
		}
		end--
	}
	return end
}

// collapseTail replaces toks[from:end) by one tkReason token spanning the
// clause text toks[begin:end). Tokens before from and from end are kept.
func collapseTail(toks []tok, from, begin, end int) []tok {
	out := make([]tok, 0, len(toks)-(end-from)+1)
	out = append(out, toks[:from]...)
	out = append(out, tok{
		kind:   tkReason,
		member: -1,
		amount: -1,
		start:  toks[begin].start,
		end:    toks[end-1].end,
	})
	out = append(out, toks[end:]...)
	return out
}

// segmentComplete reports whether an interpretation is a finished ADD (or a
// «هرکدوم؟» clarification that already knows the direction), and whether it is
// an expense whose participants came from the split reading (E1–E8) rather
// than from a stated direction or per-person amount.
func segmentComplete(res Result) (complete, splitDerived bool) {
	switch res.Status {
	case Understood:
		if res.Intent != IntentAdd || len(res.Lines) == 0 {
			return false, false
		}
		for _, g := range res.Groups {
			if g.Label == "خروج" {
				splitDerived = true
			}
		}
		return true, splitDerived
	case Clarify:
		if res.Clarify != nil && res.Clarify.Case == CaseSplitAmongList {
			return true, false
		}
	}
	return false, false
}

// hasSplitWords reports split, exclusion or per-person words inside a clause.
func hasSplitWords(toks []tok) bool {
	for _, t := range toks {
		switch t.kind {
		case tkSplit, tkExclude, tkPerPerson:
			return true
		}
		if allMembersWords[t.text] || twoPersonWords[t.text] {
			return true
		}
	}
	return false
}
