// Package parser implements the deterministic, rule-based Persian expense
// parser (§8 of the v2 spec). It is a pure package: no I/O, no clock, no
// randomness. Input is (text, sender key, member table); output is a typed
// Result that is either understood (with entry lines), a clarification with
// 2–3 button options, or unintelligible with one short Persian hint.
//
// Allowed intents are only ADD (debt or expense) and SETTLE. When unsure the
// parser never guesses: it asks or reports «نامفهوم».
package parser

import (
	"strings"

	"github.com/thugbit/hisab-bot/internal/money"
)

// Status is the outcome of a parse.
type Status int

const (
	// Understood means Lines (ADD) or Settle (SETTLE) are ready to confirm.
	Understood Status = iota
	// Clarify means the parser needs one of the §8.8 clarification cards.
	Clarify
	// Unintelligible means the message cannot be interpreted safely.
	Unintelligible
)

// Intent distinguishes ADD from SETTLE.
type Intent int

const (
	// IntentAdd creates debt or expense-share lines.
	IntentAdd Intent = iota
	// IntentSettle performs a full settlement of the current net.
	IntentSettle
)

// ReasonCode is a machine-checkable cause for an unintelligible result.
// Tests assert on these; the bot renders Hint.
type ReasonCode string

const (
	ReasonTooLong         ReasonCode = "too_long"
	ReasonQuestion        ReasonCode = "question"
	ReasonNegation        ReasonCode = "negation"
	ReasonUnknownName     ReasonCode = "unknown_name"
	ReasonMissingAmount   ReasonCode = "missing_amount"
	ReasonMissingPerson   ReasonCode = "missing_person"
	ReasonMultipleAmounts ReasonCode = "multiple_amounts"
	ReasonSelfDebt        ReasonCode = "self_debt"
	ReasonInvalidAmount   ReasonCode = "invalid_amount"
	ReasonNegative        ReasonCode = "negative"
	ReasonExceedsMax      ReasonCode = "exceeds_max"
	ReasonAccess          ReasonCode = "access"
	ReasonUnsupported     ReasonCode = "unsupported_command"
	ReasonGreeting        ReasonCode = "greeting"
	ReasonAmbiguous       ReasonCode = "ambiguous"
	ReasonTotalMismatch   ReasonCode = "total_mismatch"
)

// ClarificationCase identifies which §8.8 card to show.
type ClarificationCase int

const (
	// CaseAmbiguousMember: single member + amount, no direction, no split.
	CaseAmbiguousMember ClarificationCase = iota + 1
	// CaseSmallToman: «N تومن» with N < 10.
	CaseSmallToman
	// CaseSplitAmongList: member list with an owes-me marker, no «هرکدوم».
	CaseSplitAmongList
	// CaseSettleNoMember: bare «تسویه».
	CaseSettleNoMember
)

// Line is one entry line: Debtor owes Creditor Amount toman for Reason.
type Line struct {
	Debtor   string // member key
	Creditor string // member key
	Amount   int64
	Reason   string
}

// ClarDirection is the debt direction the sentence already stated, so a
// clarification that is about something else (the unit of «۲ تومن») does not
// have to ask who owes whom again.
type ClarDirection int

const (
	// ClarDirUnknown: the sentence did not say; the bot must ask.
	ClarDirUnknown ClarDirection = iota
	// ClarDirTheyOweMe: the named member owes the sender («ممد به من»).
	ClarDirTheyOweMe
	// ClarDirIOweThem: the sender owes the named member («من به ممد»).
	ClarDirIOweThem
)

// Clarification carries everything the bot needs to render an §8.8 card.
type Clarification struct {
	Case    ClarificationCase
	Context string   // Persian line describing the interpretation in question
	Options []string // Persian button labels; the bot refills CaseSettleNoMember
	// MemberIdx and Amount let the bot build concrete options for
	// CaseAmbiguousMember and CaseSplitAmongList. Use Keys to convert.
	MemberIdx []int
	Amount    int64
	// SmallValue is the raw value for CaseSmallToman (e.g. 2 for «۲ تومن»).
	SmallValue int64
	// Reason is the user's original spelling of the purpose, sliced out of the
	// raw message exactly like Line.Reason (§8.5). Empty means «—».
	Reason string
	// IOwe is only meaningful for CaseSplitAmongList: true when the original
	// sentence had the sender owing every listed member instead of the
	// reverse. The button labels are direction-neutral, so without this flag
	// the caller could only guess — and guessing wrong records a debt in the
	// wrong direction.
	IOwe bool
	// Direction is filled for CaseSmallToman when the sentence also stated
	// who owes whom and names exactly one other member.
	Direction ClarDirection
}

// Keys converts the referenced member indices into stable member keys.
func (c *Clarification) Keys(m *Members) []string {
	if c == nil {
		return nil
	}
	out := make([]string, 0, len(c.MemberIdx))
	for _, i := range c.MemberIdx {
		if i >= 0 && i < m.Len() {
			out = append(out, m.Get(i).Key)
		}
	}
	return out
}

// GroupView is one block of the §8.10 confirmation card.
type GroupView struct {
	Label        string   // Persian block label, e.g. «خروج»
	Total        int64    // 0 when the block is a plain debt line
	Reason       string   // original spelling, «—» when empty
	Participants []string // Persian display names, sender rendered as «تو»
	Share        int64    // per-person share, 0 when not a split
	PerPerson    bool     // share came from «نفری N», not division
	LineIdx      []int    // indices into Result.Lines
	Note         string   // italic note, e.g. «سهم ممد ثبت نمیشه…»
}

// Result is the typed parse output.
type Result struct {
	Status Status
	Intent Intent

	// ADD output.
	Lines  []Line
	Groups []GroupView

	// SETTLE output: member keys whose pair net must be driven to zero.
	Settle    []string
	SettleAll bool

	// Clarify output.
	Clarify *Clarification

	// Unintelligible output.
	Code ReasonCode
	Hint string

	// Notes are italic Persian remarks shown on the confirmation card.
	Notes []string
}

// Options mirrors money.Options so the caller configures the bare-number
// rule and sanity limit in one place.
type Options struct {
	BareMultiplier int64
	BareThreshold  int64
	MaxAmount      int64
}

func (o Options) moneyOptions() money.Options {
	return money.Options{
		BareMultiplier: o.BareMultiplier,
		BareThreshold:  o.BareThreshold,
		MaxAmount:      o.MaxAmount,
	}
}

// defaultOptions keeps the spec defaults when the caller passes zeroes.
func (o Options) withDefaults() Options {
	if o.BareMultiplier <= 0 {
		o.BareMultiplier = money.DefaultBareMultiplier
	}
	if o.BareThreshold <= 0 {
		o.BareThreshold = money.DefaultBareThreshold
	}
	if o.MaxAmount <= 0 {
		o.MaxAmount = money.DefaultMaxAmount
	}
	return o
}

// maxTokens and maxChars are the §8.1 length gates. They were raised from
// 150/25 so a whole free-form reason sentence fits («… بخاطر اون شبی که …»);
// the reason itself is capped separately at maxReasonLen runes.
const (
	maxChars     = 220
	maxTokens    = 45
	maxSegments  = 4
	maxReasonLen = 60
)

// Parse interprets one text message from senderKey.
//
// It never panics on hostile input: every path either returns a typed Result
// or falls back to Unintelligible.
func Parse(text string, senderKey string, members *Members, opt Options) (res Result) {
	defer func() {
		if r := recover(); r != nil {
			res = unintelligible(ReasonAmbiguous, hintAmbiguous)
		}
	}()
	return parseText(text, senderKey, members, opt)
}

// parseText is Parse without the panic safety net, so the fuzz test can see a
// panic instead of having it converted into an unintelligible result.
func parseText(text string, senderKey string, members *Members, opt Options) Result {
	opt = opt.withDefaults()
	if members == nil || members.Len() == 0 {
		return unintelligible(ReasonAmbiguous, hintAmbiguous)
	}
	senderIdx := members.Index(senderKey)
	if senderIdx < 0 {
		return unintelligible(ReasonAccess, hintNoAccess)
	}

	raw := strings.TrimSpace(text)
	if raw == "" {
		return unintelligible(ReasonAmbiguous, hintAmbiguous)
	}
	if len([]rune(raw)) > maxChars {
		return unintelligible(ReasonTooLong, hintTooLong)
	}

	toks := tokenize(raw)
	if len(toks) > maxTokens {
		return unintelligible(ReasonTooLong, hintTooLong)
	}
	if len(toks) == 0 {
		return unintelligible(ReasonAmbiguous, hintAmbiguous)
	}

	toks = expandAttached(toks, members)
	toks = mergePhrases(toks)
	toks = tag(toks, members, senderIdx)

	// A free-form reason after a complete segment is cut out first and carried
	// as one opaque token, so nothing inside it can be read as structure.
	toks = peelReasons(toks, raw, members, senderIdx, opt)
	return interpret(toks, raw, members, senderIdx, opt)
}

// interpret runs everything after tagging and reason peeling: amounts, the
// §8.9 gates, SETTLE, amount validation and resolution. It is also the probe
// peelReasons uses to ask «is this segment complete without its tail?», so it
// must stay free of side effects beyond the slice it is given.
func interpret(toks []tok, raw string, members *Members, senderIdx int, opt Options) Result {
	amounts, perPersonIdx := findAmounts(toks, opt.moneyOptions())
	for i := range toks {
		toks[i].amount = -1
	}
	for ai, a := range amounts {
		for i := a.s; i < a.e; i++ {
			toks[i].amount = ai
		}
	}
	// A bare «نه» outside any amount is the negation, not the number nine.
	for i := range toks {
		if toks[i].text == "نه" && toks[i].kind == tkNumber && toks[i].amount < 0 {
			toks[i].kind = tkNegation
		}
	}

	// ---- gates (§8.9) ----
	if q, _ := questionReport(raw, toks); q {
		return unintelligible(ReasonQuestion, hintQuestion)
	}
	if hasNegation(toks) {
		return unintelligible(ReasonNegation, hintNegation)
	}
	if hasCommand(toks) {
		return unintelligible(ReasonUnsupported, hintUnsupported)
	}
	if isGreeting(toks, amounts) {
		return unintelligible(ReasonGreeting, hintGreeting)
	}

	// ---- SETTLE intent (§8.7) ----
	if len(amounts) == 0 {
		if r, ok := parseSettle(toks, members, senderIdx); ok {
			return r
		}
	}

	// ---- amount validation (§8.4) ----
	// Mentions are collected here so the small-toman clarification keeps the
	// member it was written about («ممد ۲ تومن» must not lose «ممد»).
	if err := validateAmounts(amounts, opt, mentionedMembers(toks, senderIdx), raw, toks); err != nil {
		if err.Status == Clarify && err.Clarify != nil && err.Clarify.Case == CaseSmallToman &&
			len(err.Clarify.MemberIdx) == 1 {
			switch memberDir(toks, toks, err.Clarify.MemberIdx[0], senderIdx) {
			case dirTheyOwe:
				err.Clarify.Direction = ClarDirTheyOweMe
			case dirIOwe:
				err.Clarify.Direction = ClarDirIOweThem
			}
		}
		return *err
	}

	// ---- segmentation and resolution (§8.6, §4.5) ----
	return resolve(toks, amounts, perPersonIdx, members, senderIdx, opt, raw)
}

// unintelligible builds an Unintelligible result with a Persian hint.
func unintelligible(code ReasonCode, hint string) Result {
	return Result{Status: Unintelligible, Code: code, Hint: hint}
}
