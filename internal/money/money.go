// Package money formats and parses Iranian toman amounts.
//
// All amounts are integer toman. Display uses Persian digits with the Arabic
// thousands separator U+066C, e.g. «۲۳۴٬۰۰۰». Parsing accepts Persian (۰-۹),
// Arabic-Indic (٠-٩) and Latin (0-9) digits, Persian number words, and the
// units هزار/k/میلیون/تومان/ریال. A "bare" number below BareMultiplier means
// thousands of toman (friends write «۲۰۰» for 200,000).
package money

import (
	"errors"
	"strconv"
	"strings"
)

// Defaults match the deployment configuration.
const (
	DefaultBareMultiplier = 1000
	DefaultBareThreshold  = 10_000
	DefaultMaxAmount      = 1_000_000_000
)

// Parse errors. The parser maps these onto user-facing Persian messages.
var (
	ErrEmpty    = errors.New("money: empty expression")
	ErrSyntax   = errors.New("money: not a number")
	ErrNegative = errors.New("money: negative")
	ErrZero     = errors.New("money: zero")
	ErrTooLarge = errors.New("money: exceeds maximum")
)

// Options controls interpretation of a numeric expression.
type Options struct {
	BareMultiplier int64 // value applied to bare numbers (default 1000)
	BareThreshold  int64 // bare numbers below this are multiplied (default 10000)
	MaxAmount      int64 // inclusive upper bound (default 1e9)
}

func (o Options) withDefaults() Options {
	if o.BareMultiplier <= 0 {
		o.BareMultiplier = DefaultBareMultiplier
	}
	if o.BareThreshold <= 0 {
		o.BareThreshold = DefaultBareThreshold
	}
	if o.MaxAmount <= 0 {
		o.MaxAmount = DefaultMaxAmount
	}
	return o
}

// Parsed is the result of parsing one numeric expression.
type Parsed struct {
	Value       int64 // final amount in toman
	RawValue    int64 // assembled value before the bare-number rule
	Explicit    bool  // an explicit multiplier (هزار/k/میلیون/ریال) was present
	TomanMarker bool  // تومان/تومن/ت present
	Rial        bool  // ریال present
	SmallToman  bool  // «N تومن» with integer N < 10: ambiguous, needs clarification
}

// persianDigits maps ASCII digits to Persian digits.
var persianDigits = [...]rune{'۰', '۱', '۲', '۳', '۴', '۵', '۶', '۷', '۸', '۹'}

// Format renders an integer with Persian digits and U+066C grouping.
// Example: 234000 -> «۲۳۴٬۰۰۰».
func Format(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.FormatInt(n, 10)
	var b strings.Builder
	b.Grow(len(s) + len(s)/3 + 1)
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteRune('٬')
		}
		b.WriteRune(persianDigits[c-'0'])
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// Toman renders an amount with its unit: «۲۳۴٬۰۰۰ تومان».
func Toman(n int64) string { return Format(n) + " تومان" }

// ToPersianDigits converts every Latin digit in s to its Persian form.
func ToPersianDigits(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(persianDigits[r-'0'])
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ToLatinDigits converts Persian and Arabic-Indic digits to ASCII.
func ToLatinDigits(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= '۰' && r <= '۹':
			b.WriteRune('0' + (r - '۰'))
		case r >= '٠' && r <= '٩':
			b.WriteRune('0' + (r - '٠'))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ---- lexicon ----

// numberWords maps normalised Persian number words to their value.
var numberWords = map[string]int64{
	// units
	"یک": 1, "یه": 1, "دو": 2, "سه": 3, "چهار": 4, "پنج": 5,
	"شش": 6, "شیش": 6, "هفت": 7, "هشت": 8, "نه": 9,
	// teens
	"ده": 10, "یازده": 11, "دوازده": 12, "سیزده": 13, "چهارده": 14,
	"پانزده": 15, "پونزده": 15, "شانزده": 16, "شونزده": 16,
	"هفده": 17, "هجده": 18, "نوزده": 19,
	// tens
	"بیست": 20, "سی": 30, "چهل": 40, "پنجاه": 50, "شصت": 60,
	"هفتاد": 70, "هشتاد": 80, "نود": 90,
	// hundreds
	"صد": 100, "یکصد": 100, "دویست": 200, "دویس": 200, "سیصد": 300,
	"چهارصد": 400, "پانصد": 500, "پونصد": 500, "ششصد": 600, "شیشصد": 600,
	"هفتصد": 700, "هشتصد": 800, "نهصد": 900,
}

// fractionWords map to a (numerator, denominator) pair.
var fractionWords = map[string]struct{ num, den int64 }{
	"نیم":  {1, 2},
	"ربع":  {1, 4},
	"چارک": {1, 4},
}

// multiplierWords map to their factor. «م» is handled contextually by the
// parser (it only counts directly after a number).
var multiplierWords = map[string]int64{
	"هزار": 1000, "k": 1000, "K": 1000,
	"میلیون": 1_000_000, "ملیون": 1_000_000, "میلی": 1_000_000, "م": 1_000_000,
}

// tomanWords are unit markers only: they do not override the bare-number rule.
var tomanWords = map[string]bool{
	"تومان": true, "تومن": true, "ت": true, "توماني": true,
}

// IsNumberWord reports whether w is a Persian number word (including fractions).
func IsNumberWord(w string) bool {
	if _, ok := numberWords[w]; ok {
		return true
	}
	_, ok := fractionWords[w]
	return ok
}

// IsMultiplierWord reports whether w multiplies the preceding number.
func IsMultiplierWord(w string) bool {
	_, ok := multiplierWords[w]
	return ok
}

// IsTomanWord reports whether w is a toman unit marker.
func IsTomanWord(w string) bool { return tomanWords[w] }

// IsRialWord reports whether w is the rial marker.
func IsRialWord(w string) bool { return w == "ریال" }

// IsUnitWord reports whether w is any unit/marker token.
func IsUnitWord(w string) bool {
	return IsMultiplierWord(w) || IsTomanWord(w) || IsRialWord(w)
}

// numberValue returns the integer value of a number word.
func numberValue(w string) (int64, bool) {
	v, ok := numberWords[w]
	return v, ok
}

// fractionValue returns numerator/denominator of a fraction word.
func fractionValue(w string) (int64, int64, bool) {
	f, ok := fractionWords[w]
	return f.num, f.den, ok
}

// ---- parsing ----

// rat is an exact rational with a power-of-ten denominator, used so that
// «۱.۵ میلیون» never goes through floating point.
type rat struct {
	mant  int64
	scale int // value = mant / 10^scale
}

func (r rat) add(o rat) rat {
	if r.scale == o.scale {
		return rat{mant: r.mant + o.mant, scale: r.scale}
	}
	a, b := r, o
	if a.scale < b.scale {
		for a.scale < b.scale {
			a.mant *= 10
			a.scale++
		}
	} else {
		for b.scale < a.scale {
			b.mant *= 10
			b.scale++
		}
	}
	return rat{mant: a.mant + b.mant, scale: a.scale}
}

func (r rat) mul(m int64) rat { return rat{mant: r.mant * m, scale: r.scale} }

// toInt rounds half-up and reports overflow-free conversion.
func (r rat) toInt() (int64, bool) {
	m, s := r.mant, r.scale
	if m < 0 {
		return 0, false
	}
	for s > 0 {
		if s >= 18 {
			return 0, false
		}
		d := int64(1)
		for i := 0; i < s; i++ {
			d *= 10
		}
		q, rem := m/d, m%d
		if rem*2 >= d {
			q++
		}
		return q, true
	}
	return m, true
}

// literalNumber parses a plain digit token (already ASCII) with an optional
// decimal separator. It returns mant/scale.
func literalNumber(tok string) (rat, bool) {
	if tok == "" {
		return rat{}, false
	}
	neg := false
	if strings.HasPrefix(tok, "-") || strings.HasPrefix(tok, "−") {
		neg = true
		tok = strings.TrimLeft(tok, "-−")
	}
	if tok == "" {
		return rat{}, false
	}
	// Split on a single decimal point.
	dot := strings.IndexByte(tok, '.')
	var mant int64
	var scale int
	if dot < 0 {
		v, err := strconv.ParseInt(tok, 10, 64)
		if err != nil {
			return rat{}, false
		}
		mant = v
	} else {
		intPart, fracPart := tok[:dot], tok[dot+1:]
		if intPart == "" || fracPart == "" {
			return rat{}, false
		}
		for _, c := range intPart + fracPart {
			if c < '0' || c > '9' {
				return rat{}, false
			}
		}
		iv, err := strconv.ParseInt(intPart+fracPart, 10, 64)
		if err != nil {
			return rat{}, false
		}
		mant = iv
		scale = len(fracPart)
	}
	if neg {
		return rat{}, false // handled by the caller as ErrNegative
	}
	return rat{mant: mant, scale: scale}, true
}

// numericToken reports whether tok is a literal digit string (with optional
// decimal point).
func numericToken(tok string) bool {
	_, ok := literalNumber(tok)
	return ok
}

// ParseExpr assembles a numeric expression from already-normalised tokens.
// Tokens may include number words, literals, «و» connectors (ignored), unit
// words and the fraction words نیم/ربع. It returns ErrSyntax when the tokens
// do not form a number at all.
func ParseExpr(tokens []string, opt Options) (Parsed, error) {
	opt = opt.withDefaults()
	if len(tokens) == 0 {
		return Parsed{}, ErrEmpty
	}

	var (
		total      rat
		group      []rat
		explicit   bool
		tomanMark  bool
		rial       bool
		afterMill  bool
		sawNumber  bool
		negativity bool
	)

	flush := func(mult int64, isRial bool) {
		gv := rat{}
		for _, p := range group {
			gv = gv.add(p)
		}
		if isRial {
			total = total.add(gv)
			rial = true
			explicit = true
		} else {
			total = total.add(gv.mul(mult))
			explicit = true
		}
		group = group[:0]
	}

	for _, tok := range tokens {
		switch {
		case tok == "منفی" || tok == "-":
			negativity = true

		case tok == "و":
			// connector only

		case IsRialWord(tok):
			if len(group) > 0 {
				flush(1, true)
			} else {
				rial = true
				explicit = true
			}

		case IsTomanWord(tok):
			tomanMark = true

		case IsMultiplierWord(tok):
			if tok == "م" && !sawNumber {
				// «م» only counts directly after a number; otherwise it is
				// a stray letter and not part of this expression.
				continue
			}
			if len(group) == 0 {
				// A unit with no preceding number: ignore (e.g. «تومان» alone
				// is handled by the toman branch above).
				continue
			}
			mult := multiplierWords[tok]
			flush(mult, false)
			if mult >= 1_000_000 {
				afterMill = true
			}

		case IsNumberWord(tok):
			sawNumber = true
			if num, den, isFrac := fractionValue(tok); isFrac {
				// exact fraction with a power-of-ten denominator
				group = append(group, rat{mant: num * pow10(4) / den, scale: 4})
			} else if v, ok := numberValue(tok); ok {
				group = append(group, rat{mant: v, scale: 0})
			}

		case numericToken(tok):
			r, ok := literalNumber(tok)
			if !ok {
				return Parsed{}, ErrSyntax
			}
			sawNumber = true
			group = append(group, r)

		default:
			return Parsed{}, ErrSyntax
		}
	}

	// Trailing group with no unit of its own.
	if len(group) > 0 {
		gv := rat{}
		for _, p := range group {
			gv = gv.add(p)
		}
		if afterMill {
			gv = gv.mul(1000)
		}
		total = total.add(gv)
		group = group[:0]
	}

	if !sawNumber {
		return Parsed{}, ErrSyntax
	}
	if negativity {
		return Parsed{}, ErrNegative
	}

	preBare, ok := total.toInt()
	if !ok {
		return Parsed{}, ErrSyntax
	}

	p := Parsed{
		RawValue:    preBare,
		Explicit:    explicit,
		TomanMarker: tomanMark,
		Rial:        rial,
	}

	value := preBare
	switch {
	case rial:
		// rial -> toman: divide by 10, round half-up.
		q, rem := preBare/10, preBare%10
		if rem >= 5 {
			q++
		}
		value = q
		p.RawValue = q
	default:
		// Bare-number rule: a bare number below the threshold means thousands.
		if !explicit && preBare > 0 && preBare < opt.BareThreshold {
			total = total.mul(opt.BareMultiplier)
			v, ok := total.toInt()
			if !ok {
				return Parsed{}, ErrSyntax
			}
			value = v
		}
		if tomanMark && !explicit && preBare > 0 && preBare < 10 {
			p.SmallToman = true
		}
	}
	p.Value = value

	switch {
	case p.Value <= 0:
		if negativity {
			return p, ErrNegative
		}
		return p, ErrZero
	case p.Value > opt.MaxAmount:
		return p, ErrTooLarge
	}
	return p, nil
}

// ParseTyped parses a single amount typed by a user in the button flow. It
// accepts digits in any script with optional separators and an optional unit.
func ParseTyped(s string, opt Options) (Parsed, error) {
	opt = opt.withDefaults()
	toks := TokenizeNumber(s)
	if len(toks) == 0 {
		return Parsed{}, ErrEmpty
	}
	return ParseExpr(toks, opt)
}

// TokenizeNumber normalises a typed amount into ParseExpr tokens. Digit runs
// stay together (thousand separators inside a run are dropped, so «250,000»
// is one number), a decimal point is kept when it sits between digits, letter
// runs become their own token (so «۲۰۰تومن» splits into «200» «تومن» and a
// stray minus is preserved for negative detection).
func TokenizeNumber(s string) []string {
	s = ToLatinDigits(s)
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}

	var out []string
	var digits strings.Builder
	var letters strings.Builder

	flushDigits := func() {
		if digits.Len() > 0 {
			out = append(out, digits.String())
			digits.Reset()
		}
	}
	flushLetters := func() {
		if letters.Len() > 0 {
			out = append(out, letters.String())
			letters.Reset()
		}
	}
	flushBoth := func() {
		flushDigits()
		flushLetters()
	}

	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r >= '0' && r <= '9':
			flushLetters()
			digits.WriteRune(r)

		case r == '.' || r == '٫' || r == '/':
			// decimal separator only between digits
			if digits.Len() > 0 && i+1 < len(runes) && runes[i+1] >= '0' && runes[i+1] <= '9' {
				digits.WriteByte('.')
				continue
			}
			flushBoth()

		case r == ',' || r == '٬' || r == ' ' || r == '\u00a0' || r == '\u200c' || r == '‌':
			// thousand separator / whitespace inside a number: drop it and
			// keep the digit run joined.
			if digits.Len() > 0 {
				continue
			}
			flushLetters()

		case r == '-' || r == '−':
			flushBoth()
			out = append(out, "-")

		case isLetterRune(r):
			flushDigits()
			letters.WriteRune(r)

		default:
			flushBoth()
		}
	}
	flushBoth()
	return out
}

// isLetterRune reports whether r is a Latin, Persian or Arabic letter.
func isLetterRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
		(r >= 'ء' && r <= 'ی') || (r >= 'آ' && r <= 'ی') || r == 'ك' || r == 'ي'
}

func pow10(n int) int64 {
	v := int64(1)
	for i := 0; i < n; i++ {
		v *= 10
	}
	return v
}
