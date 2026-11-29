package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// Meta reads one process-level value (ok=false when it was never set). The
// meta table is the bot's small key/value shelf for facts that must survive a
// restart but belong to no member, such as the day the weekly reminder last
// went out.
func (s *Store) Meta(key string) (value string, ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	err = s.db.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: get meta: %w", err)
	}
	return value, true, nil
}

// SetMeta writes one process-level value, replacing any earlier one.
func (s *Store) SetMeta(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.db.Exec(`
INSERT INTO meta (key, value) VALUES (?, ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	if err != nil {
		return fmt.Errorf("store: set meta: %w", err)
	}
	return nil
}
