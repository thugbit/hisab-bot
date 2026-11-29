package parser

// testMembers is the §8.11 fixture: the three real members in table order
// ali=0, erfan=1, mamad=2. Tests compare against these keys.
func testMembers() *Members {
	return NewMembers([]Member{
		{Key: "ali", DisplayName: "علی", Aliases: []string{"میگر", "پشمک"}},
		{Key: "erfan", DisplayName: "عرفان", Aliases: []string{"اشک"}},
		{Key: "mamad", DisplayName: "ممد", Aliases: []string{"پمد", "محمد", "مد"}},
	})
}
