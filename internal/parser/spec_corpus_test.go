package parser

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// specKind is the expected outcome class of a §8.11 row.
type specKind int

const (
	skAdd specKind = iota
	skSettle
	skClarify
	skUnint
)

// specRow is one row of the §8.11 golden corpus, verbatim.
//
// Convention for Line.Reason in lines: the spec gives a reason in parentheses
// for some rows only. A non-empty Reason is asserted exactly («—» included);
// an empty Reason means the spec states none, so it is not asserted.
type specRow struct {
	id     string
	sender string // defaults to "ali"
	text   string
	kind   specKind

	lines     []Line // skAdd
	note      string // skAdd: substring that must appear in Result.Notes
	settle    []string
	settleAll bool

	cl      ClarificationCase // skClarify
	clKeys  []string
	clAmt   int64
	clSmall int64
	clReas  string        // expected Clarification.Reason ("" = not asserted)
	clDir   ClarDirection // expected Clarification.Direction (CaseSmallToman)

	code ReasonCode // skUnint
	hint string     // skUnint: exact hint when the spec fixes the wording

	// fixedNames marks a row whose misspelled name IS the test (T59): the
	// variant generator must not re-spell or re-map its names.
	fixedNames bool

	// strictReason compares reasons byte for byte (the verbatim corpus keeps
	// the sender's own spelling); generated variants fold digit scripts,
	// Arabic letters and ZWNJ because they re-spell the whole message.
	strictReason bool
}

func (r specRow) who() string {
	if r.sender == "" {
		return "ali"
	}
	return r.sender
}

func L(debtor, creditor string, amt int64, reason string) Line {
	return Line{Debtor: debtor, Creditor: creditor, Amount: amt, Reason: reason}
}

func add(id, sender, text string, lines ...Line) specRow {
	return specRow{id: id, sender: sender, text: text, kind: skAdd, lines: lines}
}

func unint(id, sender, text string, code ReasonCode, hint string) specRow {
	return specRow{id: id, sender: sender, text: text, kind: skUnint, code: code, hint: hint}
}

func settleRow(id, text string, all bool, keys ...string) specRow {
	return specRow{id: id, text: text, kind: skSettle, settle: keys, settleAll: all}
}

func clar(id, text string, c ClarificationCase, keys []string, amt, small int64, reason string) specRow {
	return specRow{id: id, text: text, kind: skClarify, cl: c, clKeys: keys,
		clAmt: amt, clSmall: small, clReas: reason}
}

// The §8.9 hint texts the spec fixes verbatim.
const (
	specHintQuestion = "برای دیدن حساب‌ها از منو استفاده کن"
	specHintAccess   = "فقط حساب‌هایی که خودت توشون هستی رو میتونی ثبت کنی"
	specHintTooLong  = "پیام خیلی طولانیه؛ کوتاه‌تر بنویس (هر حساب یک جمله)"
)

// tooLongText is T67: a well-formed sentence padded far past the length gate
// (220 characters / 45 tokens; was 150 / 25 before free-form reasons).
var tooLongText = "عرفان به من ۲۰۰ بستنی " + strings.Repeat("خیلی خوشمزه بود ", 16)

// specCorpus is §8.11 T1..T80. The inputs are the spec's strings; the two
// rows the spec only describes (T61 ZWNJ, T62 Arabic letters, T67 length) are
// built exactly as described.
var specCorpus = []specRow{
	add("T1", "", "عرفان به من ۲۰۰ بستنی", L("erfan", "ali", 200000, "بستنی")),
	add("T2", "", "به من ممد ۲۵۰ قهوه عرفان ۱۰۰ چای به من",
		L("mamad", "ali", 250000, "قهوه"), L("erfan", "ali", 100000, "چای")),
	add("T3", "", "۷۴۰ کشیدم برای بنزین بین ممد و عرفان",
		L("mamad", "ali", 246667, "بنزین"), L("erfan", "ali", 246667, "بنزین")),
	add("T4", "mamad", "۷۴۰ کشیدم برای بنزین بین علی و عرفان تقسیم کن",
		L("ali", "mamad", 246667, "بنزین"), L("erfan", "mamad", 246667, "بنزین")),
	add("T5", "", "۷۰۰ ممد و عرفان",
		L("mamad", "ali", 233334, "—"), L("erfan", "ali", 233334, "—")),
	add("T6", "", "۷۰۰ شام ممد و عرفان بدون من",
		L("mamad", "ali", 350000, "شام"), L("erfan", "ali", 350000, "شام")),
	add("T7", "", "۷۰۰ شام فقط ممد", L("mamad", "ali", 700000, "شام")),
	add("T8", "", "۶۰۰ پیتزا سه نفری",
		L("mamad", "ali", 200000, "پیتزا"), L("erfan", "ali", 200000, "پیتزا")),
	add("T9", "", "۹۰۰ بین همه",
		L("mamad", "ali", 300000, ""), L("erfan", "ali", 300000, "")),
	add("T10", "", "۳۰۰ برای شام بین من و ممد", L("mamad", "ali", 150000, "شام")),
	add("T11", "erfan", "۷۰۰ ممد و عرفان", L("mamad", "erfan", 350000, "")),
	add("T12", "", "۷۰۰ علی و ممد و عرفان",
		L("mamad", "ali", 233334, ""), L("erfan", "ali", 233334, "")),
	add("T13", "", "من به عرفان ۱۵۰ بدهکارم بابت سیگار", L("ali", "erfan", 150000, "سیگار")),
	add("T14", "", "عرفان برام ۸۰ قهوه گرفت", L("ali", "erfan", 80000, "قهوه")),
	add("T15", "", "برای ممد ۵۰ نون گرفتم", L("mamad", "ali", 50000, "نون")),
	add("T16", "", "از اشک ۳۰۰ طلب دارم", L("erfan", "ali", 300000, "")),
	add("T17", "erfan", "پشمک به من ۱۰۰", L("ali", "erfan", 100000, "")),
	add("T18", "mamad", "میگر ۲۰۰ بهم بدهکاره", L("ali", "mamad", 200000, "")),
	add("T19", "", "پمد ۱۲۰ اسنپ به من", L("mamad", "ali", 120000, "اسنپ")),
	clar("T20", "محمد ۱.۵ میلیون اجاره", CaseAmbiguousMember, []string{"mamad"}, 1500000, 0, "اجاره"),
	clar("T21", "ممد ۱۰۰ بستنی", CaseAmbiguousMember, []string{"mamad"}, 100000, 0, "بستنی"),
	add("T22", "", "۲ میلیون و ۳۰۰ تقسیم سه نفره بنزین",
		L("mamad", "ali", 766667, ""), L("erfan", "ali", 766667, "")),
	add("T23", "", "دویست و پنجاه ممد به من قهوه", L("mamad", "ali", 250000, "قهوه")),
	add("T24", "", "۲۵۰ هزار تومن عرفان به من", L("erfan", "ali", 250000, "")),
	add("T25", "", "۲۵۰۰۰۰ تومان عرفان به من", L("erfan", "ali", 250000, "")),
	add("T26", "", "۵۰k ممد به من", L("mamad", "ali", 50000, "")),
	add("T27", "", "٢٥٠ عرفان به من", L("erfan", "ali", 250000, "")),
	add("T28", "", "۱۵۰۰ عرفان به من هتل", L("erfan", "ali", 1500000, "هتل")),
	{id: "T29", text: "یه تومن ممد به من", kind: skClarify, cl: CaseSmallToman,
		clKeys: []string{"mamad"}, clSmall: 1, clDir: ClarDirTheyOweMe},
	add("T30", "", "۲ تا پیتزا ۴۰۰ ممد و عرفان",
		L("mamad", "ali", 133334, "۲ تا پیتزا"), L("erfan", "ali", 133334, "۲ تا پیتزا")),
	add("T31", "", "عرفان ۲۰۰ ممد ۳۰۰ به من",
		L("erfan", "ali", 200000, ""), L("mamad", "ali", 300000, "")),
	add("T32", "", "ممد ۲۰۰ و عرفان ۳۰۰ به من بدهکارن",
		L("erfan", "ali", 300000, ""), L("mamad", "ali", 200000, "")),
	add("T33", "", "ممد به من ۲۰۰ و من به عرفان ۱۰۰",
		L("mamad", "ali", 200000, ""), L("ali", "erfan", 100000, "")),
	add("T34", "", "ممد و عرفان هرکدوم ۱۰۰ به من",
		L("mamad", "ali", 100000, ""), L("erfan", "ali", 100000, "")),
	clar("T35", "ممد و عرفان ۲۰۰ به من", CaseSplitAmongList, []string{"mamad", "erfan"}, 200000, 0, ""),
	unint("T36", "", "عرفان به ممد ۲۰۰", ReasonAccess, specHintAccess),
	{id: "T37", text: "عرفان ۹۰۰ شام حساب کرد سه نفری", kind: skAdd,
		lines: []Line{L("ali", "erfan", 300000, "شام")}, note: "ممد"},
	add("T38", "", "۳۰۰ شام نفری ۱۰۰ ممد و عرفان",
		L("mamad", "ali", 100000, "شام"), L("erfan", "ali", 100000, "شام")),
	unint("T39", "", "۵۰۰ شام نفری ۱۰۰ ممد و عرفان", ReasonTotalMismatch, ""),
	add("T40", "", "نصف ۴۰۰ رو ممد بده", L("mamad", "ali", 200000, "")),
	add("T41", "", "۲۰۰ به ممد دادم", L("mamad", "ali", 200000, "")),
	add("T42", "", "۵۰۰ هزار تومن به ممد قرض دادم", L("mamad", "ali", 500000, "")),
	add("T43", "", "۲۰۰ از ممد گرفتم", L("ali", "mamad", 200000, "")),
	add("T44", "", "از ممد ۲۰۰ قرض گرفتم", L("ali", "mamad", 200000, "")),
	add("T45", "", "ممد ۲۰۰ بهم داد", L("ali", "mamad", 200000, "")),
	settleRow("T46", "با ممد تسویه کردم", false, "mamad"),
	settleRow("T47", "ممد تسویه کرد", false, "mamad"),
	settleRow("T48", "حسابم با اشک صاف شد", false, "erfan"),
	settleRow("T49", "با همه تسویه کردم", true),
	settleRow("T50", "پول ممد رو کارت به کارت کردم", false, "mamad"),
	clar("T51", "تسویه", CaseSettleNoMember, nil, 0, 0, ""),
	unint("T52", "", "سارا به من ۲۰۰", ReasonUnknownName, "این اسم رو نمیشناسم: سارا"),
	unint("T53", "", "چقدر به ممد بدهکارم؟", ReasonQuestion, specHintQuestion),
	unint("T54", "", "سلام", ReasonGreeting, ""),
	unint("T55", "", "ممد به من بدهکار نیست", ReasonNegation, ""),
	unint("T56", "", "عرفان به من", ReasonMissingAmount, ""),
	unint("T57", "", "۲۰۰", ReasonMissingPerson, ""),
	unint("T58", "", "عرفان به من ۲۰۰ ۳۰۰", ReasonMultipleAmounts, ""),
	{id: "T59", text: "عرفن به من ۲۰۰", kind: skAdd, fixedNames: true,
		lines: []Line{L("erfan", "ali", 200000, "")}},
	add("T60", "", "عرفان بمن ۲۰۰", L("erfan", "ali", 200000, "")),
	add("T61", "", "عرفان‌ به‌ من ۲۰۰", L("erfan", "ali", 200000, "")),
	// T62: Arabic yeh/kaf elsewhere in the text. The reason keeps the sender's
	// own (Arabic) spelling per §8.5.
	add("T62", "", "عرفان به من ۲۰۰ كيك", L("erfan", "ali", 200000, "كيك")),
	unint("T63", "", "علی به من ۲۰۰", ReasonSelfDebt, ""),
	unint("T64", "", "عرفان به من ۰", ReasonInvalidAmount, ""),
	unint("T65", "", "عرفان به من ۹۹۹۹۹۹۹۹۹۹۹", ReasonExceedsMax, ""),
	unint("T66", "", "عرفان به من -۲۰۰", ReasonNegative, ""),
	unint("T67", "", tooLongText, ReasonTooLong, specHintTooLong),
	add("T68", "", "ممد به من دویست و پنجاه و سه هزار", L("mamad", "ali", 253000, "")),
	add("T69", "", "۱/۵ میلیون عرفان به من", L("erfan", "ali", 1500000, "")),
	add("T70", "", "ممد ۲۰۰ هزار ریال به من", L("mamad", "ali", 20000, "")),
	add("T71", "", "عرفان به من ۲۰۰ 🍦!!", L("erfan", "ali", 200000, "—")),
	add("T72", "", "ممدو عرفان ۶۰۰",
		L("mamad", "ali", 200000, ""), L("erfan", "ali", 200000, "")),
	add("T73", "", "ممد ۲۰۰ قهوه ممد ۱۰۰ چای به من",
		L("mamad", "ali", 200000, "قهوه"), L("mamad", "ali", 100000, "چای")),
	unint("T74", "", "۱۲۰ و ۵۰۰ عرفان به من", ReasonMultipleAmounts, ""),
	add("T75", "", "عرفان ۲۰۰ داد بهم", L("ali", "erfan", 200000, "")),
	unint("T76", "", "مرد به من ۲۰۰", ReasonUnknownName, "این اسم رو نمیشناسم: مرد"),
	add("T77", "", "دو و نیم میلیون اجاره بین همه",
		L("mamad", "ali", 833334, "اجاره"), L("erfan", "ali", 833334, "اجاره")),
	add("T78", "", "۷۰۰ شام ممد و عرفان من نبودم",
		L("mamad", "ali", 350000, "شام"), L("erfan", "ali", 350000, "شام")),
	add("T79", "", "۴۰۰ اسنپ دو نفری با ممد", L("mamad", "ali", 200000, "اسنپ")),
	unint("T80", "", "حذف کن آخری رو", ReasonUnsupported, ""),
}

// cmpLines compares result lines against expectations as multisets. An
// expected line with an empty Reason matches any reason.
func cmpLines(got, want []Line, strict bool) bool {
	if len(got) != len(want) {
		return false
	}
	used := make([]bool, len(got))
	for _, w := range want {
		found := false
		for i, g := range got {
			if used[i] || g.Debtor != w.Debtor || g.Creditor != w.Creditor || g.Amount != w.Amount {
				continue
			}
			if w.Reason != "" {
				if strict && g.Reason != w.Reason {
					continue
				}
				if !strict && !sameReason(g.Reason, w.Reason) {
					continue
				}
			}
			used[i] = true
			found = true
			break
		}
		if !found {
			return false
		}
	}
	return true
}

// sameReason compares a parsed reason with an expectation across spelling
// variants. A variant that adds ZWNJ after every word can push a long reason
// over the cap, so a reason cut with «…» matches when it is a prefix of the
// expectation.
func sameReason(got, want string) bool {
	g, w := foldReason(got), foldReason(want)
	if g == w {
		return true
	}
	if strings.HasSuffix(got, "…") && !strings.HasSuffix(want, "…") {
		return strings.HasPrefix(w, strings.TrimSuffix(g, "…"))
	}
	return false
}

// foldReason canonicalises letters, digits, ZWNJ and spacing so that a reason
// can be compared across spelling variants of the same message. A ZWNJ is a
// word boundary as often as a space is (the variant generator swaps one for
// the other), so both fold to a single space.
func foldReason(s string) string {
	s = foldDigits(s)
	s = strings.NewReplacer("ي", "ی", "ى", "ی", "ك", "ک", "‌", " ").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

// checkSpecRow asserts one row's expectations against a Result; it is shared
// by the verbatim corpus and by the generated variants (which pass a mapped
// copy of the row).
func checkSpecRow(t *testing.T, row specRow, r Result, m *Members) {
	t.Helper()
	switch row.kind {
	case skAdd:
		if r.Status != Understood || r.Intent != IntentAdd {
			t.Fatalf("got %s, want ADD %s", describe(r, m), fmtLines(row.lines))
		}
		if !cmpLines(r.Lines, row.lines, row.strictReason) {
			t.Fatalf("lines = %s\nwant    %s", fmtLines(r.Lines), fmtLines(row.lines))
		}
		if row.note != "" {
			ok := false
			for _, n := range r.Notes {
				if strings.Contains(n, row.note) {
					ok = true
				}
			}
			if !ok {
				t.Fatalf("notes %q lack %q", r.Notes, row.note)
			}
		}
		checkGroups(t, r)
	case skSettle:
		if r.Status != Understood || r.Intent != IntentSettle {
			t.Fatalf("got %s, want SETTLE", describe(r, m))
		}
		if r.SettleAll != row.settleAll {
			t.Fatalf("settleAll = %v, want %v", r.SettleAll, row.settleAll)
		}
		got := append([]string(nil), r.Settle...)
		want := append([]string(nil), row.settle...)
		sort.Strings(got)
		sort.Strings(want)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("settle = %v, want %v", got, want)
		}
		if len(r.Lines) != 0 {
			t.Fatalf("settle must not carry lines: %s", fmtLines(r.Lines))
		}
	case skClarify:
		if r.Status != Clarify || r.Clarify == nil {
			t.Fatalf("got %s, want CLARIFY case %d", describe(r, m), row.cl)
		}
		c := r.Clarify
		if c.Case != row.cl {
			t.Fatalf("case = %d, want %d", c.Case, row.cl)
		}
		if row.clAmt != 0 && c.Amount != row.clAmt {
			t.Fatalf("amount = %d, want %d", c.Amount, row.clAmt)
		}
		if row.cl == CaseSmallToman && c.SmallValue != row.clSmall {
			t.Fatalf("small value = %d, want %d", c.SmallValue, row.clSmall)
		}
		if row.clKeys != nil {
			got := append([]string(nil), c.Keys(m)...)
			want := append([]string(nil), row.clKeys...)
			sort.Strings(got)
			sort.Strings(want)
			if strings.Join(got, ",") != strings.Join(want, ",") {
				t.Fatalf("keys = %v, want %v", got, want)
			}
		}
		if row.cl == CaseSmallToman && c.Direction != row.clDir {
			t.Fatalf("direction = %d, want %d", c.Direction, row.clDir)
		}
		if row.clReas != "" && foldReason(c.Reason) != foldReason(row.clReas) {
			t.Fatalf("clarification reason = %q, want %q", c.Reason, row.clReas)
		}
		if len(r.Lines) != 0 {
			t.Fatalf("clarification must not carry lines: %s", fmtLines(r.Lines))
		}
		switch row.cl {
		case CaseAmbiguousMember:
			if len(c.Options) != 3 {
				t.Fatalf("case 1 needs 3 options, got %q", c.Options)
			}
		case CaseSplitAmongList, CaseSmallToman:
			if len(c.Options) != 2 {
				t.Fatalf("case %d needs 2 options, got %q", row.cl, c.Options)
			}
		}
	case skUnint:
		if r.Status != Unintelligible {
			t.Fatalf("got %s, want unintelligible(%s)", describe(r, m), row.code)
		}
		if r.Code != row.code {
			t.Fatalf("code = %q, want %q (hint %q)", r.Code, row.code, r.Hint)
		}
		checkHint(t, r.Hint)
		if row.hint != "" && r.Hint != row.hint {
			t.Fatalf("hint = %q, want %q", r.Hint, row.hint)
		}
		if len(r.Lines) != 0 {
			t.Fatalf("unintelligible must not carry lines")
		}
	}
}

// checkHint enforces the §8.9 shape: one short specific line; the bot adds
// the «🤔 متوجه نشدم» header and the example itself.
func checkHint(t *testing.T, h string) {
	t.Helper()
	if strings.TrimSpace(h) == "" {
		t.Fatal("unintelligible result needs a hint")
	}
	if strings.Contains(h, "\n") || strings.Contains(h, "🤔") || strings.HasPrefix(h, "متوجه نشدم") ||
		strings.Contains(h, "مثلاً") {
		t.Fatalf("hint must be a bare specific line (no header/example): %q", h)
	}
	if n := len([]rune(h)); n > 90 {
		t.Fatalf("hint too long (%d runes): %q", n, h)
	}
}

// checkGroups verifies the confirmation-card grouping is coherent: every
// group's LineIdx is in range and every line belongs to exactly one group.
func checkGroups(t *testing.T, r Result) {
	t.Helper()
	count := make([]int, len(r.Lines))
	for _, g := range r.Groups {
		for _, i := range g.LineIdx {
			if i < 0 || i >= len(r.Lines) {
				t.Fatalf("group LineIdx %d out of range (%d lines)", i, len(r.Lines))
			}
			count[i]++
		}
	}
	for i, c := range count {
		if c != 1 {
			t.Fatalf("line %d belongs to %d groups (want 1): %+v", i, c, r.Groups)
		}
	}
}

// TestPhraseCorpus runs the §8.2/§8.3/§8.7 phrase forms verbatim.
func TestPhraseCorpus(t *testing.T) {
	m := testMembers()
	for _, row := range phraseCorpus {
		row.strictReason = true
		t.Run(row.id, func(t *testing.T) {
			r := Parse(row.text, row.who(), m, Options{})
			defer func() {
				if t.Failed() {
					t.Logf("text %q sender %s", row.text, row.who())
				}
			}()
			checkSpecRow(t, row, r, m)
			assertInvariants(t, r, row.who(), m)
		})
	}
}

func TestSpecCorpusHasAll80Rows(t *testing.T) {
	if len(specCorpus) != 80 {
		t.Fatalf("spec corpus has %d rows, want 80", len(specCorpus))
	}
	for i, row := range specCorpus {
		if want := fmt.Sprintf("T%d", i+1); row.id != want {
			t.Fatalf("row %d is %s, want %s", i, row.id, want)
		}
	}
	if n := len([]rune(tooLongText)); n <= maxChars {
		t.Fatalf("T67 text is %d runes, must exceed %d", n, maxChars)
	}
	if n := len(tokenize(tooLongText)); n <= maxTokens {
		t.Fatalf("T67 text is %d tokens, must exceed %d", n, maxTokens)
	}
}

// TestSpecCorpus is the §8.11 golden corpus: it must pass 100%.
func TestSpecCorpus(t *testing.T) {
	m := testMembers()
	for _, row := range specCorpus {
		row.strictReason = true
		t.Run(row.id, func(t *testing.T) {
			r := Parse(row.text, row.who(), m, Options{})
			checkSpecRow(t, row, r, m)
			assertInvariants(t, r, row.who(), m)
		})
	}
}
