package jalali

import (
	"testing"
	"time"
)

// utc builds a Gregorian date at midnight UTC.
func utc(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// TestFromGregorianKnownDates checks well-known conversions in both
// directions.
func TestFromGregorianKnownDates(t *testing.T) {
	tests := []struct {
		name string
		greg time.Time
		jy   int
		jm   int
		jd   int
	}{
		{"today-ish", utc(2026, time.November, 28), 1405, 9, 7},
		{"nowruz 1405", utc(2026, time.March, 21), 1405, 1, 1},
		{"nowruz 1404", utc(2025, time.March, 21), 1404, 1, 1},
		{"nowruz 1403", utc(2024, time.March, 20), 1403, 1, 1},
		{"islamic republic declaration", utc(1979, time.February, 11), 1357, 11, 22},
		{"gregorian new year 2000", utc(2000, time.January, 1), 1378, 10, 11},
		{"gregorian new year 2026", utc(2026, time.January, 1), 1404, 10, 11},
		{"gregorian new year eve 2026", utc(2026, time.December, 31), 1405, 10, 10},
		{"jalali epoch", time.Date(622, time.March, 22, 0, 0, 0, 0, time.UTC), 1, 1, 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jy, jm, jd := FromGregorian(tt.greg)
			if jy != tt.jy || jm != tt.jm || jd != tt.jd {
				t.Errorf("FromGregorian(%s) = %04d/%02d/%02d, want %04d/%02d/%02d",
					tt.greg.Format("2006-01-02"), jy, jm, jd, tt.jy, tt.jm, tt.jd)
			}
			if got := ToGregorian(tt.jy, tt.jm, tt.jd); !got.Equal(tt.greg) {
				t.Errorf("ToGregorian(%d, %d, %d) = %s, want %s",
					tt.jy, tt.jm, tt.jd, got.Format("2006-01-02"), tt.greg.Format("2006-01-02"))
			}
		})
	}
}

// TestRoundTripGregorianToJalali converts every day of a 60 year span and
// asserts the conversion is reversible.
func TestRoundTripGregorianToJalali(t *testing.T) {
	const start, end = 1990, 2050

	count := 0
	for d := utc(start, time.January, 1); d.Year() < end; d = d.AddDate(0, 0, 1) {
		jy, jm, jd := FromGregorian(d)
		back := ToGregorian(jy, jm, jd)
		if !back.Equal(d) {
			t.Fatalf("round trip failed for %s: got Jalali %d/%d/%d -> %s",
				d.Format("2006-01-02"), jy, jm, jd, back.Format("2006-01-02"))
		}
		count++
	}
	if count < 3000 {
		t.Fatalf("round trip covered only %d dates, want at least 3000", count)
	}
	t.Logf("round tripped %d Gregorian dates", count)
}

// TestRoundTripJalaliToGregorian walks every valid Jalali date of a 60 year
// span and asserts the conversion is reversible.
func TestRoundTripJalaliToGregorian(t *testing.T) {
	const startYear, endYear = 1369, 1429

	count := 0
	for jy := startYear; jy <= endYear; jy++ {
		for jm := 1; jm <= 12; jm++ {
			for jd := 1; jd <= MonthLength(jy, jm); jd++ {
				d := ToGregorian(jy, jm, jd)
				gy, gm, gd := FromGregorian(d)
				if gy != jy || gm != jm || gd != jd {
					t.Fatalf("round trip failed for %d/%02d/%02d: %s became %d/%02d/%02d",
						jy, jm, jd, d.Format("2006-01-02"), gy, gm, gd)
				}
				count++
			}
		}
	}
	if count < 3000 {
		t.Fatalf("round trip covered only %d dates, want at least 3000", count)
	}
	t.Logf("round tripped %d Jalali dates", count)
}

// TestMonthLengthsAndLeapYears checks month lengths, leap years and the
// invariant that the day after the last day of Esfand is 1 Farvardin of the
// next year.
func TestMonthLengthsAndLeapYears(t *testing.T) {
	leapYears := map[int]bool{
		1357: false,
		1378: false,
		1399: true,
		1403: true,
		1404: false,
		1405: false,
	}
	for jy, want := range leapYears {
		if got := IsLeap(jy); got != want {
			t.Errorf("IsLeap(%d) = %v, want %v", jy, got, want)
		}
	}

	for jy := 1370; jy <= 1430; jy++ {
		leap := IsLeap(jy)

		// Months 1-6 always have 31 days, months 7-11 always have 30.
		for jm := 1; jm <= 6; jm++ {
			if got := MonthLength(jy, jm); got != 31 {
				t.Fatalf("%d/%02d has %d days, want 31", jy, jm, got)
			}
		}
		for jm := 7; jm <= 11; jm++ {
			if got := MonthLength(jy, jm); got != 30 {
				t.Fatalf("%d/%02d has %d days, want 30", jy, jm, got)
			}
		}

		// Esfand (month 12) has 30 days in a leap year, 29 otherwise.
		wantEsfand := 29
		if leap {
			wantEsfand = 30
		}
		if got := MonthLength(jy, 12); got != wantEsfand {
			t.Fatalf("Esfand %d has %d days, want %d (leap=%v)", jy, got, wantEsfand, leap)
		}

		// The day after the last day of Esfand is 1 Farvardin next year.
		lastEsfand := ToGregorian(jy, 12, wantEsfand)
		nextFarvardin := lastEsfand.AddDate(0, 0, 1)
		ny, nm, nd := FromGregorian(nextFarvardin)
		if ny != jy+1 || nm != 1 || nd != 1 {
			t.Fatalf("day after Esfand %d (%s) is %d/%02d/%02d, want %d/01/01",
				jy, lastEsfand.Format("2006-01-02"), ny, nm, nd, jy+1)
		}

		// Esfand 30 only exists in leap years.
		gy, gm, gd := FromGregorian(ToGregorian(jy, 12, 30))
		if valid := gy == jy && gm == 12 && gd == 30; valid != leap {
			t.Fatalf("Esfand 30 of %d round trips as %d/%02d/%02d, leap=%v", jy, gy, gm, gd, leap)
		}
	}
}

// TestFormat checks Persian digits and zero padding.
func TestFormat(t *testing.T) {
	tests := []struct {
		y, m, d int
		want    string
	}{
		{1405, 9, 7, "\u06F1\u06F4\u06F0\u06F5/\u06F0\u06F9/\u06F0\u06F7"},
		{1405, 1, 1, "\u06F1\u06F4\u06F0\u06F5/\u06F0\u06F1/\u06F0\u06F1"},
		{1404, 10, 11, "\u06F1\u06F4\u06F0\u06F4/\u06F1\u06F0/\u06F1\u06F1"},
		{1357, 12, 29, "\u06F1\u06F3\u06F5\u06F7/\u06F1\u06F2/\u06F2\u06F9"},
	}
	for _, tt := range tests {
		got := Format(tt.y, tt.m, tt.d)
		if got != tt.want {
			t.Errorf("Format(%d, %d, %d) = %q, want %q", tt.y, tt.m, tt.d, got, tt.want)
		}
		for _, r := range got {
			if r >= '0' && r <= '9' {
				t.Errorf("Format(%d, %d, %d) contains ASCII digit %q: %q", tt.y, tt.m, tt.d, r, got)
			}
		}
	}
}

// TestFormatTime checks the convenience formatter, including that the date
// is taken in the time's own location.
func TestFormatTime(t *testing.T) {
	if got, want := FormatTime(utc(2026, time.November, 28).Add(15*time.Hour+30*time.Minute)),
		"\u06F1\u06F4\u06F0\u06F5/\u06F0\u06F9/\u06F0\u06F7"; got != want {
		t.Errorf("FormatTime(UTC) = %q, want %q", got, want)
	}

	// Tehran is UTC+3:30, so 00:30 on 29 November there is already the
	// next Jalali day while UTC still reads 28 November.
	tehran := time.FixedZone("IRST", 3*3600+1800)
	local := time.Date(2026, time.November, 29, 0, 30, 0, 0, tehran)
	if got, want := FormatTime(local), "\u06F1\u06F4\u06F0\u06F5/\u06F0\u06F9/\u06F0\u06F8"; got != want {
		t.Errorf("FormatTime(Tehran) = %q, want %q", got, want)
	}
	if got, want := FormatTime(local.UTC()), "\u06F1\u06F4\u06F0\u06F5/\u06F0\u06F9/\u06F0\u06F7"; got != want {
		t.Errorf("FormatTime(UTC) = %q, want %q", got, want)
	}
}

// TestPersianDigits keeps the digit table anchored to U+06F0..U+06F9.
func TestPersianDigits(t *testing.T) {
	tests := map[string]string{
		"":                         "",
		"0":                        "\u06F0",
		"9":                        "\u06F9",
		"1234567890":               "\u06F1\u06F2\u06F3\u06F4\u06F5\u06F6\u06F7\u06F8\u06F9\u06F0",
		"abc":                      "abc",
		"\u06F1\u06F4\u06F0\u06F5": "\u06F1\u06F4\u06F0\u06F5",
	}
	for in, want := range tests {
		if got := persianDigits(in); got != want {
			t.Errorf("persianDigits(%q) = %q, want %q", in, got, want)
		}
	}
}
