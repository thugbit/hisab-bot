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
func findAmounts(toks []tok, opt money.Options) ([]amountOcc, int) {
	var out []amountOcc
	perPerson := -1
	i := 0
	for i < len(toks) {
		if !toks[i].isNumberish() {
			i++
			continue
		}
		// A bare «ه» is the negation unless a neighbour is also numeric.
		if toks[i].text == "نه" && !neighbourNumberish(toks, i) {
			i++
			continue
		}
		start := i
		j := i
		for j < len(toks) {
			if toks[j].isNumberish() {
				j++
				continue
			}
			if toks[j].kind == tkConj && j+1 < len(toks) &&
				toks[j+1].isNumberish() && canMerge(toks, start, j, j+1) {
				j += 2
				continue
			}
			break
		}
		// Quantity guard: «۲ تا پیتزا ۴۰۰» — the first number is a count.
		if j < len(toks) && toks[j].kind == tkQuantity {
			i++
			continue
		}

		expr := make([]string, 0, j-start)
		for k := start; k < j; k++ {
			if toks[k].kind == tkConj {
				continue // connector inside the expression
			}
			expr = append(expr, toks[k].text)
		}
		occ := amountOcc{s: start, e: j}
		p, err := money.ParseExpr(expr, opt)
		if err != nil {
			occ.err = amountError(err)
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
	return out, perPerson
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
func amountError(err error) *Result {
	switch err {
	case money.ErrNegative:
		r := unintelligible(ReasonNegative, "مبلغ نمیتونه منفی باشه")
		return &r
	case money.ErrZero:
		r := unintelligible(ReasonInvalidAmount, "مبلغ نامعتبره")
		return &r
	case money.ErrTooLarge:
		r := unintelligible(ReasonExceedsMax, "مبلغ خیلی زیاده")
		return &r
	default:
		r := unintelligible(ReasonInvalidAmount, "مبلغ نامعتبره")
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
			r := unintelligible(ReasonInvalidAmount, "مبلغ نامعتبره")
			return &r
		}
		if a.val > opt.MaxAmount {
			r := unintelligible(ReasonExceedsMax, "مبلغ خیلی زیاده")
			return &r
		}
		if a.parsed.SmallToman {
			return &Result{
				Status: Clarify,
				Clarify: &Clarification{
					Case:       CaseSmallToman,
					Context:    "مبلغ «" + money.Format(a.parsed.RawValue) + " تومان»؟",
					MemberIdx:  append([]int(nil), mentions...),
					SmallValue: a.parsed.RawValue,
					Reason:     reasonText(raw, toks, 0, len(toks)),
				},
			}
		}
	}
	return nil
}
