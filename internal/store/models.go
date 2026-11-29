package store

import "time"

// Member is one whitelisted participant.
type Member struct {
	Key         string
	ChatID      int64
	DisplayName string
	Card        string
	CardStatus  string // "ok" | "needs_review" | "missing"
	Aliases     []string
	CreatedAt   time.Time
}

// Entry is one posted debt or expense-share line.
type Entry struct {
	ID        int64
	GroupID   string
	Debtor    string
	Creditor  string
	Amount    int64
	Reason    string
	CreatedBy string
	CreatedAt time.Time
}

// Balance is the net between one ordered pair.
type Balance struct {
	Debtor   string
	Creditor string
	Net      int64 // >0 means Debtor owes Creditor
}

// Draft is a pending confirmation card awaiting its «تأیید» press.
type Draft struct {
	ID         string
	Owner      string
	ChatID     int64
	MessageID  int64
	Payload    string // JSON produced by the bot
	CreatedAt  time.Time
	ExpiresAt  time.Time
	ConsumedAt *time.Time
}
