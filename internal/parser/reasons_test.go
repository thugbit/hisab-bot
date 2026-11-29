package parser

import (
	"strings"
	"testing"
)

// reasonRows covers free-form reasons: a whole sentence after a complete
// segment, with or without an introducer (see reasons.go). Reasons are
// asserted byte for byte (the sender's own spelling) in TestReasonRows and
// folded in the generated variants.
//
// A row whose reason contains a member name is marked fixedNames: the variant
// generator re-spells names, which would rewrite the reason too.
var reasonRows = func() []specRow {
	const userReason = "اون شبی که رفتیم اسکالا پیستال رو گرفتیم و بعدش خوابیدیم"
	var rows []specRow
	addRow := func(r specRow) { rows = append(rows, r) }
	fixed := func(r specRow) specRow { r.fixedNames = true; return r }

	// ---- the user's sentence, every introducer ----
	for i, intro := range []string{"بخاطر", "به خاطر", "بابت", "چون", "که", "برای", "واسه"} {
		addRow(add("RS"+string(rune('1'+i)), "",
			"ممد و عرفان هرکدوم ۲۴۰ به من "+intro+" "+userReason,
			L("mamad", "ali", 240000, userReason), L("erfan", "ali", 240000, userReason)))
	}
	// kasra on the introducer and a ZWNJ inside «به‌خاطر»
	addRow(add("RS8", "", "ممد و عرفان هرکدوم ۲۴۰ به من بخاطرِ "+userReason,
		L("mamad", "ali", 240000, userReason), L("erfan", "ali", 240000, userReason)))
	addRow(add("RS9", "", "ممد و عرفان هرکدوم ۲۴۰ به من به‌خاطر "+userReason,
		L("mamad", "ali", 240000, userReason), L("erfan", "ali", 240000, userReason)))

	// ---- other senders, other digit scripts ----
	addRow(add("RS10", "erfan", "علی و ممد هرکدوم ۲۴۰ به من بخاطر "+userReason,
		L("ali", "erfan", 240000, userReason), L("mamad", "erfan", 240000, userReason)))
	addRow(add("RS11", "mamad", "علی و عرفان هرکدوم ۲۴۰ بهم بخاطر "+userReason,
		L("ali", "mamad", 240000, userReason), L("erfan", "mamad", 240000, userReason)))
	addRow(add("RS12", "", "ممد و عرفان هرکدوم ٢٤٠ به من بخاطر "+userReason,
		L("mamad", "ali", 240000, userReason), L("erfan", "ali", 240000, userReason)))
	addRow(add("RS13", "", "ممد و عرفان هرکدوم 240 به من بخاطر "+userReason,
		L("mamad", "ali", 240000, userReason), L("erfan", "ali", 240000, userReason)))
	// the reason keeps the sender's own spelling: Arabic letters, ZWNJ
	addRow(add("RS14", "", "عرفان به من ۲۰۰ بخاطر شامي كه رفتيم",
		L("erfan", "ali", 200000, "شامي كه رفتيم")))
	addRow(add("RS15", "", "عرفان به من ۲۰۰ بابت اینکه می‌رفتیم کافه‌ی سر کوچه",
		L("erfan", "ali", 200000, "اینکه می‌رفتیم کافه‌ی سر کوچه")))

	// ---- member names inside the reason are only text ----
	addRow(fixed(add("RS16", "", "عرفان به من ۲۰۰ بابت شامی که با ممد رفتیم",
		L("erfan", "ali", 200000, "شامی که با ممد رفتیم"))))
	addRow(fixed(add("RS17", "mamad", "عرفان به من ۲۰۰ بابت شامی که علی و عرفان حساب کردن",
		L("erfan", "mamad", 200000, "شامی که علی و عرفان حساب کردن"))))
	addRow(fixed(add("RS18", "", "ممد به من ۲۰۰ بخاطر اینکه من و عرفان و ممد دیر رسیدیم",
		L("mamad", "ali", 200000, "اینکه من و عرفان و ممد دیر رسیدیم"))))

	// ---- negation / question / command words inside an opaque reason ----
	addRow(add("RS19", "", "عرفان به من ۲۰۰ بابت شامی که نخوردیم",
		L("erfan", "ali", 200000, "شامی که نخوردیم")))
	addRow(add("RS20", "", "عرفان به من ۲۰۰ بابت اینکه کی اومد",
		L("erfan", "ali", 200000, "اینکه کی اومد")))
	addRow(add("RS21", "", "عرفان به من ۲۰۰ بابت شامی که نیومد و پولشو ندادم",
		L("erfan", "ali", 200000, "شامی که نیومد و پولشو ندادم")))
	addRow(add("RS22", "", "عرفان به من ۲۰۰ بخاطر اینکه چقدر گرون شد",
		L("erfan", "ali", 200000, "اینکه چقدر گرون شد")))
	addRow(add("RS23", "", "عرفان به من ۲۰۰ بابت چیزی که پاک کردی",
		L("erfan", "ali", 200000, "چیزی که پاک کردی")))

	// ---- verbs, connectors, quantity words, numbers inside the reason ----
	addRow(add("RS24", "", "ممد ۲۰۰ به من بابت پولی که ازش گرفتم",
		L("mamad", "ali", 200000, "پولی که ازش گرفتم")))
	addRow(add("RS25", "", "ممد به من ۲۰۰ بابت اینکه یه شام خوردیم و بعدش رفتیم سینما",
		L("mamad", "ali", 200000, "اینکه یه شام خوردیم و بعدش رفتیم سینما")))
	addRow(add("RS26", "", "عرفان به من ۲۰۰ بابت ۳ شب هتل",
		L("erfan", "ali", 200000, "۳ شب هتل")))
	addRow(add("RS27", "", "ممد به من ۲۰۰ بابت اینکه همه با هم رفتیم و من نبودم",
		L("mamad", "ali", 200000, "اینکه همه با هم رفتیم و من نبودم")))

	// ---- the direction can be any of §8.2 ----
	addRow(fixed(add("RS28", "", "من به عرفان ۱۵۰ بدهکارم بخاطر شامی که عرفان حساب کرد و منو رسوند",
		L("ali", "erfan", 150000, "شامی که عرفان حساب کرد و منو رسوند"))))
	addRow(add("RS29", "", "۲۰۰ به ممد دادم بابت شامی که گرفتم و خوردیم",
		L("mamad", "ali", 200000, "شامی که گرفتم و خوردیم")))
	addRow(add("RS30", "", "از ممد ۲۰۰ گرفتم بابت اینکه شام رو حساب کرد و منو رسوند",
		L("ali", "mamad", 200000, "اینکه شام رو حساب کرد و منو رسوند")))
	addRow(fixed(add("RS31", "", "۹۰۰ بین همه بخاطر اجاره‌ی ماه پیش و برق که ممد پرداخت",
		L("mamad", "ali", 300000, "اجاره‌ی ماه پیش و برق که ممد پرداخت"),
		L("erfan", "ali", 300000, "اجاره‌ی ماه پیش و برق که ممد پرداخت"))))

	// ---- trailing free text without an introducer ----
	addRow(add("RS32", "", "ممد ۲۰۰ به من شام دیشب که رفتیم بیرون",
		L("mamad", "ali", 200000, "شام دیشب که رفتیم بیرون")))
	addRow(fixed(add("RS33", "", "ممد ۲۰۰ به من شام دیشب که با عرفان رفتیم و ۳ شب موندیم",
		L("mamad", "ali", 200000, "شام دیشب که با عرفان رفتیم و ۳ شب موندیم"))))
	addRow(fixed(add("RS34", "", "ممد ۲۰۰ به من شام بین همه رفتیم",
		L("mamad", "ali", 200000, "شام بین همه رفتیم"))))
	addRow(add("RS35", "", "ممد ۲۰۰ به من شام و بعدش پول بنزین رو دادم",
		L("mamad", "ali", 200000, "شام و بعدش پول بنزین رو")))
	// pre-amount words and the clause are both kept
	addRow(add("RS36", "", "عرفان ۲۰۰ بستنی به من بابت دیشب",
		L("erfan", "ali", 200000, "بستنی دیشب")))

	// ---- a reason clause followed by a second segment ----
	addRow(add("RS37", "", "عرفان ۲۰۰ بابت شام که رفتیم و ممد ۱۰۰ چای به من",
		L("erfan", "ali", 200000, "شام که رفتیم"), L("mamad", "ali", 100000, "چای")))
	addRow(fixed(add("RS38", "", "عرفان به من ۲۰۰ بابت شام که با ممد رفتیم و ممد به من ۱۰۰ بابت چای که نخوردیم",
		L("erfan", "ali", 200000, "شام که با ممد رفتیم"), L("mamad", "ali", 100000, "چای که نخوردیم")))) // second clause keeps its own «به من»
	addRow(add("RS39", "", "ممد به من ۲۰۰ و من به عرفان ۱۰۰ بخاطر اینکه دیشب خوردیم و رفتیم",
		L("mamad", "ali", 200000, ""), L("ali", "erfan", 100000, "اینکه دیشب خوردیم و رفتیم")))
	addRow(add("RS40", "", "ممد ۲۰۰ و عرفان ۳۰۰ به من بابت شام",
		L("mamad", "ali", 200000, ""), L("erfan", "ali", 300000, "شام")))

	// ---- the segment is NOT complete before the introducer: today's reading ----
	addRow(add("RS41", "", "۳۰۰ بخاطر شام بین من و ممد", L("mamad", "ali", 150000, "شام")))
	addRow(add("RS42", "", "۷۴۰ کشیدم بابت بنزین بین ممد و عرفان",
		L("mamad", "ali", 246667, "بنزین"), L("erfan", "ali", 246667, "بنزین")))
	addRow(add("RS43", "", "عرفان برام ۸۰ قهوه گرفت بخاطر دیشب", L("ali", "erfan", 80000, "قهوه دیشب")))
	// split/exclusion words inside a clause of a split-derived segment stay structure
	addRow(add("RS44", "", "۷۰۰ ممد و عرفان بابت شام بدون من",
		L("mamad", "ali", 350000, "شام"), L("erfan", "ali", 350000, "شام")))
	addRow(add("RS45", "", "۷۰۰ ممد و عرفان برای شام بین من و ممد",
		L("mamad", "ali", 233334, ""), L("erfan", "ali", 233334, "")))

	// ---- clarifications keep the reason ----
	addRow(clar("RS46", "ممد و عرفان ۲۰۰ به من بابت شام که رفتیم", CaseSplitAmongList,
		[]string{"mamad", "erfan"}, 200000, 0, "شام که رفتیم"))
	addRow(clar("RS47", "ممد ۱۰۰ بخاطر شام", CaseAmbiguousMember, []string{"mamad"}, 100000, 0, "شام"))
	addRow(clar("RS48", "ممد ۱۰۰ بخاطر اون شبی که رفتیم و گرفتیم", CaseAmbiguousMember,
		[]string{"mamad"}, 100000, 0, "اون شبی که رفتیم و گرفتیم"))
	rs49 := clar("RS49", "ممد ۲ تومن به من بابت شام که رفتیم", CaseSmallToman,
		[]string{"mamad"}, 0, 2, "شام که رفتیم")
	rs49.clDir = ClarDirTheyOweMe
	addRow(rs49)

	// ---- long reasons are cut at a word boundary, with «…» ----
	addRow(add("RS50", "", "عرفان به من ۲۰۰ بابت شامی که دیشب رفتیم و بعدش رفتیم سینما و بعد از اون رفتیم پارک و آخرش برگشتیم خونه و خوابیدیم",
		L("erfan", "ali", 200000, "شامی که دیشب رفتیم و بعدش رفتیم سینما و بعد از اون رفتیم…")))
	// exactly at the cap: kept whole (60 runes)
	addRow(add("RS51", "", "عرفان به من ۲۰۰ بابت شام دیشب که رفتیم بیرون و بعدش رفتیم خونه و خوابیدیم اونجاها",
		L("erfan", "ali", 200000, "شام دیشب که رفتیم بیرون و بعدش رفتیم خونه و خوابیدیم اونجاها")))
	// one rune over: the last word goes, «…» takes its place
	addRow(add("RS52", "", "عرفان به من ۲۰۰ بابت شام دیشب که رفتیم بیرون و بعدش رفتیم خونه و خوابیدیم اونجاهای",
		L("erfan", "ali", 200000, "شام دیشب که رفتیم بیرون و بعدش رفتیم خونه و خوابیدیم…")))

	// ---- the gates still hold outside an opaque reason ----
	addRow(unint("RS53", "", "ممد ۲۰۰ به من بدهکار نیست", ReasonNegation, ""))
	addRow(unint("RS54", "", "ممد به من ۲۰۰ بدهکار نیست بابت شام", ReasonNegation, ""))
	addRow(unint("RS55", "", "ممد ۲۰۰ به من بدهکار نیست بخاطر شامی که رفتیم", ReasonNegation, ""))
	addRow(unint("RS56", "", "ممد به من ۲۰۰ بابت شام؟", ReasonQuestion, specHintQuestion))
	addRow(unint("RS57", "", "عرفان به من ۲۰۰ بابت اینکه کی اومد؟", ReasonQuestion, specHintQuestion))
	addRow(unint("RS58", "", "چقدر به ممد بدهکارم بابت شام", ReasonQuestion, specHintQuestion))
	addRow(unint("RS59", "", "ممد ۲۰۰ به من شام که نیومد و رفتیم", ReasonNegation, ""))
	addRow(unint("RS60", "", "ممد ۲۰۰ به من شام و ناهار که کی میاد", ReasonQuestion, specHintQuestion))
	addRow(unint("RS61", "", "ممد ۲۰۰ به من شام؟ بابت دیشب", ReasonQuestion, specHintQuestion))
	addRow(unint("RS62", "", "عرفان به من ۲۰۰ بابت شام ۳۰۰", ReasonMultipleAmounts, ""))
	addRow(unint("RS63", "", "ممد ۲۰۰ به من بخاطر شام سارا ۱۰۰", ReasonMultipleAmounts, ""))
	addRow(unint("RS64", "", "سارا به من ۲۰۰ بابت شام", ReasonUnknownName, "این اسم رو نمیشناسم: سارا"))
	addRow(unint("RS65", "", "علی به من ۲۰۰ بابت شام", ReasonSelfDebt, ""))
	addRow(unint("RS66", "", "عرفان به ممد ۲۰۰ بابت شام که رفتیم", ReasonAccess, specHintAccess))
	addRow(unint("RS67", "", "عرفان به من بابت شام که رفتیم", ReasonMissingAmount, ""))
	return rows
}()

// reasonBases feeds the reason rows into the generated variants. The cap rows
// are left out: their expectation is an exact rune count, and the generator's
// ZWNJ and spacing rewrites change the length of the reason on purpose.
func reasonBases() []specBase {
	var out []specBase
	for _, r := range reasonRows {
		if r.id == "RS50" || r.id == "RS51" || r.id == "RS52" {
			continue
		}
		out = append(out, specBase{id: r.id, text: r.text, row: r})
	}
	return out
}

// TestReasonRows runs every reason row verbatim.
func TestReasonRows(t *testing.T) {
	if len(reasonRows) < 25 {
		t.Fatalf("only %d reason rows, need >= 25", len(reasonRows))
	}
	m := testMembers()
	for _, row := range reasonRows {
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

// TestReasonExactCap pins the cap rules: a reason of exactly 60 runes is kept
// whole, a longer one is cut at the last word boundary that leaves room for
// «…», and one unbroken word is cut hard.
func TestReasonExactCap(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"شام", "شام"},
		{strings.Repeat("ا", 60), strings.Repeat("ا", 60)},
		{strings.Repeat("ا", 61), strings.Repeat("ا", 59) + "…"},
		{strings.Repeat("ا", 300), strings.Repeat("ا", 59) + "…"},
		// the space sits at rune 59: the cut keeps all 59 runes before it
		{strings.Repeat("ا", 59) + " " + strings.Repeat("ب", 10), strings.Repeat("ا", 59) + "…"},
		// the space sits at rune 58: 58 runes + «…» fit
		{strings.Repeat("ا", 58) + " " + strings.Repeat("ب", 10), strings.Repeat("ا", 58) + "…"},
		// the space sits at rune 60: too late (60 runes + «…» is 61), take the previous one
		{strings.Repeat("ا", 10) + " " + strings.Repeat("ب", 49) + " " + strings.Repeat("ج", 10),
			strings.Repeat("ا", 10) + "…"},
		{strings.Repeat("ا", 10) + " " + strings.Repeat("ب", 70), strings.Repeat("ا", 10) + "…"},
	}
	for _, c := range cases {
		got := capReason(c.in)
		if got != c.want {
			t.Errorf("capReason(%d runes) = %q (%d runes), want %q", len([]rune(c.in)), got, len([]rune(got)), c.want)
		}
		if n := len([]rune(got)); n > maxReasonLen {
			t.Errorf("capReason result has %d runes, cap is %d", n, maxReasonLen)
		}
	}
}

// TestReasonLengthGate: the gate is 220 characters / 45 tokens.
func TestReasonLengthGate(t *testing.T) {
	m := testMembers()
	head := "عرفان به من ۲۰۰ بابت " // 21 runes, 5 tokens

	// characters: one 199-letter word is exactly 220 runes in total
	ok := head + strings.Repeat("ا", 199)
	if n := len([]rune(ok)); n != 220 {
		t.Fatalf("fixture has %d runes, want 220", n)
	}
	r := Parse(ok, "ali", m, Options{})
	if r.Status != Understood || len(r.Lines) != 1 {
		t.Fatalf("220 runes must pass the gate: %s", describe(r, m))
	}
	if got := r.Lines[0].Reason; got != strings.Repeat("ا", 59)+"…" {
		t.Errorf("a single 199-letter word is cut hard, got %q", got)
	}
	r = Parse(ok+"ا", "ali", m, Options{})
	if r.Code != ReasonTooLong || r.Hint != specHintTooLong {
		t.Fatalf("221 runes must be too long: %s hint %q", describe(r, m), r.Hint)
	}

	// tokens: 5 head tokens + 40 words = 45 passes, 46 does not
	pad := func(n int) string { return head + strings.TrimSpace(strings.Repeat("شب ", n)) }
	if n := len(tokenize(pad(40))); n != 45 {
		t.Fatalf("fixture has %d tokens, want 45", n)
	}
	r = Parse(pad(40), "ali", m, Options{})
	if r.Status != Understood {
		t.Fatalf("45 tokens must pass the gate: %s", describe(r, m))
	}
	r = Parse(pad(41), "ali", m, Options{})
	if r.Code != ReasonTooLong {
		t.Fatalf("46 tokens must be too long: %s", describe(r, m))
	}
}

// TestOpaqueClauseNeverLeaksStructure is the property behind the feature: once
// a segment is complete, nothing after an introducer may change the debt it
// records. Every prefix is parsed alone and then with every clause behind every
// introducer; the lines must be identical and the clause must be the reason.
func TestOpaqueClauseNeverLeaksStructure(t *testing.T) {
	m := testMembers()
	prefixes := []string{
		"عرفان به من ۲۰۰",
		"ممد ۲۰۰ به من",
		"ممد و عرفان هرکدوم ۱۰۰ به من",
		"من به ممد ۳۰۰ بدهکارم",
		"۲۰۰ به ممد دادم",
		"از عرفان ۲۰۰ گرفتم",
		"از اشک ۳۰۰ طلب دارم",
		"عرفان ۲۰۰ داد بهم",
		"ممد به من ۲۰۰ و من به عرفان ۱۰۰",
	}
	clauses := []string{
		"شام",
		"پولی که دادم و گرفتم",
		"شامی که نخوردیم",
		"اینکه کی اومد",
		"اینکه من نبودم و همه با هم رفتیم",
		"اینکه بدون من سه نفری رفتیم و ممد حساب کرد",
		"۳ شب هتل و ۲ تا پیتزا",
		"بدهکار نبودم و تسویه کردم",
		"که عرفان به من بدهکار نیست",
		"حذف کن و پاک کن",
		"یه شام که ممد به عرفان داد و بعدش به من",
		"اینکه برام شام خرید و واسم قهوه گرفت",
		"سهم من نه ولی نصف رو دادم",
	}
	// «برای / واسه» before a name or «من» is a beneficiary, not a reason.
	beneficiary := func(c string) bool {
		f := strings.Fields(c)
		if len(f) == 0 {
			return false
		}
		switch f[0] {
		case "ممد", "عرفان", "علی", "من":
			return true
		}
		return false
	}
	for _, p := range prefixes {
		base := Parse(p, "ali", m, Options{})
		if base.Status != Understood {
			t.Fatalf("prefix %q must be understood on its own: %s", p, describe(base, m))
		}
		for _, intro := range []string{"بخاطر", "به خاطر", "بابت", "چون", "که", "برای", "واسه"} {
			for _, c := range clauses {
				if (intro == "برای" || intro == "واسه") && beneficiary(c) {
					continue
				}
				text := p + " " + intro + " " + c
				got := Parse(text, "ali", m, Options{})
				if got.Status != Understood || !sameLines(got, base) {
					t.Errorf("%q\n got %s\nwant %s", text, describe(got, m), describe(base, m))
					continue
				}
				// the clause is the reason (of the last segment when there are two)
				last := got.Lines[len(got.Lines)-1]
				if len(base.Lines) == 2 {
					// two segments: the reason belongs to the one it follows
					last = got.Lines[0]
					for _, l := range got.Lines {
						if l.Creditor == "erfan" || l.Debtor == "erfan" {
							last = l
						}
					}
				}
				if last.Reason != c {
					t.Errorf("%q: reason %q, want %q", text, last.Reason, c)
				}
			}
		}
	}
}

// TestReasonClauseKeepsStructureWhenIncomplete: a clause is only opened behind
// a complete segment. These keep today's reading, introducer or not.
func TestReasonClauseKeepsStructureWhenIncomplete(t *testing.T) {
	m := testMembers()
	for _, row := range specCorpus {
		// The introducer rows of the spec corpus are the ones that matter most.
		switch row.id {
		case "T3", "T4", "T10", "T13", "T14", "T15":
		default:
			continue
		}
		row.strictReason = true
		r := Parse(row.text, row.who(), m, Options{})
		checkSpecRow(t, row, r, m)
	}
}
