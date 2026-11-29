package parser

import "testing"

// TestAliasCollision proves the §8.5 alias table is safe: no two distinct
// members have aliases within fuzzy-edit distance of each other, so a typo
// can never resolve to the wrong person.
func TestAliasCollision(t *testing.T) {
	m := testMembers()
	if got := m.HasAliasCollision(); len(got) != 0 {
		t.Fatalf("alias collisions: %v", got)
	}
}

// TestFuzzyResolution pins the exact §8.5 distance rules: short names accept
// no typos, longer names accept 1–2 edits, and stop-list words never resolve.
func TestFuzzyResolution(t *testing.T) {
	m := testMembers()
	cases := []struct {
		word string
		want int // member index, or -1
	}{
		// exact
		{"علی", 0}, {"عرفان", 1}, {"ممد", 2},
		// aliases
		{"میگر", 0}, {"پشمک", 0}, {"اشک", 1}, {"پمد", 2}, {"محمد", 2}, {"مد", 2},
		// 1-edit typos on 4+ rune names
		{"عرفن", 1}, {"عرفا", 1}, {"محمدن", 2},
		// short names accept no typos
		{"عل", -1}, {"مدد", -1},
		// stop-list words must never resolve
		{"مرد", -1}, {"میز", -1}, {"سر", -1}, {"قهوه", -1},
		// unrelated words
		{"رضا", -1}, {"پیتزا", -1}, {"بستنی", -1},
	}
	for _, c := range cases {
		if got := m.Resolve(c.word); got != c.want {
			t.Errorf("Resolve(%q) = %d, want %d", c.word, got, c.want)
		}
	}
}

// TestSenderAliasesNeverLeakIntoReason asserts that resolving the sender's own
// name keeps it out of the reason text (§8.5).
func TestSenderAliasesNeverLeakIntoReason(t *testing.T) {
	m := testMembers()
	r := Parse("پشمک به عرفان ۲۰۰ ناهار", "ali", m, Options{})
	if r.Status != Understood {
		t.Fatalf("status = %d code=%s", r.Status, r.Code)
	}
	if len(r.Lines) != 1 || r.Lines[0].Reason != "ناهار" {
		t.Fatalf("lines = %s", fmtLines(r.Lines))
	}
}
