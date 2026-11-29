package parser

import (
	"strings"

	"github.com/thugbit/hisab-bot/internal/money"
)

// dirKind is the resolved direction between a member and the sender.
type dirKind int

const (
	dirNone     dirKind = iota
	dirTheyOwe          // the member owes the sender
	dirIOwe             // the sender owes the member
	dirPair             // two non-sender members: A owes B
	dirConflict         // two frames disagree: never guess
)

// dirResult carries a direction plus, for dirPair, the two endpoints.
type dirResult struct {
	kind dirKind
	a, b int // member indices for dirPair
}

// resolve turns a tagged token stream into lines, a clarification or an
// unintelligible result (§8.6–§8.9).
func resolve(toks []tok, amounts []amountOcc, perPersonIdx int,
	members *Members, senderIdx int, opt Options, raw string) Result {

	if len(amounts) > maxSegments {
		return unintelligible(ReasonTooLong, hintTooLong)
	}

	mentions := memberMentions(toks)
	selfMentioned := hasSelf(toks, senderIdx)

	// «عرفان و سارا …»: an unknown name inside a list must not be silently
	// dropped from the debt (§8.9).
	if name, ok := unknownInList(toks, raw); ok {
		return unintelligible(ReasonUnknownName, unknownNameHint(name))
	}

	// No amount at all: settle was already tried by the caller.
	if len(amounts) == 0 {
		if len(mentions) == 0 {
			if selfMentioned && hasDirectionCue(toks) {
				return unintelligible(ReasonSelfDebt, hintSelfDebt)
			}
			if name, ok := unknownCandidate(toks, raw, true); ok {
				return unintelligible(ReasonUnknownName, unknownNameHint(name))
			}
			// No amount, no person, no debt wording: chit-chat.
			return unintelligible(ReasonGreeting, hintGreeting)
		}
		return unintelligible(ReasonMissingAmount, hintMissingAmount)
	}

	// Per-person amounts (E5) are resolved before segmentation because they
	// may be accompanied by a total in the same message.
	if perPersonIdx >= 0 {
		return resolvePerPerson(toks, amounts, perPersonIdx, members, senderIdx, raw)
	}

	if len(amounts) == 1 {
		return resolveSingle(toks, amounts[0], mentions, selfMentioned,
			members, senderIdx, opt, raw)
	}
	return resolveMulti(toks, amounts, mentions, members, senderIdx, opt, raw)
}

// resolveSingle handles a message carrying exactly one amount (§8.6).
func resolveSingle(toks []tok, a amountOcc, mentions []int, selfMentioned bool,
	members *Members, senderIdx int, opt Options, raw string) Result {

	nonSelf := nonSelfMembers(mentions, senderIdx)

	// The purpose survives clarification: «ممد ۲۰۰ ناهار» is directionless,
	// but «ناهار» is still what the money was for.
	reason := reasonText(raw, toks, 0, len(toks))

	// E6: «نصف ۴۰۰ رو ممد بده» — half of the amount, owed by the one member.
	if hasHalfWord(toks) && len(nonSelf) == 1 {
		if memberDir(toks, toks, nonSelf[0], senderIdx) == dirIOwe {
			return buildHalfIOwe(a, nonSelf[0], reason, members, senderIdx)
		}
		return buildSplit(toks, a, mentions, nonSelf, members, senderIdx, opt, raw)
	}

	// Direction frames (§8.2), evaluated globally but bound to each member.
	if d, ok := matchDirPair(toks, senderIdx); ok {
		return buildDebt(toks, a, []int{d.a}, members, senderIdx, raw, &d)
	}
	dirs := map[int]dirKind{}
	for _, m := range nonSelf {
		switch d := memberDir(toks, toks, m, senderIdx); d {
		case dirConflict:
			return unintelligible(ReasonAmbiguous, hintConflict)
		case dirNone:
		default:
			dirs[m] = d
		}
	}

	if len(dirs) > 0 {
		// A list of members with a shared owes-me marker but no «هرکدوم»
		// needs clarification (§8.8 case 3).
		if len(nonSelf) > 1 && allSame(dirs, dirTheyOwe) && len(dirs) == len(nonSelf) {
			cl := clarify(CaseSplitAmongList,
				"سهم هر نفر مشخص نیست",
				splitAmongOptions(a.val),
				nonSelf, a.val)
			cl.Clarify.Reason = reason
			return cl
		}
		if len(nonSelf) > 1 && allSame(dirs, dirIOwe) && len(dirs) == len(nonSelf) {
			r := clarify(CaseSplitAmongList,
				"سهم هر نفر مشخص نیست",
				splitAmongOptions(a.val),
				nonSelf, a.val)
			r.Clarify.IOwe = true
			r.Clarify.Reason = reason
			return r
		}
		if len(dirs) == 1 && len(nonSelf) == 1 {
			for m, d := range dirs {
				if d == dirTheyOwe {
					return buildDebt(toks, a, []int{m}, members, senderIdx, raw, nil)
				}
				return buildDebt(toks, a, []int{m}, members, senderIdx, raw,
					&dirResult{kind: dirIOwe, a: m})
			}
		}
		return unintelligible(ReasonAmbiguous, hintConflict)
	}

	// No direction. A split or exclusion marker (or «X حساب کرد») makes this
	// an expense even when nobody is named («۹۰۰ بین همه»).
	if hasSplitTrigger(toks, senderIdx) {
		return buildSplit(toks, a, mentions, nonSelf, members, senderIdx, opt, raw)
	}

	if len(nonSelf) == 0 {
		if len(mentions) > 0 {
			// Only the sender was named: that is a self-debt.
			return unintelligible(ReasonSelfDebt, hintSelfDebt)
		}
		if selfMentioned && hasDirectionCue(toks) {
			return unintelligible(ReasonSelfDebt, hintSelfDebt)
		}
		if name, ok := unknownCandidate(toks, raw, false); ok {
			return unintelligible(ReasonUnknownName, unknownNameHint(name))
		}
		return unintelligible(ReasonMissingPerson, hintMissingPerson)
	}

	if len(mentions) == 1 && len(nonSelf) == 1 {
		// §8.8 case 1: single member + amount, no direction, no split word.
		m := nonSelf[0]
		cl := clarify(CaseAmbiguousMember,
			members.Get(m).DisplayName+" "+money.Toman(a.val)+"؟",
			[]string{
				"🟢 " + members.Get(m).DisplayName + " کل " + money.Format(a.val) + " رو بهم بدهکاره",
				"➗ نصف‌نصف (من و " + members.Get(m).DisplayName + ")",
				"🔴 من به " + members.Get(m).DisplayName + " بدهکارم",
			},
			[]int{m}, a.val)
		cl.Clarify.Reason = reason
		return cl
	}
	// Two or more named people with no direction marker: the bare form of
	// E7 — «۷۰۰ ممد و عرفان» is an expense split, not a clarification.
	return buildSplit(toks, a, mentions, nonSelf, members, senderIdx, opt, raw)
}

// resolveMulti assigns each amount its own member and direction (§8.6).
func resolveMulti(toks []tok, amounts []amountOcc, mentions []int,
	members *Members, senderIdx int, opt Options, raw string) Result {

	// Two amounts joined only by «و» are one ambiguous figure, not two
	// debts (§8.4): «ممد ۱۲۰ و ۵۰۰» is rejected, «ممد ۱۰۰ و عرفان ۲۰۰»
	// has a member token between them and stays two segments.
	for i := 1; i < len(amounts); i++ {
		if onlyConjunction(toks, amounts[i-1].e, amounts[i].s) {
			return unintelligible(ReasonMultipleAmounts, hintMultipleAmounts)
		}
	}

	used := make([]bool, len(toks))
	assigned := make([]int, len(amounts)) // member index per amount
	bound := make([]int, len(amounts))    // member token index per amount
	for ai, a := range amounts {
		ti := findNearestMemberTok(toks, a, used, senderIdx)
		if ti < 0 {
			return unintelligible(ReasonMultipleAmounts, hintMultipleAmounts)
		}
		assigned[ai] = toks[ti].member
		bound[ai] = ti
	}

	// Segment windows. A segment runs from just after the previous amount (or
	// the start) — pulled back over the prepositions and «من» that introduce
	// its member («و من به عرفان») — up to the next segment's start, so a
	// reason on either side of its amount survives (§8.5) and segments never
	// bleed into each other.
	lo := make([]int, len(amounts))
	hi := make([]int, len(amounts))
	for ai := range amounts {
		if ai == 0 {
			lo[ai] = 0
		} else {
			lo[ai] = segmentStart(toks, bound[ai], amounts[ai-1].e)
			if lo[ai] <= lo[ai-1] {
				lo[ai] = bound[ai]
			}
			// Windows never overlap or run backwards, whatever order the
			// member tokens appear in («ممد ۱۰۰ ۲۰۰ عرفان»).
			if lo[ai] < lo[ai-1] {
				lo[ai] = lo[ai-1]
			}
		}
	}
	for ai := range amounts {
		if ai+1 < len(amounts) {
			hi[ai] = lo[ai+1]
		} else {
			hi[ai] = len(toks)
		}
	}

	// Global markers apply to segments without their own (§8.6).
	global := globalDir(toks)

	var lines []Line
	var groups []GroupView
	var notes []string
	for ai, a := range amounts {
		m := assigned[ai]
		window := toks[lo[ai]:hi[ai]]
		var d dirResult
		if pair, ok := matchDirPair(window, senderIdx); ok {
			// «عرفان به ممد ۲۰۰»: a debt between two other people (§3.6). A
			// mixed sentence records only the sender's own parts and says so
			// on the card.
			if pair.a != senderIdx && pair.b != senderIdx {
				notes = append(notes, skippedNote(raw, toks, lo[ai], hi[ai]))
				continue
			}
			d = pair
			m = pair.a
		} else if isSelfMember(m, senderIdx) {
			d = dirResult{kind: dirTheyOwe, a: m} // caught later as self-debt
		} else {
			k := memberDir(window, toks, m, senderIdx)
			if k == dirNone {
				k = global
			}
			switch k {
			case dirTheyOwe, dirIOwe:
			case dirConflict:
				return unintelligible(ReasonAmbiguous, hintConflict)
			default:
				return unintelligible(ReasonAmbiguous, hintNoDirection)
			}
			d = dirResult{kind: k, a: m}
		}
		r := reasonText(raw, toks, lo[ai], hi[ai])
		line, grp := debtLine(toks, a, []int{m}, r, members, senderIdx, &d)
		grp.LineIdx = []int{len(lines)}
		lines = append(lines, line)
		groups = append(groups, grp)
	}
	if len(lines) == 0 {
		return unintelligible(ReasonAccess, hintAccess)
	}

	res := Result{Status: Understood, Intent: IntentAdd, Lines: lines, Groups: groups, Notes: notes}
	return validate(res, senderIdx, members)
}

// skippedNote tells the sender which part of a mixed sentence was not
// recorded because it does not involve them (§3.6).
func skippedNote(raw string, toks []tok, lo, hi int) string {
	for lo < hi && toks[lo].kind == tkConj {
		lo++
	}
	for hi > lo && toks[hi-1].kind == tkConj {
		hi--
	}
	text := ""
	if lo < hi && toks[lo].start >= 0 && toks[hi-1].end <= len(raw) && toks[lo].start < toks[hi-1].end {
		text = collapseSpace(raw[toks[lo].start:toks[hi-1].end])
		if rs := []rune(text); len(rs) > 40 {
			text = string(rs[:40])
		}
	}
	return "«" + text + "» ثبت نشد؛ فقط حساب‌هایی که خودت توشون هستی ثبت میشه"
}

// segmentStart walks back from a member token over the words that introduce
// it, never crossing the end of the previous amount.
func segmentStart(toks []tok, memberTok, floor int) int {
	i := memberTok
	for i-1 >= floor {
		switch toks[i-1].kind {
		case tkSelf, tkPrepTo, tkPrepFrom, tkPrepFor, tkPrepWith, tkDirToMe:
			i--
			continue
		case tkMember:
			// «عرفان به ممد ۲۰۰»: the subject before the preposition belongs
			// to the same segment as the member the amount bound to.
			if toks[i].kind == tkPrepTo || toks[i].kind == tkPrepFrom {
				i--
				continue
			}
		}
		break
	}
	return i
}

// globalDir derives the message-wide direction from bare markers («به من»
// pointing at the sender, first-person «بدهکارم»). It is dirNone when there is
// no marker and dirConflict when markers disagree.
func globalDir(toks []tok) dirKind {
	they := hasDirToMe(toks)
	mine := hasAnyVerb(toks, iOweVerbs)
	switch {
	case they && mine:
		return dirConflict
	case they:
		return dirTheyOwe
	case mine:
		return dirIOwe
	}
	return dirNone
}

// resolvePerPerson implements E5: «نفری N» means each non-me participant
// owes exactly N, with an optional total that must agree (§8.4, §8.3). When
// the sentence says the sender owes («من به ممد و عرفان هرکدوم ۱۰۰ بدهکارم»)
// the lines run the other way.
func resolvePerPerson(toks []tok, amounts []amountOcc, perPersonIdx int,
	members *Members, senderIdx int, raw string) Result {

	pp := amounts[perPersonIdx]
	var total *amountOcc
	for i := range amounts {
		if i == perPersonIdx {
			continue
		}
		if total != nil {
			return unintelligible(ReasonMultipleAmounts, hintMultipleAmounts)
		}
		total = &amounts[i]
	}

	mentions := memberMentions(toks)
	p := participants(toks, mentions, senderIdx, members)
	if len(p) == 0 {
		return noParticipants(toks, mentions, senderIdx)
	}
	nonSelf := nonSelfMembers(p, senderIdx)
	if len(nonSelf) == 0 {
		return noParticipants(toks, mentions, senderIdx)
	}

	// Direction: every named member must agree.
	dir := dirNone
	for _, x := range nonSelf {
		k := memberDir(toks, toks, x, senderIdx)
		if k == dirConflict || (dir != dirNone && k != dirNone && k != dir) {
			return unintelligible(ReasonAmbiguous, hintConflict)
		}
		if k != dirNone {
			dir = k
		}
	}

	if total != nil && total.val != pp.val*int64(len(p)) {
		return unintelligible(ReasonTotalMismatch, hintTotalMismatch)
	}

	r := reasonText(raw, toks, 0, len(toks))

	// E8: another member paid — the sender owes that member the per-person share.
	if x, ok := theyPaid(toks, senderIdx, members); ok && dir == dirNone {
		return buildTheyPaidShare(pp.val, pp.val*int64(len(p)), p, x, r, true, members, senderIdx)
	}

	var lines []Line
	var idx []int
	for _, x := range p {
		if isSelfMember(x, senderIdx) {
			continue
		}
		l := Line{
			Debtor:   members.Get(x).Key,
			Creditor: members.Get(senderIdx).Key,
			Amount:   pp.val,
			Reason:   orDash(r),
		}
		if dir == dirIOwe {
			l.Debtor, l.Creditor = l.Creditor, l.Debtor
		}
		idx = append(idx, len(lines))
		lines = append(lines, l)
	}
	if len(lines) == 0 {
		return noParticipants(toks, mentions, senderIdx)
	}

	grp := GroupView{
		Label:        "بدهی",
		Total:        pp.val * int64(len(p)),
		Reason:       orDash(r),
		Participants: participantNames(p, senderIdx, members),
		Share:        pp.val,
		PerPerson:    true,
		LineIdx:      idx,
	}
	res := Result{Status: Understood, Intent: IntentAdd, Lines: lines, Groups: []GroupView{grp}}
	return validate(res, senderIdx, members)
}

// buildDebt produces a single-direction debt between one member and the sender.
func buildDebt(toks []tok, a amountOcc, ms []int, members *Members,
	senderIdx int, raw string, d *dirResult) Result {

	// Single amount: the reason may sit on either side of it, so the window
	// covers the whole message (§8.5 keeps the first-to-last surviving span).
	r := reasonText(raw, toks, 0, len(toks))

	line, grp := debtLine(toks, a, ms, r, members, senderIdx, d)
	res := Result{
		Status: Understood, Intent: IntentAdd,
		Lines:  []Line{line},
		Groups: []GroupView{grp},
	}
	return validate(res, senderIdx, members)
}

// debtLine renders one direction into a Line and its confirmation block.
func debtLine(toks []tok, a amountOcc, ms []int, r string, members *Members,
	senderIdx int, d *dirResult) (Line, GroupView) {

	m := ms[0]
	var line Line
	switch {
	case d != nil && d.kind == dirPair:
		line = Line{
			Debtor:   members.Get(d.a).Key,
			Creditor: members.Get(d.b).Key,
			Amount:   a.val,
			Reason:   orDash(r),
		}
	case d != nil && d.kind == dirIOwe:
		line = Line{
			Debtor:   members.Get(senderIdx).Key,
			Creditor: members.Get(m).Key,
			Amount:   a.val,
			Reason:   orDash(r),
		}
	default: // dirTheyOwe
		line = Line{
			Debtor:   members.Get(m).Key,
			Creditor: members.Get(senderIdx).Key,
			Amount:   a.val,
			Reason:   orDash(r),
		}
	}
	names := []string{displayName(members, line.Debtor, senderIdx),
		displayName(members, line.Creditor, senderIdx)}
	grp := GroupView{
		Label:        "بدهی",
		Total:        a.val,
		Reason:       line.Reason,
		Participants: names,
		LineIdx:      []int{0},
	}
	return line, grp
}

// buildSplit resolves an expense or split into per-participant lines (E1–E8).
func buildSplit(toks []tok, a amountOcc, mentions, nonSelf []int,
	members *Members, senderIdx int, opt Options, raw string) Result {

	p := participants(toks, mentions, senderIdx, members)
	if len(p) == 0 {
		return noParticipants(toks, mentions, senderIdx)
	}

	// E6: «نصف» halves the amount for the single named member.
	if hasWord(toks, "نصف") && len(nonSelf) == 1 {
		p = []int{senderIdx, nonSelf[0]}
	}

	share := ceilDiv(a.val, int64(len(p)))
	lo := 0
	hi := len(toks)
	r := reasonText(raw, toks, lo, hi)

	// E8: someone else paid — the sender owes that member only.
	if x, ok := theyPaid(toks, senderIdx, members); ok {
		return buildTheyPaid(toks, a, p, x, r, members, senderIdx)
	}

	var lines []Line
	var idx []int
	for _, w := range p {
		if isSelfMember(w, senderIdx) {
			continue
		}
		idx = append(idx, len(lines))
		lines = append(lines, Line{
			Debtor:   members.Get(w).Key,
			Creditor: members.Get(senderIdx).Key,
			Amount:   share,
			Reason:   orDash(r),
		})
	}
	if len(lines) == 0 {
		return noParticipants(toks, mentions, senderIdx)
	}

	grp := GroupView{
		Label:        "خروج",
		Total:        a.val,
		Reason:       orDash(r),
		Participants: participantNames(p, senderIdx, members),
		Share:        share,
		LineIdx:      idx,
	}
	res := Result{Status: Understood, Intent: IntentAdd, Lines: lines, Groups: []GroupView{grp}}
	return validate(res, senderIdx, members)
}

// buildTheyPaid implements E8: «X حساب کرد» with a split means the sender
// owes X their share; the other members' shares are not recorded.
func buildTheyPaid(toks []tok, a amountOcc, p []int, x int, r string,
	members *Members, senderIdx int) Result {

	share := ceilDiv(a.val, int64(len(p)))
	return buildTheyPaidShare(share, a.val, p, x, r, false, members, senderIdx)
}

// buildTheyPaidShare records «I owe X share» for an expense X paid and notes
// every share that was left out.
func buildTheyPaidShare(share, total int64, p []int, x int, r string, perPerson bool,
	members *Members, senderIdx int) Result {

	line := Line{
		Debtor:   members.Get(senderIdx).Key,
		Creditor: members.Get(x).Key,
		Amount:   share,
		Reason:   orDash(r),
	}
	var notes []string
	for _, w := range p {
		if isSelfMember(w, senderIdx) || w == x {
			continue
		}
		notes = append(notes, "سهم "+members.Get(w).DisplayName+" رو خود "+
			members.Get(x).DisplayName+" یا "+members.Get(w).DisplayName+" باید ثبت کنن")
	}
	grp := GroupView{
		Label:        "خروج",
		Total:        total,
		Reason:       orDash(r),
		Participants: participantNames(p, senderIdx, members),
		Share:        share,
		PerPerson:    perPerson,
		LineIdx:      []int{0},
		Note:         strings.Join(notes, "؛ "),
	}
	res := Result{
		Status: Understood, Intent: IntentAdd,
		Lines: []Line{line}, Groups: []GroupView{grp}, Notes: notes,
	}
	return validate(res, senderIdx, members)
}

// buildHalfIOwe is E6 with the sender as the debtor: «نصف ۴۰۰ رو به ممد
// بدهکارم» records half the amount owed to the named member.
func buildHalfIOwe(a amountOcc, m int, r string, members *Members, senderIdx int) Result {
	share := ceilDiv(a.val, 2)
	line := Line{
		Debtor:   members.Get(senderIdx).Key,
		Creditor: members.Get(m).Key,
		Amount:   share,
		Reason:   orDash(r),
	}
	grp := GroupView{
		Label:        "خروج",
		Total:        a.val,
		Reason:       orDash(r),
		Participants: participantNames([]int{senderIdx, m}, senderIdx, members),
		Share:        share,
		LineIdx:      []int{0},
	}
	res := Result{Status: Understood, Intent: IntentAdd, Lines: []Line{line}, Groups: []GroupView{grp}}
	return validate(res, senderIdx, members)
}

// noParticipants explains a split that ended up with nobody to charge: a
// contradiction when the sentence names people («دو نفری» with three names),
// a self-debt when only the sender was named, otherwise a missing person.
func noParticipants(toks []tok, mentions []int, senderIdx int) Result {
	all, excl := false, false
	for _, t := range toks {
		all = all || allMembersWords[t.text]
		excl = excl || t.kind == tkExclude
	}
	if all && excl {
		return unintelligible(ReasonAmbiguous, hintAmbiguous) // «سه نفری» + «بدون من»
	}
	for _, m := range mentions {
		if m != senderIdx {
			return unintelligible(ReasonAmbiguous, hintAmbiguous)
		}
	}
	if len(mentions) > 0 || hasSelf(toks, senderIdx) && hasDirectionCue(toks) {
		return unintelligible(ReasonSelfDebt, hintSelfDebt)
	}
	return unintelligible(ReasonMissingPerson, hintMissingPerson)
}

// splitAmongOptions are the §8.8 case 3 buttons: [هر نفر N] [N بین‌شون تقسیم].
func splitAmongOptions(n int64) []string {
	return []string{"هر نفر " + money.Format(n), money.Format(n) + " بین‌شون تقسیم"}
}
