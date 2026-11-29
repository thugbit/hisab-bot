package parser

// Direction frames (§8.2). A frame is evaluated over one window of tokens (a
// whole single-amount message, or one segment of a multi-amount message) and
// is bound to one specific member, so segments can carry different
// directions.
//
// All frames are tried and their verdicts collected: one distinct verdict
// wins, two different verdicts are a conflict (the parser never guesses), and
// the bare «به من» marker only decides when no more specific frame matched.

// wordSets used by the frames.
var (
	// giveVerbs: I handed X money → X owes me.
	giveVerbs = map[string]bool{
		"دادم": true, "قرض دادم": true, "ریختم": true, "پرداختم": true,
		"کارت به کارت کردم": true, "پول دادم": true, "دادی": true,
	}
	// receiveVerbs: I took money from X → I owe X.
	receiveVerbs = map[string]bool{
		"گرفتم": true, "قرض گرفتم": true, "گرفتن": true,
	}
	// claimFirst: «از X … طلب دارم» → X owes me.
	claimFirst = map[string]bool{"طلب دارم": true, "طلبم": true}
	// claimThird: «X ازم … طلب داره» → I owe X.
	claimThird = map[string]bool{"طلب داره": true, "طلب دارد": true, "طلب داری": true}
	// iBoughtVerbs: I paid for X → X owes me.
	iBoughtVerbs = map[string]bool{
		"گرفتم": true, "خریدم": true, "حساب کردم": true, "پرداختم": true,
	}
	// theyActVerbs: X paid / bought / gave for me → I owe X.
	theyActVerbs = map[string]bool{
		"گرفت": true, "خرید": true, "حساب کرد": true, "پرداخت کرد": true,
		"خریدن": true, "پرداخت": true, "داد": true, "ریخت": true, "دادن": true,
		"ریختن": true, "کشید": true, "خرج کرد": true,
	}
	// theyPaidVerbs: E8 verbs, X is the payer in a split.
	theyPaidVerbs = map[string]bool{
		"حساب کرد": true, "خرج کرد": true, "داد": true, "کشید": true,
		"پرداخت": true, "پرداخت کرد": true,
	}
	// iOweVerbs are first-person «I owe» predicates.
	iOweVerbs = map[string]bool{
		"بدهکارم": true, "بدم": true, "بدهکاریم": true, "بدهیم": true,
	}
)

// isSelfTok reports whether the token means the sender.
func isSelfTok(t tok, senderIdx int) bool {
	return t.kind == tkSelf || (t.kind == tkMember && t.member == senderIdx)
}

// matchDirPair finds the canonical «X به Y N» frame (§8.2), where both X and
// Y are participants, and its «X از Y N طلب داره» twin. It deliberately
// ignores «به من», which is merged into tkDirToMe before tagging.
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
	// «X از Y … طلب داره»: Y owes X.
	for i := 0; i+2 < len(toks); i++ {
		if toks[i].kind != tkMember || toks[i].member == senderIdx {
			continue
		}
		if toks[i+1].kind != tkPrepFrom || toks[i+2].kind != tkMember {
			continue
		}
		if hasAnyVerb(toks[i+3:], claimThird) {
			return dirResult{kind: dirPair, a: toks[i+2].member, b: toks[i].member}, true
		}
	}
	return dirResult{}, false
}

// memberDir evaluates every frame for member m over the window and returns
// the single verdict, dirNone when nothing applies, or dirConflict when two
// frames disagree.
//
// Structure (prepositions, spans) is read from the window; the sentence-final
// predicate («… دادم», «… طلب دارم», «… بدهکارم») is read from the whole
// message, because «به ممد ۱۰۰ و به عرفان ۲۰۰ دادم» puts one verb after both
// segments.
func memberDir(w, all []tok, m, senderIdx int) dirKind {
	verdicts := map[dirKind]bool{}
	set := func(k dirKind) { verdicts[k] = true }

	hasGive := hasAnyVerb(all, giveVerbs)
	hasReceive := hasAnyVerb(all, receiveVerbs)
	hasIOwe := hasAnyVerb(all, iOweVerbs)
	hasClaimFirst := hasAnyVerb(all, claimFirst)

	// A. «به X … بدهکارم», «بدهیم به X», «باید به X … بدم» → I owe X.
	if hasIOwe && hasPrepObject(w, tkPrepTo, m) {
		set(dirIOwe)
	}
	// A'. «من به X …» → I owe X, unless a verb says money moved the other way
	// («من به عرفان ۲۰۰ دادم» is a loan, not a debt).
	if !hasGive && !hasReceive {
		for i := 0; i+2 < len(w); i++ {
			if isSelfTok(w[i], senderIdx) && w[i+1].kind == tkPrepTo &&
				w[i+2].kind == tkMember && w[i+2].member == m {
				set(dirIOwe)
			}
		}
	}
	// B. «از X … طلب دارم», «طلبم از X» → X owes me.
	if hasClaimFirst && hasPrepObject(w, tkPrepFrom, m) {
		set(dirTheyOwe)
	}
	// B'. «از X … گرفتم / قرض گرفتم» → I owe X.
	if hasReceive && hasPrepObject(w, tkPrepFrom, m) {
		set(dirIOwe)
	}
	// C. «X برام … گرفت/خرید/حساب کرد/ریخت», «X … بهم داد», «X حساب کرد …
	// برای من», «X پول … منو داد» → I owe X. The verb normally follows the
	// member; with a single member in the window any order is unambiguous.
	if span, ok := spanAfterMember(w, m); ok {
		if singleMember(w, m) {
			span = w // several members would restrict the verb to this member's own span
		}
		if hasMeMarker(w) && hasAnyVerb(span, theyActVerbs) {
			set(dirIOwe)
		}
		// C'. «X ازم … طلب داره» → I owe X.
		if hasAnyVerb(span, claimThird) && hasFromMe(w) {
			set(dirIOwe)
		}
	}
	// E. I paid on behalf of X → X owes me.
	if hasPrepObject(w, tkPrepFor, m) && (hasAnyVerb(all, iBoughtVerbs) || hasGive) {
		set(dirTheyOwe)
	}
	if hasPrepObject(w, tkPrepTo, m) && hasGive {
		set(dirTheyOwe)
	}
	// E'. «پول … X رو … دادم» → X owes me.
	if hasGive && memberFollowedByRa(w, m) {
		set(dirTheyOwe)
	}
	// F. «X (باید) … بده» → X owes me.
	if span, ok := spanAfterMember(w, m); ok && hasWordIn(span, "بده") && !hasIOwe {
		set(dirTheyOwe)
	}

	switch len(verdicts) {
	case 0:
		// G. A bare «به من» marker: X owes me.
		if hasDirToMe(w) && containsMember(w, m) {
			return dirTheyOwe
		}
		return dirNone
	case 1:
		for k := range verdicts {
			return k
		}
	}
	return dirConflict
}

// spanAfterMember returns the tokens from the first mention of m up to (not
// including) the next different member mention.
func spanAfterMember(w []tok, m int) ([]tok, bool) {
	for i, t := range w {
		if t.kind == tkMember && t.member == m {
			j := i + 1
			for j < len(w) && !(w[j].kind == tkMember && w[j].member != m) {
				j++
			}
			return w[i+1 : j], true
		}
	}
	return nil, false
}

// singleMember reports that m is the only non-self member in the window.
func singleMember(w []tok, m int) bool {
	for _, t := range w {
		if t.kind == tkMember && t.member != m {
			return false
		}
	}
	return true
}

// containsMember reports whether the window mentions member m.
func containsMember(w []tok, m int) bool {
	for _, t := range w {
		if t.kind == tkMember && t.member == m {
			return true
		}
	}
	return false
}

// hasMeMarker reports a first-person object marker: «به من/بهم», «برای من»,
// «از من», or «منو» («من» followed by the object marker «رو»).
func hasMeMarker(w []tok) bool {
	for i, t := range w {
		switch {
		case t.kind == tkDirToMe:
			return true
		case t.kind == tkSelf && i > 0 && (w[i-1].kind == tkPrepFor ||
			w[i-1].kind == tkPrepFrom || w[i-1].kind == tkPrepTo):
			return true
		case t.kind == tkSelf && i+1 < len(w) && isRaWord(w[i+1].text):
			return true
		}
	}
	return false
}

// hasFromMe reports «ازم» («از من»).
func hasFromMe(w []tok) bool {
	for i := 0; i+1 < len(w); i++ {
		if w[i].kind == tkPrepFrom && w[i+1].kind == tkSelf {
			return true
		}
	}
	return false
}

// memberFollowedByRa reports «X رو» / «X را».
func memberFollowedByRa(w []tok, m int) bool {
	for i := 0; i+1 < len(w); i++ {
		if w[i].kind == tkMember && w[i].member == m && isRaWord(w[i+1].text) {
			return true
		}
	}
	return false
}

func isRaWord(s string) bool { return s == "رو" || s == "را" }

// hasWordIn reports whether any token in the window has exactly this text.
func hasWordIn(w []tok, s string) bool {
	for _, t := range w {
		if t.text == s {
			return true
		}
	}
	return false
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

// hasAnyVerb reports whether any token text is in the given verb set.
func hasAnyVerb(toks []tok, set map[string]bool) bool {
	for _, t := range toks {
		if set[t.text] {
			return true
		}
	}
	return false
}

// theyPaid reports E8: a member is the subject of a paid-for verb. The verb
// may sit anywhere after the member as long as no other member intervenes, so
// «عرفان ۹۰۰ هزار تومن شام حساب کرد» works like «عرفان ۹۰۰ شام حساب کرد».
func theyPaid(toks []tok, senderIdx int, members *Members) (int, bool) {
	for i := 0; i+1 < len(toks); i++ {
		if toks[i].kind != tkMember || toks[i].member == senderIdx {
			continue
		}
		for j := i + 1; j < len(toks); j++ {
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
