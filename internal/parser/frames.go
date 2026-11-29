package parser

// Direction frames (§8.2). Every frame is evaluated over the whole token
// stream but is bound to one specific member, so multi-segment messages can
// carry different directions per segment.

// wordSets used by the frames.
var (
	giveVerbs = map[string]bool{
		"دادم": true, "قرض دادم": true, "ریختم": true, "پرداختم": true,
		"کارت به کارت کردم": true, "پول دادم": true, "دادی": true,
	}
	receiveVerbs = map[string]bool{
		"گرفتم": true, "قرض گرفتم": true, "گرفتن": true,
	}
	claimVerbs = map[string]bool{
		"طلب دارم": true, "طلبم": true, "طلب داره": true, "طلب داری": true,
	}
	theyBoughtVerbs = map[string]bool{
		"گرفت": true, "خرید": true, "حساب کرد": true, "پرداخت کرد": true,
		"خریدن": true, "پرداخت": true,
	}
	iBoughtVerbs = map[string]bool{
		"گرفتم": true, "خریدم": true, "حساب کردم": true, "پرداختم": true,
	}
	theyGaveVerbs = map[string]bool{
		"داد": true, "ریخت": true, "دادن": true, "ریختن": true,
	}
	theyPaidVerbs = map[string]bool{
		"حساب کرد": true, "خرج کرد": true, "داد": true, "کشید": true,
		"پرداخت": true, "پرداخت کرد": true,
	}
)

// isSelfTok reports whether the token means the sender.
func isSelfTok(t tok, senderIdx int) bool {
	return t.kind == tkSelf || (t.kind == tkMember && t.member == senderIdx)
}

// matchDirPair finds the canonical «X به Y N» frame (§8.2), where both X and
// Y are participants. It deliberately ignores «به من», which is merged into
// tkDirToMe before tagging.
func matchDirPair(toks []tok, senderIdx int) (dirResult, bool) {
	for i := 0; i+2 < len(toks); i++ {
		if toks[i].kind != tkMember || toks[i].member == senderIdx {
			continue
		}
		if toks[i+1].kind != tkPrepTo {
			continue
		}
		n := toks[i+2]
		if n.kind != tkMember {
			continue
		}
		return dirResult{kind: dirPair, a: toks[i].member, b: n.member}, true
	}
	return dirResult{}, false
}

// matchMemberDir evaluates the ordered frame list for one member. It returns
// dirNone when no frame applies.
func matchMemberDir(toks []tok, m, senderIdx int) dirKind {
	// R1: «من به X …» / «علی به X …» → I owe X.
	for i := 0; i+2 < len(toks); i++ {
		if !isSelfTok(toks[i], senderIdx) {
			continue
		}
		if toks[i+1].kind != tkPrepTo {
			continue
		}
		if toks[i+2].kind == tkMember && toks[i+2].member == m {
			return dirIOwe
		}
	}

	// R2: «از X … طلب دارم» → X owes me.
	if hasPrepObject(toks, tkPrepFrom, m) && hasAnyVerb(toks, claimVerbs) {
		return dirTheyOwe
	}

	// R3: «X برام … گرفت/خرید/حساب کرد» → I owe X.
	if idx, ok := indexOfMember(toks, m); ok {
		for j := idx + 1; j < len(toks); j++ {
			if toks[j].kind == tkPrepFor && j+1 < len(toks) &&
				isSelfTok(toks[j+1], senderIdx) && hasVerbAfter(toks, j, theyBoughtVerbs) {
				return dirIOwe
			}
		}
	}

	// R4: «برای X … گرفتم/خریدم» → X owes me.
	if hasPrepObject(toks, tkPrepFor, m) && hasAnyVerb(toks, iBoughtVerbs) {
		return dirTheyOwe
	}

	// R5: «به X … دادم/قرض دادم» → X owes me.
	if hasPrepObject(toks, tkPrepTo, m) && hasAnyVerb(toks, giveVerbs) {
		return dirTheyOwe
	}

	// R6: «از X … گرفتم» → I owe X.
	if hasPrepObject(toks, tkPrepFrom, m) && hasAnyVerb(toks, receiveVerbs) {
		return dirIOwe
	}

	// R7: «X … بهم داد» / «X داد بهم» → I owe X.
	if idx, ok := indexOfMember(toks, m); ok {
		if hasDirToMe(toks) && hasVerbAfter(toks, idx, theyGaveVerbs) {
			return dirIOwe
		}
	}

	// R8: any «به من» marker → X owes me.
	if hasDirToMe(toks) {
		return dirTheyOwe
	}
	return dirNone
}

// hasDirToMe reports a «به من» marker anywhere in the stream.
func hasDirToMe(toks []tok) bool {
	for _, t := range toks {
		if t.kind == tkDirToMe {
			return true
		}
	}
	return false
}

// hasDirectionCue reports any direction-ish marker, used to distinguish a
// self-debt sentence from a message with no person at all.
func hasDirectionCue(toks []tok) bool {
	for _, t := range toks {
		switch t.kind {
		case tkDirToMe, tkPrepTo, tkPrepFrom, tkPrepFor, tkVerb:
			return true
		}
	}
	return false
}

// hasPrepObject reports whether the given preposition is immediately
// followed by the member token.
func hasPrepObject(toks []tok, prep tokKind, m int) bool {
	for i := 0; i+1 < len(toks); i++ {
		if toks[i].kind == prep && toks[i+1].kind == tkMember &&
			toks[i+1].member == m {
			return true
		}
	}
	return false
}

// indexOfMember returns the first token index carrying the member.
func indexOfMember(toks []tok, m int) (int, bool) {
	for i, t := range toks {
		if t.kind == tkMember && t.member == m {
			return i, true
		}
	}
	return 0, false
}

// hasAnyVerb reports whether any token text is in the given verb set.
func hasAnyVerb(toks []tok, set map[string]bool) bool {
	for _, t := range toks {
		if set[t.text] {
			return true
		}
	}
	return false
}

// hasVerbAfter reports whether a verb from the set appears at or after i.
func hasVerbAfter(toks []tok, i int, set map[string]bool) bool {
	for j := i; j < len(toks); j++ {
		if set[toks[j].text] {
			return true
		}
	}
	return false
}

// theyPaid reports E8: a member is the subject of a paid-for verb.
func theyPaid(toks []tok, senderIdx int, members *Members) (int, bool) {
	for i := 0; i+1 < len(toks); i++ {
		if toks[i].kind != tkMember || toks[i].member == senderIdx {
			continue
		}
		// The verb must follow the member within a few tokens and must not
		// belong to a different member's clause.
		for j := i + 1; j < len(toks) && j <= i+3; j++ {
			if toks[j].kind == tkMember {
				break
			}
			if theyPaidVerbs[toks[j].text] {
				return toks[i].member, true
			}
		}
	}
	return 0, false
}
