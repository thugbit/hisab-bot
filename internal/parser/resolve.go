package parser

import (
	"strings"

	"github.com/thugbit/hisab-bot/internal/money"
)

// dirKind is the resolved direction between a member and the sender.
type dirKind int

const (
	dirNone    dirKind = iota
	dirTheyOwe         // the member owes the sender
	dirIOwe            // the sender owes the member
	dirPair            // two non-sender members: A owes B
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
		return unintelligible(ReasonTooLong,
			"پیام خیلی طولانیه؛ کوتاه‌تر بنویس (هر حساب یک جمله)")
	}

	mentions := memberMentions(toks)
	selfMentioned := hasSelf(toks, senderIdx)

	// No amount at all: settle was already tried by the caller.
	if len(amounts) == 0 {
		if len(mentions) == 0 {
			if selfMentioned && hasDirectionCue(toks) {
				return unintelligible(ReasonSelfDebt, "حساب با خودت نمیشه ثبت کرد")
			}
			if name, ok := unknownCandidate(toks); ok {
				return unintelligible(ReasonUnknownName, "این اسم رو نمیشناسم: "+name)
			}
			return unintelligible(ReasonMissingPerson, missingPersonHint)
		}
		return unintelligible(ReasonMissingAmount, missingAmountHint)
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

	// Direction frames (§8.2), evaluated globally but bound to each member.
	if d, ok := matchDirPair(toks, senderIdx); ok {
		return buildDebt(toks, a, []int{d.a}, members, senderIdx, raw, &d)
	}
	dirs := map[int]dirKind{}
	for _, m := range nonSelf {
		if d := matchMemberDir(toks, m, senderIdx); d != dirNone {
			dirs[m] = d
		}
	}

	if len(dirs) > 0 {
		// A list of members with a shared owes-me marker but no «هرکدوم»
		// needs clarification (§8.8 case 3).
		if len(nonSelf) > 1 && allSame(dirs, dirTheyOwe) {
			cl := clarify(CaseSplitAmongList,
				"سهم هر نفر مشخص نیست",
				[]string{"هر نفر " + money.Format(a.val), "بین‌شون تقسیم"},
				nonSelf, a.val)
			cl.Clarify.Reason = reason
			return cl
		}
		if len(nonSelf) > 1 && allSame(dirs, dirIOwe) {
			r := clarify(CaseSplitAmongList,
				"سهم هر نفر مشخص نیست",
				[]string{"هر نفر " + money.Format(a.val), "بین‌شون تقسیم"},
				nonSelf, a.val)
			r.Clarify.IOwe = true
			return r
		}
		if len(dirs) == 1 {
			for m, d := range dirs {
				if d == dirTheyOwe {
					return buildDebt(toks, a, []int{m}, members, senderIdx, raw, nil)
				}
				return buildDebt(toks, a, []int{m}, members, senderIdx, raw,
					&dirResult{kind: dirIOwe, a: m})
			}
		}
		return unintelligible(ReasonAmbiguous, baseHint)
	}

	// No direction. A split or exclusion marker (or «X حساب کرد») makes this
	// an expense even when nobody is named («۹۰۰ بین همه»).
	if hasSplitTrigger(toks) {
		return buildSplit(toks, a, mentions, nonSelf, members, senderIdx, opt, raw)
	}

	if len(nonSelf) == 0 {
		if len(mentions) > 0 {
			// Only the sender was named: that is a self-debt.
			return unintelligible(ReasonSelfDebt, "حساب با خودت نمیشه ثبت کرد")
		}
		if selfMentioned && hasDirectionCue(toks) {
			return unintelligible(ReasonSelfDebt, "حساب با خودت نمیشه ثبت کرد")
		}
		if name, ok := unknownCandidate(toks); ok {
			return unintelligible(ReasonUnknownName, "این اسم رو نمیشناسم: "+name)
		}
		return unintelligible(ReasonMissingPerson, missingPersonHint)
	}

	if len(mentions) == 1 && len(nonSelf) == 1 {
		// §8.8 case 1: single member + amount, no direction, no split word.
		m := nonSelf[0]
		cl := clarify(CaseAmbiguousMember,
			members.Get(m).DisplayName+" "+money.Toman(a.val)+"؟",
			[]string{
				members.Get(m).DisplayName + " کل " + money.Toman(a.val) + " رو بهم بدهکاره",
				"نصف‌نصف (من و " + members.Get(m).DisplayName + ")",
				"من به " + members.Get(m).DisplayName + " بدهکارم",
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
			return unintelligible(ReasonAmbiguous, baseHint)
		}
	}

	used := make([]bool, len(toks))
	assigned := make([]int, len(amounts)) // member index per amount
	bound := make([]int, len(amounts))    // member token index per amount
	for ai, a := range amounts {
		ti := findNearestMemberTok(toks, a, used, senderIdx)
		if ti < 0 {
			return unintelligible(ReasonMultipleAmounts, "یک مبلغ بنویس، نه چندتا")
		}
		assigned[ai] = toks[ti].member
		bound[ai] = ti
	}

	var lines []Line
	var groups []GroupView
	prevEnd := 0
	for ai, a := range amounts {
		// Segment window: from the previous boundary (or the start) up to the
		// member token bound to the next amount, so a reason on either side
		// of its amount survives (§8.5) and segments never bleed into each
		// other.
		lo := 0
		if ai > 0 {
			lo = bound[ai]
			if lo < prevEnd {
				lo = prevEnd
			}
		}
		hi := len(toks)
		if ai+1 < len(amounts) && bound[ai+1] > lo {
			hi = bound[ai+1]
		}
		prevEnd = a.e
		m := assigned[ai]
		var d dirResult
		switch {
		case isSelfMember(m, senderIdx):
			d = dirResult{kind: dirTheyOwe, a: m} // caught later as self-debt
		default:
			k := matchMemberDir(toks, m, senderIdx)
			switch k {
			case dirNone:
				if hasDirToMe(toks) {
					k = dirTheyOwe
				}
			case dirIOwe:
				// sender owes m
			}
			if k == dirNone {
				k = dirTheyOwe
			}
			d = dirResult{kind: k, a: m}
		}
		r := reasonText(raw, toks, lo, hi)
		line, grp := debtLine(toks, a, []int{m}, r, members, senderIdx, &d)
		lines = append(lines, line)
		groups = append(groups, grp)
	}

	res := Result{Status: Understood, Intent: IntentAdd, Lines: lines, Groups: groups}
	return validate(res, senderIdx, members)
}

// resolvePerPerson implements E5: «نفری N» means each non-me participant
// owes exactly N, with an optional total that must agree (§8.4, §8.3).
func resolvePerPerson(toks []tok, amounts []amountOcc, perPersonIdx int,
	members *Members, senderIdx int, raw string) Result {

	pp := amounts[perPersonIdx]
	var total *amountOcc
	for i := range amounts {
		if i != perPersonIdx {
			total = &amounts[i]
			break
		}
	}

	mentions := memberMentions(toks)
	nonSelf := nonSelfMembers(mentions, senderIdx)
	if len(nonSelf) == 0 {
		return unintelligible(ReasonMissingPerson, missingPersonHint)
	}
	p := participants(toks, mentions, senderIdx, members)

	if total != nil && total.val != pp.val*int64(len(p)) {
		return unintelligible(ReasonAmbiguous,
			"مبلغ کل با سهم هر نفر جور نیست")
	}

	lo := 0
	hi := len(toks)
	r := reasonText(raw, toks, lo, hi)

	var lines []Line
	var idx []int
	for _, x := range p {
		if isSelfMember(x, senderIdx) {
			continue
		}
		idx = append(idx, len(lines))
		lines = append(lines, Line{
			Debtor:   members.Get(x).Key,
			Creditor: members.Get(senderIdx).Key,
			Amount:   pp.val,
			Reason:   orDash(r),
		})
	}
	if len(lines) == 0 {
		return unintelligible(ReasonSelfDebt, "حساب با خودت نمیشه ثبت کرد")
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
		return unintelligible(ReasonAmbiguous, baseHint)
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
		return unintelligible(ReasonSelfDebt, "حساب با خودت نمیشه ثبت کرد")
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
		Total:        a.val,
		Reason:       orDash(r),
		Participants: participantNames(p, senderIdx, members),
		Share:        share,
		LineIdx:      []int{0},
		Note:         strings.Join(notes, "؛ "),
	}
	res := Result{
		Status: Understood, Intent: IntentAdd,
		Lines: []Line{line}, Groups: []GroupView{grp}, Notes: notes,
	}
	return validate(res, senderIdx, members)
}
