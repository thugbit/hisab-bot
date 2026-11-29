package parser

import "unicode"

// tokenize splits the original text into tokens, each carrying its byte span
// so the reason can be sliced out with the user's original spelling.
//
// Digit runs stay together across thousands separators («۲۵۰٬۰۰۰» → one
// number), a decimal point is kept only between digits, and letter runs
// become their own token so «۲۰۰تومن» and «۲۰۰k» split correctly.
func tokenize(src string) []tok {
	var out []tok
	rs := []rune(src)
	// byteOff[i] is the byte offset of rs[i]; byteOff[len(rs)] == len(src).
	byteOff := make([]int, len(rs)+1)
	off := 0
	for i, r := range rs {
		byteOff[i] = off
		off += len(string(r))
	}
	byteOff[len(rs)] = off

	push := func(text string, kind tokKind, s, e int) {
		if text == "" {
			return
		}
		out = append(out, tok{text: text, kind: kind, member: -1, start: byteOff[s], end: byteOff[e]})
	}

	i := 0
	for i < len(rs) {
		r := rs[i]
		switch {
		case isDigitRune(r):
			j := i
			var b []rune
			for j < len(rs) {
				c := rs[j]
				switch {
				case isDigitRune(c):
					b = append(b, normDigit(c))
					j++
				case groupRune(c) && j+1 < len(rs) && isDigitRune(rs[j+1]):
					j++ // thousands separator inside a digit run
				case decimalRune(c) && j+1 < len(rs) && isDigitRune(rs[j+1]) && !hasDecimal(b):
					b = append(b, '.')
					j++
				default:
					goto numDone
				}
			}
		numDone:
			push(string(b), tkNumber, i, j)
			i = j

		case isLetterRune(r):
			j := i
			for j < len(rs) && isLetterRune(rs[j]) {
				j++
			}
			push(normalise(string(rs[i:j])), tkWord, i, j)
			i = j

		case r == '،' || r == ',':
			push(",", tkConj, i, i+1)
			i++

		case r == '-' || r == '−':
			push("-", tkWord, i, i+1)
			i++

		case r == '؟' || r == '?':
			push("؟", tkQuestion, i, i+1)
			i++

		case unicode.IsSpace(r):
			i++

		case isPunctOrEmoji(r):
			i++ // dropped (emoji, dots, exclamation, …)

		default:
			// Unknown rune: keep it as a word token so nothing is silently
			// lost and fuzz input never panics.
			j := i
			for j < len(rs) && !isDigitRune(rs[j]) && !isLetterRune(rs[j]) &&
				!unicode.IsSpace(rs[j]) && !isPunctOrEmoji(rs[j]) &&
				rs[j] != '،' && rs[j] != ',' && rs[j] != '-' && rs[j] != '؟' && rs[j] != '?' {
				j++
			}
			if j == i {
				j++
			}
			push(normalise(string(rs[i:j])), tkWord, i, j)
			i = j
		}
	}
	return out
}

func normDigit(r rune) rune {
	switch {
	case r >= '0' && r <= '9':
		return r
	case r >= '۰' && r <= '۹':
		return '0' + (r - '۰')
	case r >= '٠' && r <= '٩':
		return '0' + (r - '٠')
	}
	return r
}

func hasDecimal(b []rune) bool {
	for _, c := range b {
		if c == '.' {
			return true
		}
	}
	return false
}

// isPunctOrEmoji reports whether r is punctuation or an emoji to be dropped.
func isPunctOrEmoji(r rune) bool {
	if r < 0x20 {
		return true
	}
	return unicode.IsPunct(r) || unicode.IsSymbol(r)
}
