package parser

// parseSettle recognises the SETTLE intent (§8.7). It is only consulted when
// the message carries no amount: with an amount present the sentence is an
// ADD (gave/received) whose nets settle automatically.
//
// A bare «تسویه» with no member becomes CaseSettleNoMember; the bot refills
// the options from the caller's non-zero pairs (or replies «حسابی باز نیست»).
func parseSettle(toks []tok, members *Members, senderIdx int) (Result, bool) {
	hasPhrase := hasPaidMoneyOf(toks)
	for _, t := range toks {
		if t.kind == tkSettlePhrase {
			hasPhrase = true
			break
		}
	}
	if !hasPhrase {
		return Result{}, false
	}

	settleAll := false
	var keys []string
	seen := map[int]bool{}
	for _, t := range toks {
		if settleAllWords[t.text] {
			settleAll = true
		}
		if t.kind == tkMember && t.member >= 0 && t.member != senderIdx && !seen[t.member] {
			seen[t.member] = true
			keys = append(keys, members.Get(t.member).Key)
		}
	}

	if !settleAll && len(keys) == 0 {
		// «با علی تسویه کردم» from Ali: settling with oneself is meaningless.
		for _, t := range toks {
			if t.kind == tkMember && t.member == senderIdx {
				return unintelligible(ReasonSelfDebt, hintSelfDebt), true
			}
		}
		return Result{
			Status: Clarify,
			Intent: IntentSettle,
			Clarify: &Clarification{
				Case:    CaseSettleNoMember,
				Context: "با کی تسویه کنیم؟",
			},
		}, true
	}

	return Result{
		Status:    Understood,
		Intent:    IntentSettle,
		Settle:    keys,
		SettleAll: settleAll,
	}, true
}

// hasPaidMoneyOf reports «پول X رو دادم»: I paid X's money back (§8.7). With
// an amount the same words are an ADD, which is why parseSettle only runs on
// amount-less messages.
func hasPaidMoneyOf(toks []tok) bool {
	for i := 0; i+2 < len(toks); i++ {
		if toks[i].text != "پول" || toks[i+1].kind != tkMember {
			continue
		}
		j := i + 2
		if j < len(toks) && isRaWord(toks[j].text) {
			j++
		}
		if j < len(toks) && (toks[j].text == "دادم" || toks[j].text == "پرداختم") {
			return true
		}
	}
	return false
}
