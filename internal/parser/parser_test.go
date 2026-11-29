package parser

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// goldenRow is one §8.11 expectation. Lines are compared as a sorted set so
// member-table order never leaks into the assertion.
type goldenRow struct {
	id        string
	sender    string
	text      string
	status    Status
	code      ReasonCode // Unintelligible only
	clarCase  ClarificationCase
	clarKeys  []string // expected Clarify.MemberIdx as keys
	clarAmt   int64
	small     int64 // CaseSmallToman raw value
	lines     []Line
	settle    []string
	settleAll bool
}

func line(d, c string, amt int64, reason string) Line {
	return Line{Debtor: d, Creditor: c, Amount: amt, Reason: reason}
}

// goldenCorpus covers the §8 rules: direction frames (R0–R8), expense and
// split rules (E1–E8), amount handling (§8.4), reasons (§8.5), the §8.7
// settle intent, the four §8.8 clarification cases and every §8.9 gate.
var goldenCorpus = []goldenRow{
	// ---- R0: pair frame «X به Y N» ----
	{"T01", "erfan", "ممد به عرفان ۳۰۰ ناهار", Understood, "", 0, nil, 0, 0,
		[]Line{line("mamad", "erfan", 300000, "ناهار")}, nil, false},
	{"T02", "ali", "ممد به عرفان ۳۰۰ ناهار", Unintelligible, ReasonAccess, 0, nil, 0, 0, nil, nil, false},
	{"T03", "mamad", "ممد به عرفان ۳۰۰ ناهار", Understood, "", 0, nil, 0, 0,
		[]Line{line("mamad", "erfan", 300000, "ناهار")}, nil, false},

	// ---- R1: «من به X …» → I owe X ----
	{"T04", "ali", "من به ممد ۵۰۰ کرایه", Understood, "", 0, nil, 0, 0,
		[]Line{line("ali", "mamad", 500000, "کرایه")}, nil, false},
	{"T05", "ali", "من به عرفان ۲۰۰", Understood, "", 0, nil, 0, 0,
		[]Line{line("ali", "erfan", 200000, "—")}, nil, false},

	// ---- R2: «از X طلب دارم» → X owes me ----
	{"T06", "ali", "از عرفان طلب دارم ۲۰۰", Understood, "", 0, nil, 0, 0,
		[]Line{line("erfan", "ali", 200000, "—")}, nil, false},

	// ---- R3/R4: «X برام گرفت» / «برای X گرفتم» ----
	{"T07", "ali", "عرفان برام ۲۰۰ خرید", Understood, "", 0, nil, 0, 0,
		[]Line{line("ali", "erfan", 200000, "—")}, nil, false},
	{"T08", "ali", "برای عرفان ۲۰۰ خریدم", Understood, "", 0, nil, 0, 0,
		[]Line{line("erfan", "ali", 200000, "—")}, nil, false},

	// ---- R5/R6: «به X دادم» / «از X گرفتم» ----
	{"T09", "ali", "به عرفان ۲۰۰ دادم", Understood, "", 0, nil, 0, 0,
		[]Line{line("erfan", "ali", 200000, "—")}, nil, false},
	{"T10", "ali", "از عرفان ۲۰۰ گرفتم", Understood, "", 0, nil, 0, 0,
		[]Line{line("ali", "erfan", 200000, "—")}, nil, false},
	{"T11", "ali", "به ممد ۱۰۰ قرض دادم", Understood, "", 0, nil, 0, 0,
		[]Line{line("mamad", "ali", 100000, "—")}, nil, false},
	{"T12", "ali", "از ممد ۳۰۰ قرض گرفتم", Understood, "", 0, nil, 0, 0,
		[]Line{line("ali", "mamad", 300000, "—")}, nil, false},

	// ---- R7/R8: «X بهم داد» / «به من» ----
	{"T13", "ali", "ممد به من ۲۰۰ داد", Understood, "", 0, nil, 0, 0,
		[]Line{line("ali", "mamad", 200000, "—")}, nil, false},
	{"T14", "ali", "عرفان به من ۲۰۰ بستنی", Understood, "", 0, nil, 0, 0,
		[]Line{line("erfan", "ali", 200000, "بستنی")}, nil, false},

	// ---- §8.6 multi-segment ----
	// Two segments with no direction marker anywhere: never guess (§8.6/§8.9).
	{"T15", "ali", "ممد ۱۰۰ و عرفان ۲۰۰", Unintelligible, ReasonAmbiguous, 0, nil, 0, 0, nil, nil, false},
	{"T16", "ali", "ممد ۱۰۰ کرایه و عرفان ۲۰۰ ناهار", Unintelligible, ReasonAmbiguous, 0, nil, 0, 0, nil, nil, false},
	{"T15b", "ali", "ممد ۱۰۰ و عرفان ۲۰۰ به من", Understood, "", 0, nil, 0, 0,
		[]Line{
			line("mamad", "ali", 100000, "—"),
			line("erfan", "ali", 200000, "—"),
		}, nil, false},
	{"T16b", "ali", "ممد ۱۰۰ کرایه و عرفان ۲۰۰ ناهار به من", Understood, "", 0, nil, 0, 0,
		[]Line{
			line("mamad", "ali", 100000, "کرایه"),
			line("erfan", "ali", 200000, "ناهار"),
		}, nil, false},
	{"T17", "ali", "ممد ۱۲۰ و ۵۰۰", Unintelligible, ReasonMultipleAmounts, 0, nil, 0, 0, nil, nil, false},

	// ---- §8.3 expense and split rules ----
	{"T18", "ali", "شب ۹۰۰ بین همه", Understood, "", 0, nil, 0, 0,
		[]Line{
			line("erfan", "ali", 300000, "شب"),
			line("mamad", "ali", 300000, "شب"),
		}, nil, false},
	{"T19", "ali", "سه نفری ۹۰۰", Understood, "", 0, nil, 0, 0,
		[]Line{
			line("erfan", "ali", 300000, "—"),
			line("mamad", "ali", 300000, "—"),
		}, nil, false},
	{"T20", "ali", "دو نفری ۵۰۰ ممد", Understood, "", 0, nil, 0, 0,
		[]Line{line("mamad", "ali", 250000, "—")}, nil, false},
	{"T21", "ali", "بدون من ۳۰۰ ممد و عرفان", Understood, "", 0, nil, 0, 0,
		[]Line{
			line("mamad", "ali", 150000, "—"),
			line("erfan", "ali", 150000, "—"),
		}, nil, false},
	{"T22", "ali", "ممد و عرفان ۶۰۰", Understood, "", 0, nil, 0, 0,
		[]Line{
			line("mamad", "ali", 200000, "—"),
			line("erfan", "ali", 200000, "—"),
		}, nil, false},
	{"T23", "ali", "ممد و عرفان ۶۰۰ نفری ۲۰۰", Understood, "", 0, nil, 0, 0,
		[]Line{
			line("mamad", "ali", 200000, "—"),
			line("erfan", "ali", 200000, "—"),
		}, nil, false},
	{"T24", "ali", "ممد ۳۰۰ نفری ۱۰۰", Unintelligible, ReasonTotalMismatch, 0, nil, 0, 0, nil, nil, false},

	// ---- E8: someone else paid ----
	{"T25", "ali", "ممد حساب کرد ۹۰۰ بین همه", Understood, "", 0, nil, 0, 0,
		[]Line{line("ali", "mamad", 300000, "—")}, nil, false},

	// ---- §8.4 amount handling ----
	{"T26", "ali", "ممد ۲۳۴٬۰۰۰", Clarify, "", CaseAmbiguousMember, []string{"mamad"}, 234000, 0, nil, nil, false},
	{"T27", "ali", "ممد ۲۳۴۰۰۰", Clarify, "", CaseAmbiguousMember, []string{"mamad"}, 234000, 0, nil, nil, false},
	{"T28", "ali", "ممد ۲ میلیون و ۳۰۰", Clarify, "", CaseAmbiguousMember, []string{"mamad"}, 2300000, 0, nil, nil, false},
	{"T29", "ali", "ممد دویست و پنجاه", Clarify, "", CaseAmbiguousMember, []string{"mamad"}, 250000, 0, nil, nil, false},
	{"T30", "ali", "ممد ۵ هزار", Clarify, "", CaseAmbiguousMember, []string{"mamad"}, 5000, 0, nil, nil, false},
	{"T31", "ali", "ممد ۵", Clarify, "", CaseAmbiguousMember, []string{"mamad"}, 5000, 0, nil, nil, false},
	{"T32", "ali", "ممد ۱۰۰۰۰", Clarify, "", CaseAmbiguousMember, []string{"mamad"}, 10000, 0, nil, nil, false},
	{"T33", "ali", "ممد ۲ تومن", Clarify, "", CaseSmallToman, nil, 0, 2, nil, nil, false},
	{"T34", "ali", "ممد ۹ تومن", Clarify, "", CaseSmallToman, nil, 0, 9, nil, nil, false},
	{"T35", "ali", "ممد ۰", Unintelligible, ReasonInvalidAmount, 0, nil, 0, 0, nil, nil, false},
	{"T36", "ali", "ممد ۹۹۹۹۹۹۹۹۹۹", Unintelligible, ReasonExceedsMax, 0, nil, 0, 0, nil, nil, false},

	// ---- quantity guard (§8.4): a count is not an amount ----
	{"T37", "ali", "۲ تا پیتزا ۴۰۰", Unintelligible, ReasonMissingPerson, 0, nil, 0, 0, nil, nil, false},
	{"T38", "ali", "ممد به من ۲ تا پیتزا ۴۰۰", Understood, "", 0, nil, 0, 0,
		[]Line{line("mamad", "ali", 400000, "۲ تا پیتزا")}, nil, false},
	{"T39", "ali", "ممد ۲ تا پیتزا ۴۰۰", Clarify, "", CaseAmbiguousMember, []string{"mamad"}, 400000, 0, nil, nil, false},

	// ---- §8.5 reason extraction ----
	{"T40", "ali", "ممد ۵۰۰ ناهار", Clarify, "", CaseAmbiguousMember, []string{"mamad"}, 500000, 0, nil, nil, false},
	{"T41", "mamad", "به عرفان ۵۰۰ ناهار دیشب دادم", Understood, "", 0, nil, 0, 0,
		[]Line{line("erfan", "mamad", 500000, "ناهار دیشب")}, nil, false},

	// ---- §8.7 settle ----
	{"T42", "ali", "تسویه", Clarify, "", CaseSettleNoMember, nil, 0, 0, nil, nil, false},
	{"T43", "ali", "تسویه کردم", Clarify, "", CaseSettleNoMember, nil, 0, 0, nil, nil, false},
	{"T44", "ali", "عرفان تسویه", Understood, "", 0, nil, 0, 0, nil, []string{"erfan"}, false},
	{"T45", "ali", "ممد و عرفان تسویه", Understood, "", 0, nil, 0, 0, nil,
		[]string{"mamad", "erfan"}, false},
	{"T46", "ali", "همه تسویه", Understood, "", 0, nil, 0, 0, nil, nil, true},

	// ---- §8.8 clarification case 1 ----
	{"T47", "ali", "عرفان ۲۰۰", Clarify, "", CaseAmbiguousMember, []string{"erfan"}, 200000, 0, nil, nil, false},
	{"T48", "ali", "ممد ۵۰۰", Clarify, "", CaseAmbiguousMember, []string{"mamad"}, 500000, 0, nil, nil, false},

	// ---- §8.5 aliases, attached forms, typos ----
	{"T49", "ali", "مد ۲۰۰", Clarify, "", CaseAmbiguousMember, []string{"mamad"}, 200000, 0, nil, nil, false},
	{"T50", "ali", "ممده ۲۰۰", Clarify, "", CaseAmbiguousMember, []string{"mamad"}, 200000, 0, nil, nil, false},
	{"T51", "ali", "عرفانم ۲۰۰", Clarify, "", CaseAmbiguousMember, []string{"erfan"}, 200000, 0, nil, nil, false},
	{"T52", "erfan", "پشمک به من ۲۰۰", Understood, "", 0, nil, 0, 0,
		[]Line{line("ali", "erfan", 200000, "—")}, nil, false},
	{"T53", "ali", "اشک به من ۲۰۰", Understood, "", 0, nil, 0, 0,
		[]Line{line("erfan", "ali", 200000, "—")}, nil, false},
	{"T54", "ali", "محمد به من ۲۰۰", Understood, "", 0, nil, 0, 0,
		[]Line{line("mamad", "ali", 200000, "—")}, nil, false},

	// ---- §8.9 gates ----
	{"T55", "ali", "سلام", Unintelligible, ReasonGreeting, 0, nil, 0, 0, nil, nil, false},
	{"T56", "ali", "مرسی", Unintelligible, ReasonGreeting, 0, nil, 0, 0, nil, nil, false},
	{"T57", "ali", "عرفان پول داد؟", Unintelligible, ReasonQuestion, 0, nil, 0, 0, nil, nil, false},
	{"T58", "ali", "چقدر ممد بدهکاره", Unintelligible, ReasonQuestion, 0, nil, 0, 0, nil, nil, false},
	{"T59", "ali", "نه ممد ۲۰۰", Unintelligible, ReasonNegation, 0, nil, 0, 0, nil, nil, false},
	{"T60", "ali", "ممد نیست", Unintelligible, ReasonNegation, 0, nil, 0, 0, nil, nil, false},
	{"T61", "ali", "حذف کن", Unintelligible, ReasonUnsupported, 0, nil, 0, 0, nil, nil, false},
	{"T62", "ali", "رضا به من ۲۰۰", Unintelligible, ReasonUnknownName, 0, nil, 0, 0, nil, nil, false},
	{"T63", "ali", "ممد", Unintelligible, ReasonMissingAmount, 0, nil, 0, 0, nil, nil, false},
	{"T64", "ali", "دویست و پنجاه", Unintelligible, ReasonMissingPerson, 0, nil, 0, 0, nil, nil, false},
	{"T65", "ali", "علی ۲۰۰", Unintelligible, ReasonSelfDebt, 0, nil, 0, 0, nil, nil, false},
	{"T66", "mamad", "ممد ۲۰۰", Unintelligible, ReasonSelfDebt, 0, nil, 0, 0, nil, nil, false},
	{"T67", "erfan", "من به عرفان ۲۰۰", Unintelligible, ReasonSelfDebt, 0, nil, 0, 0, nil, nil, false},
	{"T68", "ali", "من به خودم ۲۰۰", Unintelligible, ReasonSelfDebt, 0, nil, 0, 0, nil, nil, false},
	{"T69", "stranger", "سلام", Unintelligible, ReasonAccess, 0, nil, 0, 0, nil, nil, false},

	// ---- §8.1 length gates ----
	{"T70", "ali", strings.Repeat("سالممد ", 50), Unintelligible, ReasonTooLong, 0, nil, 0, 0, nil, nil, false},
	{"T71", "ali", "", Unintelligible, ReasonAmbiguous, 0, nil, 0, 0, nil, nil, false},

	// ---- mixed / regression ----
	{"T72", "ali", "ممد ۱۰۰۰", Clarify, "", CaseAmbiguousMember, []string{"mamad"}, 1000000, 0, nil, nil, false},
	{"T73", "ali", "عرفان به ممد ۴۰۰", Unintelligible, ReasonAccess, 0, nil, 0, 0, nil, nil, false},
	{"T74", "erfan", "من به ممد ۴۰۰", Understood, "", 0, nil, 0, 0,
		[]Line{line("erfan", "mamad", 400000, "—")}, nil, false},
	{"T75", "mamad", "ممد به عرفان ۴۰۰", Understood, "", 0, nil, 0, 0,
		[]Line{line("mamad", "erfan", 400000, "—")}, nil, false},
	{"T76", "ali", "ممد ۵۰۰ تومان", Clarify, "", CaseAmbiguousMember, []string{"mamad"}, 500000, 0, nil, nil, false},
	{"T77", "ali", "ممد ۵ تومن", Clarify, "", CaseSmallToman, nil, 0, 5, nil, nil, false},
	{"T78", "ali", "ممد ۱۰ تومن", Clarify, "", CaseAmbiguousMember, []string{"mamad"}, 10000, 0, nil, nil, false},
	{"T79", "ali", "ممد بدهکاره", Unintelligible, ReasonMissingAmount, 0, nil, 0, 0, nil, nil, false},
	{"T80", "ali", "شب ۹۰۰ بین همه", Understood, "", 0, nil, 0, 0,
		[]Line{
			line("erfan", "ali", 300000, "شب"),
			line("mamad", "ali", 300000, "شب"),
		}, nil, false},
}

func sortLines(in []Line) []Line {
	out := append([]Line(nil), in...)
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Debtor != b.Debtor {
			return a.Debtor < b.Debtor
		}
		if a.Creditor != b.Creditor {
			return a.Creditor < b.Creditor
		}
		if a.Amount != b.Amount {
			return a.Amount < b.Amount
		}
		return a.Reason < b.Reason
	})
	return out
}

func linesEqual(a, b []Line) bool {
	if len(a) != len(b) {
		return false
	}
	x, y := sortLines(a), sortLines(b)
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

func fmtLines(in []Line) string {
	parts := make([]string, 0, len(in))
	for _, l := range sortLines(in) {
		parts = append(parts, fmt.Sprintf("%s->%s=%d(%q)", l.Debtor, l.Creditor, l.Amount, l.Reason))
	}
	return "[" + strings.Join(parts, " ") + "]"
}

func TestGoldenCorpus(t *testing.T) {
	m := testMembers()
	for _, row := range goldenCorpus {
		t.Run(row.id, func(t *testing.T) {
			r := Parse(row.text, row.sender, m, Options{})
			if r.Status != row.status {
				t.Fatalf("status = %d, want %d (code=%s hint=%q)",
					r.Status, row.status, r.Code, r.Hint)
			}
			switch row.status {
			case Unintelligible:
				if r.Code != row.code {
					t.Fatalf("code = %q, want %q (hint=%q)", r.Code, row.code, r.Hint)
				}
				if r.Hint == "" {
					t.Fatal("unintelligible result must carry a Persian hint")
				}
			case Clarify:
				if r.Clarify == nil {
					t.Fatal("Clarify result must carry a Clarification")
				}
				if r.Clarify.Case != row.clarCase {
					t.Fatalf("case = %d, want %d (ctx=%q)", r.Clarify.Case, row.clarCase, r.Clarify.Context)
				}
				if row.clarCase == CaseSmallToman && r.Clarify.SmallValue != row.small {
					t.Fatalf("small value = %d, want %d", r.Clarify.SmallValue, row.small)
				}
				if row.clarAmt != 0 && r.Clarify.Amount != row.clarAmt {
					t.Fatalf("amount = %d, want %d", r.Clarify.Amount, row.clarAmt)
				}
				if row.clarKeys != nil {
					got := r.Clarify.Keys(m)
					if strings.Join(got, ",") != strings.Join(row.clarKeys, ",") {
						t.Fatalf("keys = %v, want %v", got, row.clarKeys)
					}
				}
				if len(r.Lines) != 0 {
					t.Fatalf("clarification must not carry lines: %s", fmtLines(r.Lines))
				}
			case Understood:
				if row.settleAll || len(row.settle) > 0 {
					if r.Intent != IntentSettle {
						t.Fatalf("intent = %d, want SETTLE", r.Intent)
					}
					if r.SettleAll != row.settleAll {
						t.Fatalf("settleAll = %v, want %v", r.SettleAll, row.settleAll)
					}
					got := append([]string(nil), r.Settle...)
					sort.Strings(got)
					want := append([]string(nil), row.settle...)
					sort.Strings(want)
					if strings.Join(got, ",") != strings.Join(want, ",") {
						t.Fatalf("settle = %v, want %v", got, want)
					}
				} else {
					if r.Intent != IntentAdd {
						t.Fatalf("intent = %d, want ADD", r.Intent)
					}
					if !linesEqual(r.Lines, row.lines) {
						t.Fatalf("lines = %s\nwant     %s",
							fmtLines(r.Lines), fmtLines(row.lines))
					}
				}
			}
			assertInvariants(t, r, row.sender, m)
		})
	}
}

// assertInvariants re-checks §3.6 (pair scoping), §4.1 (no self-debt, amount
// bounds) and the §8.5 reason cap on every result the corpus produces.
func assertInvariants(t *testing.T, r Result, sender string, m *Members) {
	t.Helper()
	me := m.Index(sender)
	if me < 0 {
		return // non-member senders never produce lines
	}
	meKey := m.Get(me).Key
	opt := Options{}.withDefaults()
	for _, l := range r.Lines {
		if l.Debtor == l.Creditor {
			t.Errorf("self-debt line: %s", fmtLines([]Line{l}))
		}
		if l.Debtor != meKey && l.Creditor != meKey {
			t.Errorf("pair-scope violation: %s (sender %s)", fmtLines([]Line{l}), meKey)
		}
		if l.Amount <= 0 || l.Amount > opt.MaxAmount {
			t.Errorf("amount out of bounds: %d", l.Amount)
		}
		if n := len([]rune(l.Reason)); n > maxReasonLen {
			t.Errorf("reason longer than %d runes: %d", maxReasonLen, n)
		}
	}
}
