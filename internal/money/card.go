package money

import (
	"errors"
	"strings"
)

// Card validation errors. The bot maps each onto its own Persian message.
var (
	ErrCardChars  = errors.New("money: card has non-digit characters")
	ErrCardLength = errors.New("money: card must have 16 digits")
	ErrCardLuhn   = errors.New("money: card fails the checksum")
)

// CardDigits is the length of an Iranian bank card number.
const CardDigits = 16

// NormalizeCard converts Persian and Arabic-Indic digits to ASCII and strips
// the separators people paste into a card number: spaces, dashes, commas and
// zero-width joiners. Anything else is left in place so ValidateCard can
// reject it instead of silently accepting a mangled number.
func NormalizeCard(s string) string {
	s = ToLatinDigits(s)
	return strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\n', '\r', '-', '\u2013', '\u2014', '_', ',', '\u066c', '\u060c',
			'\u00a0', '\u200b', '\u200c', '\u200d', '\u200e', '\u200f', '\ufeff':
			return -1
		}
		return r
	}, strings.TrimSpace(s))
}

// ValidateCard normalises s and checks it is exactly 16 digits with a valid
// Luhn checksum. It returns the normalised number.
func ValidateCard(s string) (string, error) {
	card := NormalizeCard(s)
	for _, r := range card {
		if r < '0' || r > '9' {
			return "", ErrCardChars
		}
	}
	if len(card) != CardDigits {
		return "", ErrCardLength
	}
	if !luhnOK(card) {
		return "", ErrCardLuhn
	}
	return card, nil
}

// luhnOK runs the Luhn checksum over an all-digit string.
func luhnOK(digits string) bool {
	sum := 0
	double := false
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i] - '0')
		if double {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}

// FormatCard groups a normalised card number in fours for display, e.g.
// «6037 9912 3456 7893». Anything that is not a clean digit string is returned
// unchanged so a bad seed is shown as it is stored.
func FormatCard(card string) string {
	for _, r := range card {
		if r < '0' || r > '9' {
			return card
		}
	}
	var b strings.Builder
	for i, r := range card {
		if i > 0 && i%4 == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}
