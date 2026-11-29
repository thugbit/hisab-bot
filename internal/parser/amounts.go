package parser

import (
	"github.com/thugbit/hisab-bot/internal/money"
)

// amountOcc is one interpreted amount with its token range.
type amountOcc struct {
	s, e      int   // token range [s, e)
	val       int64 // interpreted toman (0 when invalid)
	parsed    money.Parsed
	perPerson bool // introduced by «نفری N» / «هرکدوم N»
	err       *Result
}

// findAmounts scans the token stream for numeric expressions (§8.4).
// It returns every amount plus the index of the per-person amount (-1 if
// none). Numbers followed by a quantity word («۲ تا …») are skipped: they
// belong to the reason, not the amount.
//
// Two numeric groups that touch without a multiplier between them («۲۰۰ ۳۰۰»)
// are two candidate amounts, never one sum: the resolver rejects them as
// «multiple amounts» instead of silently recording 500.
func findAmounts(toks []tok, opt money.Options) ([]amountOcc, int) {
	var out []amountOcc
	perPerson := -1
	i := 0
	for i < len(toks) {
		start := i
		neg := isNegativeMark(toks, i)
		if neg {
			i++
		}
		if !toks[i].isNumberish() {
			i = start + 1
			continue
		}
		// A bare «نه» is the negation unless a neighbour is also numeric.
		if toks[i].text == "نه" && !neighbourNumberish(toks, i) {
			i = start + 1
			continue
		}
		first := i
		j := i
		for j < len(toks) {
			if toks[j].isNumberish() {
				if j > first && numericBoundary(toks[j-1], toks[j]) {
					break
				}
				j++
				continue
			}
			if toks[j].kind == tkConj && j+1 < len(toks) &&
				toks[j+1].isNumberish() && canMerge(toks, first, j, j+1) {
				j += 2
				continue
			}
			break
		}
		// Quantity guard: «۲ تا پیتزا ۴۰۰» — the first number is a count.
		if !neg && j < len(toks) && toks[j].kind == tkQuantity {
			i = first + 1
			continue
		}

		expr := make([]string, 0, j-first+1)
		if neg {
			expr = append(expr, "-")
		}
		for k := first; k < j; k++ {
			if toks[k].kind == tkConj {
				continue // connector inside the expression
			}
			expr = append(expr, toks[k].text)
		}
		occ := amountOcc{s: start, e: j}
		if neg {
			// The sign token belongs to the amount (it must not leak into the
			// reason), and the value is rejected as negative.
			occ.err = amountError(money.ErrNegative, opt.MaxAmount)
		} else if hasHugeLiteral(expr) {
			// Guard the money package's int64 arithmetic: nothing with more
			// than 10 integer digits can be a valid amount, and «۹۹۹۹۹۹۹۹۹۹۹۹ میلیون»
			// must not wrap around into a small positive number.
			occ.err = amountError(money.ErrTooLarge, opt.MaxAmount)
		} else if p, err := parseWithTrailingFraction(expr, opt); err != nil {
			occ.err = amountError(err, opt.MaxAmount)
		} else {
			occ.val = p.Value
			occ.parsed = p
		}
		if start > 0 && toks[start-1].kind == tkPerPerson {
			occ.perPerson = true
			perPerson = len(out)
		}
		out = append(out, occ)
		i = j
	}
	// «۱۰۰ نفری» / «۱۰۰ هرکدوم»: the marker may also follow its amount.
	if perPerson < 0 {
		for k := range out {
			e := out[k].e
			if e < len(toks) && toks[e].kind == tkPerPerson &&
				(e+1 >= len(toks) || !toks[e+1].isNumberish()) {
				out[k].perPerson = true
				perPerson = k
				break
			}
		}
	}
	return out, perPerson
}

// isNegativeMark reports a minus sign (or the word «منفی») that negates the
// number right after it. A hyphen glued to the previous word («کارت-۲۰۰») or
// sitting between two numbers («۲۰۰-۳۰۰») is a separator, not a sign.
func isNegativeMark(toks []tok, i int) bool {
	if i+1 >= len(toks) || !toks[i+1].isNumberish() {
		return false
	}
	t := toks[i]
	switch {
	case t.text == "منفی" && t.kind == tkWord:
		return true
	case t.text == "-" && t.kind == tkWord:
		if t.end != toks[i+1].start {
			return false
		}
		return i == 0 || toks[i-1].end != t.start
	}
	return false
}

// numericBoundary reports whether two adjacent numeric tokens start two
// separate amounts instead of continuing one expression.
func numericBoundary(prev, cur tok) bool {
	pl, cl := isLiteralNumber(prev.text), isLiteralNumber(cur.text)
	pw := money.IsNumberWord(prev.text)
	cw := money.IsNumberWord(cur.text)
	switch {
	case pl && (cl || cw): // «۲۰۰ ۳۰۰», «۲۰۰ پنجاه»
		return true
	case pw && cl: // «دویست ۳۰۰»
		return true
	case (money.IsTomanWord(prev.text) || money.IsRialWord(prev.text)) && (cl || cw):
		return true // «۲۰۰ تومن ۳۰۰»: a closing unit ends the amount
	}
	return false
}

// neighbourNumberish reports whether either neighbour of i is numeric, which
// is what distinguishes the number nine from the negation «نه».
func neighbourNumberish(toks []tok, i int) bool {
	if i > 0 && toks[i-1].isNumberish() {
		return true
	}
	if i+1 < len(toks) && toks[i+1].isNumberish() {
		return true
	}
	return false
}

// canMerge decides whether a «و» joins two numeric groups (§8.4).
// It merges when the left group ends with an explicit multiplier («۲ میلیون
// و ۳۰۰») or when both sides are Persian number words («دویست و پنجاه»).
// Two bare digit literals are NOT merged, so «۱۲۰ و ۵۰۰» stays two amounts
// and is rejected as ambiguous.
func canMerge(toks []tok, start, conjIdx, nextIdx int) bool {
	if conjIdx-1 >= start && money.IsMultiplierWord(toks[conjIdx-1].text) {
		return true
	}
	// «۲ و نیم میلیون», «۲ هزار و ربع»: a fraction word always joins.
	if _, isFrac := fractionOf[toks[nextIdx].text]; isFrac {
		return true
	}
	for k := start; k < conjIdx; k++ {
		if isLiteralNumber(toks[k].text) {
			return false
		}
	}
	return money.IsNumberWord(toks[nextIdx].text)
}

// isLiteralNumber reports whether the token is a digit string (not a word).
func isLiteralNumber(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && r != '.' {
			return false
		}
	}
	return true
}

// amountError maps a money parse error onto a terminal parser result.
func amountError(err error, max int64) *Result {
	switch err {
	case money.ErrNegative:
		r := unintelligible(ReasonNegative, hintNegative)
		return &r
	case money.ErrZero:
		r := unintelligible(ReasonInvalidAmount, hintInvalidAmount)
		return &r
	case money.ErrTooLarge:
		r := unintelligible(ReasonExceedsMax, exceedsMaxHint(max))
		return &r
	default:
		r := unintelligible(ReasonInvalidAmount, hintInvalidAmount)
		return &r
	}
}

// validateAmounts runs the §8.4 sanity checks over every amount. A non-nil
// result is terminal (invalid amount or a small-toman clarification).
// mentions carries the member tokens found in the sentence so the small-toman
// clarification can keep the person it was about; raw and toks let it keep the
// purpose as well. Without them the caller would have to ask twice.
func validateAmounts(amounts []amountOcc, opt Options, mentions []int, raw string, toks []tok) *Result {
	if len(amounts) == 0 {
		return nil
	}
	for _, a := range amounts {
		if a.err != nil {
			return a.err
		}
		if a.val <= 0 {
			r := unintelligible(ReasonInvalidAmount, hintInvalidAmount)
			return &r
		}
		if a.val > opt.MaxAmount {
			r := unintelligible(ReasonExceedsMax, exceedsMaxHint(opt.MaxAmount))
			return &r
		}
		if a.parsed.SmallToman {
			return &Result{
				Status: Clarify,
				Clarify: &Clarification{
					Case:    CaseSmallToman,
					Context: "مبلغ «" + money.Format(a.parsed.RawValue) + " تومان»؟",
					Options: []string{
						money.Format(a.parsed.RawValue) + " هزار تومان",
						money.Format(a.parsed.RawValue) + " میلیون تومان",
					},
					MemberIdx:  append([]int(nil), mentions...),
					SmallValue: a.parsed.RawValue,
					Reason:     reasonText(raw, toks, 0, len(toks)),
				},
			}
		}
	}
	return nil
}

// unitFactor is the value of a multiplier word, mirrored from the money
// package so a trailing fraction can be scaled by it.
var unitFactor = map[string]int64{
	"هزار": 1000, "k": 1000,
	"میلیون": 1_000_000, "ملیون": 1_000_000, "میلی": 1_000_000, "م": 1_000_000,
}

// fractionOf is «نیم/ربع»: numerator and denominator.
var fractionOf = map[string][2]int64{
	"نیم": {1, 2}, "ربع": {1, 4}, "چارک": {1, 4},
}

// parseWithTrailingFraction parses an amount expression, adding support for
// a fraction written after its unit: «یه میلیون و نیم» is 1,500,000 and «دو
// هزار و ربع» is 2,250 (the money package only knows «دو و نیم میلیون»).
func parseWithTrailingFraction(expr []string, opt money.Options) (money.Parsed, error) {
	n := len(expr)
	if n >= 3 {
		if fr, ok := fractionOf[expr[n-1]]; ok {
			if f, isUnit := unitFactor[expr[n-2]]; isUnit {
				base, err := money.ParseExpr(expr[:n-1], opt)
				if err != nil {
					return base, err
				}
				base.Value += f * fr[0] / fr[1]
				if opt.MaxAmount > 0 && base.Value > opt.MaxAmount {
					return base, money.ErrTooLarge
				}
				return base, nil
			}
		}
	}
	return money.ParseExpr(expr, opt)
}

// exceedsMaxHint names the ceiling so the user knows what to write instead.
func exceedsMaxHint(max int64) string {
	if max <= 0 {
		return hintExceedsMax
	}
	return hintExceedsMax + " (حداکثر " + money.Toman(max) + ")"
}

// hasHugeLiteral reports a digit token whose integer part exceeds 10 digits.
func hasHugeLiteral(expr []string) bool {
	for _, e := range expr {
		if !isLiteralNumber(e) {
			continue
		}
		digits := 0
		for _, r := range e {
			if r == '.' {
				break
			}
			digits++
		}
		if digits > 10 {
			return true
		}
	}
	return false
}
