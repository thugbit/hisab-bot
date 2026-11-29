package parser

import "strings"

// Member is one whitelisted participant as seen by the parser.
type Member struct {
	Key         string   // stable key, e.g. "ali"
	DisplayName string   // Persian display name, e.g. «علی»
	Aliases     []string // all spellings that map to this member
}

// Members is the immutable member table loaded from members.json.
type Members struct {
	list []Member
	// aliasIndex maps a normalised alias (or display name) to a member index.
	aliasIndex map[string]int
}

// NewMembers builds the lookup table. Aliases are normalised once at load.
func NewMembers(ms []Member) *Members {
	m := &Members{list: append([]Member(nil), ms...), aliasIndex: make(map[string]int)}
	for i, mem := range m.list {
		if mem.DisplayName != "" {
			m.aliasIndex[normalise(mem.DisplayName)] = i
		}
		for _, a := range mem.Aliases {
			m.aliasIndex[normalise(a)] = i
		}
	}
	return m
}

// Len returns the number of members.
func (m *Members) Len() int { return len(m.list) }

// Get returns the member at index i.
func (m *Members) Get(i int) Member { return m.list[i] }

// Index returns the member index for a key, or -1.
func (m *Members) Index(key string) int {
	for i, mem := range m.list {
		if mem.Key == key {
			return i
		}
	}
	return -1
}

// Resolve maps a word to a member index using exact matching first, then
// Damerau–Levenshtein with the §8.5 distance rules and the stop-list guard.
// It returns -1 when nothing matches.
func (m *Members) Resolve(word string) int {
	w := normalise(word)
	if w == "" {
		return -1
	}
	if i, ok := m.aliasIndex[w]; ok {
		return i
	}
	if stopList[w] {
		return -1
	}
	limit := fuzzyLimit(len([]rune(w)))
	if limit == 0 {
		return -1
	}
	best, bestDist := -1, limit+1
	for alias, idx := range m.aliasIndex {
		if stopList[alias] {
			continue
		}
		d := damerauLevenshtein([]rune(w), []rune(alias))
		if d <= limit && (d < bestDist || (d == bestDist && best != -1 && idx < best)) {
			// Never accept a fuzzy match that is closer to another lexicon
			// entry (another alias) than to this one.
			best, bestDist = idx, d
		}
	}
	if best == -1 {
		return -1
	}
	// Guard: reject when a different alias is strictly closer.
	wr := []rune(w)
	for alias, idx := range m.aliasIndex {
		if idx == best {
			continue
		}
		if damerauLevenshtein(wr, []rune(alias)) < bestDist {
			return -1
		}
	}
	return best
}

// IsSenderAlias reports whether word is the sender's own name or alias.
func (m *Members) IsSenderAlias(word string, senderIdx int) bool {
	i := m.Resolve(word)
	return i >= 0 && i == senderIdx
}

// HasAlias reports whether word is an exact display name or alias.
func (m *Members) HasAlias(word string) bool {
	_, ok := m.aliasIndex[normalise(word)]
	return ok
}

// HasAliasCollision reports pairs of distinct aliases within fuzzy distance of
// each other. Used by the §8.5 unit test to prove the alias table is safe.
func (m *Members) HasAliasCollision() []string {
	type entry struct {
		alias string
		idx   int
	}
	var all []entry
	seen := map[string]int{}
	for i, mem := range m.list {
		add := func(a string) {
			n := normalise(a)
			if n == "" {
				return
			}
			if _, ok := seen[n]; ok {
				return
			}
			seen[n] = i
			all = append(all, entry{alias: n, idx: i})
		}
		add(mem.DisplayName)
		for _, a := range mem.Aliases {
			add(a)
		}
	}
	var out []string
	for i := 0; i < len(all); i++ {
		for j := i + 1; j < len(all); j++ {
			if all[i].idx == all[j].idx {
				continue
			}
			la, lb := len([]rune(all[i].alias)), len([]rune(all[j].alias))
			limit := fuzzyLimit(min(la, lb))
			if limit == 0 {
				continue
			}
			if damerauLevenshtein([]rune(all[i].alias), []rune(all[j].alias)) <= limit {
				out = append(out, all[i].alias+"~"+all[j].alias)
			}
		}
	}
	return out
}

// Keys returns member keys in table order.
func (m *Members) Keys() []string {
	out := make([]string, len(m.list))
	for i, mem := range m.list {
		out[i] = mem.Key
	}
	return out
}

// names joins display names with the Persian comma.
func joinNames(m *Members, idxs []int) string {
	parts := make([]string, 0, len(idxs))
	for _, i := range idxs {
		parts = append(parts, m.Get(i).DisplayName)
	}
	return strings.Join(parts, "، ")
}
