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

// aliasEntry is one normalised spelling and the member that owns it.
type aliasEntry struct {
	spelling string
	key      string
}

// allAliasEntries lists every distinct spelling (display names included).
func allAliasEntries(m *Members) []aliasEntry {
	seen := map[string]bool{}
	var out []aliasEntry
	for i := 0; i < m.Len(); i++ {
		mem := m.Get(i)
		for _, a := range append([]string{mem.DisplayName}, mem.Aliases...) {
			n := normalise(a)
			if n == "" || seen[n] {
				continue
			}
			seen[n] = true
			out = append(out, aliasEntry{spelling: n, key: mem.Key})
		}
	}
	return out
}

// TestNoAliasEntriesWithinFuzzyDistance is the §8.1 safety test: no two alias
// entries belonging to different members may be within fuzzy distance of each
// other, measured the way the resolver measures it - a typed word of length n
// matches an alias at distance <= fuzzyLimit(n), and either entry could be the
// typed word. (Aliases of the SAME member may be close: «ممد»/«محمد» are both
// Mamad, so a mix-up costs nothing.)
func TestNoAliasEntriesWithinFuzzyDistance(t *testing.T) {
	m := testMembers()
	entries := allAliasEntries(m)
	if len(entries) < 9 {
		t.Fatalf("expected the 9 spec spellings, got %d", len(entries))
	}
	for i := 0; i < len(entries); i++ {
		for j := i + 1; j < len(entries); j++ {
			a, b := entries[i], entries[j]
			if a.key == b.key {
				continue
			}
			la, lb := len([]rune(a.spelling)), len([]rune(b.spelling))
			limit := fuzzyLimit(la)
			if l := fuzzyLimit(lb); l > limit {
				limit = l
			}
			if d := damerauLevenshtein([]rune(a.spelling), []rune(b.spelling)); d <= limit {
				t.Errorf("%q (%s) and %q (%s) are %d apart, within fuzzy limit %d",
					a.spelling, a.key, b.spelling, b.key, d, limit)
			}
		}
	}
	// The package's own collision report must agree.
	if got := m.HasAliasCollision(); len(got) != 0 {
		t.Errorf("HasAliasCollision: %v", got)
	}
}

// TestStopListNeverResolves pins §8.1: the stop-list words that look like a
// name («مرد» ~ «ممد», «میز», «عرض» ~ «عرفان») never resolve to a member, and
// neither does anything within one edit of a 3-letter alias (exact only).
func TestStopListNeverResolves(t *testing.T) {
	m := testMembers()
	for w := range stopList {
		if got := m.Resolve(w); got != -1 {
			t.Errorf("stop-list word %q resolved to member %d", w, got)
		}
	}
	for _, w := range []string{"مرد", "میز", "عرض"} {
		if !stopList[w] {
			t.Errorf("%q must be on the stop-list", w)
		}
	}
	// 3-letter words are exact-only: one edit away from «ممد»/«علی» is nobody.
	for _, w := range []string{"مم", "عل", "علو", "اشگ", "مدد", "پمر"} {
		if got := m.Resolve(w); got != -1 {
			t.Errorf("%q must not resolve (got member %d)", w, got)
		}
	}
}

// TestTyposNeverResolveToWrongMember enumerates every one-edit typo of every
// alias over the Persian alphabet. A typo may resolve to its own member or to
// nobody, but never to a different person.
func TestTyposNeverResolveToWrongMember(t *testing.T) {
	m := testMembers()
	alphabet := []rune("ابپتثجچحخدذرزژسشصضطظعغفقکگلمنوهی")
	owner := map[string]string{}
	for _, e := range allAliasEntries(m) {
		owner[e.spelling] = e.key
	}
	check := func(typo, from string, key string) {
		if typo == "" || typo == from {
			return
		}
		got := m.Resolve(typo)
		if got < 0 {
			return
		}
		// An exact alias of someone else is a legitimate different word.
		if k, exact := owner[typo]; exact {
			if m.Get(got).Key != k {
				t.Errorf("exact alias %q resolved to %s, owner is %s", typo, m.Get(got).Key, k)
			}
			return
		}
		if m.Get(got).Key != key {
			t.Errorf("typo %q of %q (%s) resolved to %s", typo, from, key, m.Get(got).Key)
		}
	}
	for _, e := range allAliasEntries(m) {
		rs := []rune(e.spelling)
		for i := range rs {
			// deletion
			check(string(append(append([]rune{}, rs[:i]...), rs[i+1:]...)), e.spelling, e.key)
			// transposition
			if i+1 < len(rs) {
				t2 := append([]rune{}, rs...)
				t2[i], t2[i+1] = t2[i+1], t2[i]
				check(string(t2), e.spelling, e.key)
			}
			for _, c := range alphabet {
				// substitution
				s := append([]rune{}, rs...)
				s[i] = c
				check(string(s), e.spelling, e.key)
				// insertion before i
				ins := append(append(append([]rune{}, rs[:i]...), c), rs[i:]...)
				check(string(ins), e.spelling, e.key)
			}
		}
		for _, c := range alphabet { // insertion at the end
			check(e.spelling+string(c), e.spelling, e.key)
		}
	}
}
