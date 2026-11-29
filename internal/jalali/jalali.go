// Package jalali converts Gregorian dates to the Jalali (Persian, Solar
// Hijri) calendar and formats them with Persian digits.
//
// The implementation is a direct port of the well-known jalaali-js
// algorithm (https://github.com/jalaali/jalaali-js): a table of cycle-break
// years carries the long-term (33-year and 628-year) corrections of the
// Persian calendar, and Julian day number arithmetic does the day counting.
// The package has no external dependencies.
//
// The supported range is Jalali years -61 through 3177 (Gregorian 560
// through 3798). Inputs outside that range are clamped rather than
// panicking; month and day values are not validated or normalized.
package jalali

import (
	"fmt"
	"time"
)

// breaks lists the Jalaali years at which the 33-year leap-cycle rule is
// recalibrated. The distances between consecutive entries encode the
// calendar's long-term leap-year corrections.
var breaks = [...]int{
	-61, 9, 38, 199, 426, 686, 756, 818, 1111, 1181,
	1210, 1635, 2060, 2097, 2192, 2262, 2324, 2394, 2456, 3178,
}

// Supported Jalali year bounds (inclusive).
var (
	minYear = breaks[0]
	maxYear = breaks[len(breaks)-1] - 1
)

// clampYear keeps a Jalali year inside the supported range.
func clampYear(jy int) int {
	if jy < minYear {
		return minYear
	}
	if jy > maxYear {
		return maxYear
	}
	return jy
}

// FromGregorian converts t to its Jalali date, using the calendar date as
// it appears in t's own location.
func FromGregorian(t time.Time) (year, month, day int) {
	gy, gm, gd := t.Date()
	return d2j(g2d(gy, int(gm), gd))
}

// ToGregorian converts a Jalali date to the equivalent Gregorian date at
// midnight UTC.
func ToGregorian(year, month, day int) time.Time {
	gy, gm, gd := d2g(j2d(year, month, day))
	return time.Date(gy, time.Month(gm), gd, 0, 0, 0, 0, time.UTC)
}

// IsLeap reports whether the given Jalali year is a leap year, i.e. one
// with a 30-day Esfand.
func IsLeap(year int) bool {
	return jalCalLeap(clampYear(year)) == 0
}

// MonthLength returns the number of days in the given Jalali month (1-12).
func MonthLength(year, month int) int {
	switch {
	case month <= 6:
		return 31
	case month <= 11:
		return 30
	case IsLeap(year):
		return 30
	default:
		return 29
	}
}

// Format renders a Jalali date as zero-padded Persian digits, for example
// "۱۴۰۵/۰۹/۰۷".
func Format(year, month, day int) string {
	return persianDigits(fmt.Sprintf("%04d/%02d/%02d", year, month, day))
}

// FormatTime converts t to its Jalali date and formats it with Format.
// The time of day is ignored; only the date in t's location is used.
func FormatTime(t time.Time) string {
	year, month, day := FromGregorian(t)
	return Format(year, month, day)
}

// persianDigits rewrites ASCII digits as Extended Arabic-Indic (Persian)
// digits U+06F0..U+06F9, leaving every other rune untouched.
func persianDigits(s string) string {
	out := []rune(s)
	for i, r := range out {
		if r >= '0' && r <= '9' {
			out[i] = '۰' + (r - '0')
		}
	}
	return string(out)
}

// jalCalLeap returns the number of years elapsed since the last leap year
// of the given Jalali year: 0 means the year itself is a leap year, 1 means
// the previous year was, and so on. jy must already be clamped.
func jalCalLeap(jy int) int {
	jp := breaks[0]
	var jm, jump, n int
	for i := 1; i < len(breaks); i++ {
		jm = breaks[i]
		jump = jm - jp
		if jy < jm {
			break
		}
		jp = jm
	}
	n = jy - jp

	// Find how many years have passed since the last leap year.
	if jump-n < 6 {
		n = n - jump + div(jump+4, 33)*33
	}
	leap := mod(mod(n+1, 33)-1, 4)
	if leap == -1 {
		leap = 4
	}
	return leap
}

// jalCal determines the leap status of the Jalali year jy together with
// the Gregorian year (gy) and the day in March of 1 Farvardin, the first
// day of jy. jy must already be clamped. leap is the number of years since
// the last leap year (0 means jy itself is a leap year).
func jalCal(jy int) (leap, gy, march int) {
	gy = jy + 621
	leapJ := -14
	jp := breaks[0]
	var jm, jump int

	// Find the limiting years for the Jalaali year jy.
	for i := 1; i < len(breaks); i++ {
		jm = breaks[i]
		jump = jm - jp
		if jy < jm {
			break
		}
		leapJ += div(jump, 33)*8 + div(mod(jump, 33), 4)
		jp = jm
	}
	n := jy - jp

	// Count the leap years from AD 621 to the beginning of jy.
	leapJ += div(n, 33)*8 + div(mod(n, 33)+3, 4)
	if mod(jump, 33) == 4 && jump-n == 4 {
		leapJ++
	}

	// Count the leap years in the Gregorian calendar until gy.
	leapG := div(gy, 4) - div((div(gy, 100)+1)*3, 4) - 150

	// Determine the Gregorian date of 1 Farvardin.
	march = 20 + leapJ - leapG

	return jalCalLeap(jy), gy, march
}

// j2d converts a Jalali date to its Julian day number.
func j2d(jy, jm, jd int) int {
	_, gy, march := jalCal(clampYear(jy))
	return g2d(gy, 3, march) + (jm-1)*31 - div(jm, 7)*(jm-7) + jd - 1
}

// d2j converts a Julian day number to its Jalali date.
func d2j(jdn int) (jy, jm, jd int) {
	gy, _, _ := d2g(jdn) // Calculate Gregorian year (gy).
	jy = clampYear(gy - 621)
	leap, _, march := jalCal(jy)
	jdn1f := g2d(gy, 3, march)

	// Find number of days passed since 1 Farvardin.
	k := jdn - jdn1f
	if k >= 0 {
		if k <= 185 {
			// The first six months.
			return jy, 1 + div(k, 31), mod(k, 31) + 1
		}
		// The remaining months.
		k -= 186
	} else {
		// A date in the previous Jalaali year.
		jy--
		k += 179
		if leap == 1 {
			k++
		}
	}
	return jy, 7 + div(k, 30), mod(k, 30) + 1
}

// g2d calculates the Julian day number from a Gregorian date.
func g2d(gy, gm, gd int) int {
	d := div((gy+div(gm-8, 6)+100100)*1461, 4) +
		div(153*mod(gm+9, 12)+2, 5) + gd - 34840408
	d = d - div(div(gy+100100+div(gm-8, 6), 100)*3, 4) + 752
	return d
}

// d2g calculates the Gregorian date from a Julian day number.
func d2g(jdn int) (gy, gm, gd int) {
	j := 4*jdn + 139361631
	j = j + div(div(4*jdn+183187720, 146097)*3, 4)*4 - 3908
	i := div(mod(j, 1461), 4)*5 + 308
	gd = div(mod(i, 153), 5) + 1
	gm = mod(div(i, 153), 12) + 1
	gy = div(j, 1461) - 100100 + div(8-gm, 6)
	return gy, gm, gd
}

// div truncates toward zero, matching the reference implementation's
// ~~(a / b).
func div(a, b int) int { return a / b }

// mod is the remainder of truncating division, matching the reference
// implementation's a - ~~(a / b) * b.
func mod(a, b int) int { return a % b }
