package money

import "testing"

func TestFormat(t *testing.T) {
	cases := map[int64]string{
		0:          "۰",
		5:          "۵",
		999:        "۹۹۹",
		1000:       "۱٬۰۰۰",
		234000:     "۲۳۴٬۰۰۰",
		1250000:    "۱٬۲۵۰٬۰۰۰",
		-250000:    "-۲۵۰٬۰۰۰",
		1000000000: "۱٬۰۰۰٬۰۰۰٬۰۰۰",
	}
	for in, want := range cases {
		if got := Format(in); got != want {
			t.Errorf("Format(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestToman(t *testing.T) {
	if got := Toman(234000); got != "۲۳۴٬۰۰۰ تومان" {
		t.Errorf("Toman = %q", got)
	}
}

func TestDigitConversion(t *testing.T) {
	if got := ToLatinDigits("۲۵۰ ٣٠٠ 400"); got != "250 300 400" {
		t.Errorf("ToLatinDigits = %q", got)
	}
	if got := ToPersianDigits("250"); got != "۲۵۰" {
		t.Errorf("ToPersianDigits = %q", got)
	}
}

// TestParseExpr covers the §8.4 number rules end to end.
func TestParseExpr(t *testing.T) {
	opt := Options{BareMultiplier: 1000, MaxAmount: 1_000_000_000}

	ok := map[string]int64{
		// bare-number rule: below 10000 a bare number means thousands
		"200":    200_000,
		"250":    250_000,
		"1500":   1_500_000,
		"10000":  10_000,
		"250000": 250_000,
		"120":    120_000,
		// explicit multipliers override the bare rule
		"250 هزار":       250_000,
		"50 k":           50_000,
		"50 K":           50_000,
		"2 میلیون":       2_000_000,
		"2 میلیون و 300": 2_300_000,
		"1.5 میلیون":     1_500_000,
		"1/5 میلیون":     1_500_000,
		"250 هزار تومن":  250_000,
		// number words
		"دویست و پنجاه":           250_000,
		"دویست و پنجاه و سه هزار": 253_000,
		"دو و نیم میلیون":         2_500_000,
		// toman marker keeps the bare rule
		"250000 تومان": 250_000,
		"200 تومان":    200_000,
		// rial
		"200 هزار ریال": 20_000,
		"200 ریال":      20,
	}
	for in, want := range ok {
		got, err := ParseExpr(TokenizeNumber(in), opt)
		if err != nil {
			t.Errorf("ParseExpr(%q) error: %v", in, err)
			continue
		}
		if got.Value != want {
			t.Errorf("ParseExpr(%q) = %d, want %d", in, got.Value, want)
		}
	}

	// An explicit unit suppresses the bare rule even for small numbers.
	got, err := ParseExpr(TokenizeNumber("3 هزار"), opt)
	if err != nil || got.Value != 3000 {
		t.Errorf("3 هزار = (%d, %v), want 3000", got.Value, err)
	}

	// Small toman is flagged for clarification, not silently multiplied.
	got, err = ParseExpr(TokenizeNumber("2 تومن"), opt)
	if err != nil {
		t.Fatalf("2 تومن error: %v", err)
	}
	if !got.SmallToman || got.RawValue != 2 {
		t.Errorf("2 تومن = small=%v raw=%d, want small with raw 2", got.SmallToman, got.RawValue)
	}
	got, err = ParseExpr(TokenizeNumber("یه تومن"), opt)
	if err != nil || !got.SmallToman {
		t.Errorf("یه تومن = (%+v, %v), want SmallToman", got, err)
	}
	// «250 تومن» is not small: the bare rule applies.
	got, err = ParseExpr(TokenizeNumber("250 تومن"), opt)
	if err != nil || got.Value != 250_000 || got.SmallToman {
		t.Errorf("250 تومن = (%d, small=%v, %v)", got.Value, got.SmallToman, err)
	}

	// Errors.
	bad := map[string]error{
		"":           ErrEmpty,
		"abc":        ErrSyntax,
		"0":          ErrZero,
		"-200":       ErrNegative,
		"منفی 200":   ErrNegative,
		"9999999999": ErrTooLarge,
	}
	for in, wantErr := range bad {
		if _, err := ParseExpr(TokenizeNumber(in), opt); err != wantErr {
			t.Errorf("ParseExpr(%q) err = %v, want %v", in, err, wantErr)
		}
	}
}

func TestParseTyped(t *testing.T) {
	opt := Options{}
	cases := map[string]int64{
		"250000":       250_000,
		"250,000":      250_000,
		"۲۵۰۰۰۰":       250_000,
		"٢٥٠٠٠٠":       250_000,
		"250":          250_000, // bare rule applies in the button flow too
		"1.5":          1_500,   // 1.5 * 1000 via the bare rule
		"500000 تومان": 500_000,
		"250.000":      250_000,
		"200تومن":      200_000, // attached unit
	}
	for in, want := range cases {
		got, err := ParseTyped(in, opt)
		if err != nil {
			t.Errorf("ParseTyped(%q) error: %v", in, err)
			continue
		}
		if got.Value != want {
			t.Errorf("ParseTyped(%q) = %d, want %d", in, got.Value, want)
		}
	}

	if _, err := ParseTyped("-200", opt); err != ErrNegative {
		t.Errorf("ParseTyped(-200) err = %v, want ErrNegative", err)
	}
	if _, err := ParseTyped("abc", opt); err != ErrSyntax {
		t.Errorf("ParseTyped(abc) err = %v, want ErrSyntax", err)
	}
}

func TestNormalizeCard(t *testing.T) {
	cases := map[string]string{
		"6037 9912 3456 7893":   "6037991234567893",
		"6037-9912-3456-7893":   "6037991234567893",
		"۶۰۳۷۹۹۱۲۳۴۵۶۷۸۹۳":      "6037991234567893",
		"٦٠٣٧ ٩٩١٢ ٣٤٥٦ ٧٨٩٣":   "6037991234567893",
		"  6037‌9912 34567893 ": "6037991234567893",
		"6037x":                 "6037x",
	}
	for in, want := range cases {
		if got := NormalizeCard(in); got != want {
			t.Errorf("NormalizeCard(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidateCard(t *testing.T) {
	const good = "6037991234567893"
	ok := []string{good, "6037 9912 3456 7893", "۶۰۳۷-۹۹۱۲-۳۴۵۶-۷۸۹۳", "4111111111111111"}
	for _, in := range ok {
		if _, err := ValidateCard(in); err != nil {
			t.Errorf("ValidateCard(%q) = %v, want ok", in, err)
		}
	}
	if got, _ := ValidateCard("6037 9912 3456 7893"); got != good {
		t.Errorf("normalised = %q, want %q", got, good)
	}

	bad := map[string]error{
		"":                    ErrCardLength,
		"6037":                ErrCardLength,
		"60379912345678931":   ErrCardLength,
		"6037991234567894":    ErrCardLuhn,
		"6037 9912 3456 789x": ErrCardChars,
		"کارت من":             ErrCardChars,
	}
	for in, want := range bad {
		if _, err := ValidateCard(in); err != want {
			t.Errorf("ValidateCard(%q) = %v, want %v", in, err, want)
		}
	}
}

func TestFormatCard(t *testing.T) {
	if got := FormatCard("6037991234567893"); got != "6037 9912 3456 7893" {
		t.Errorf("FormatCard = %q", got)
	}
	if got := FormatCard("abc"); got != "abc" {
		t.Errorf("FormatCard(non-digit) = %q", got)
	}
	if got := FormatCard(""); got != "" {
		t.Errorf("FormatCard(empty) = %q", got)
	}
}
