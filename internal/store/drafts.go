package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"time"
)

// newID returns a 128-bit random hex id — no external uuid dependency.
func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand cannot realistically fail; fall back to a
		// monotonically increasing placeholder rather than panicking.
		return fmt.Sprintf("%d", nowSec())
	}
	return hex.EncodeToString(b[:])
}

// NewID exposes the id generator so the bot can mint draft ids that match.
func NewID() string { return newID() }

// ---- drafts ----

// PutDraft stores (or replaces) a pending confirmation card.
func (s *Store) PutDraft(d Draft) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var consumed any
	if d.ConsumedAt != nil {
		consumed = d.ConsumedAt.Unix()
	}
	_, err := s.db.Exec(`
INSERT INTO drafts (id, owner, chat_id, message_id, payload, created_at, expires_at, consumed_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  owner=excluded.owner, chat_id=excluded.chat_id, message_id=excluded.message_id,
  payload=excluded.payload, expires_at=excluded.expires_at, consumed_at=excluded.consumed_at`,
		d.ID, d.Owner, d.ChatID, d.MessageID, d.Payload,
		d.CreatedAt.Unix(), d.ExpiresAt.Unix(), consumed)
	if err != nil {
		return fmt.Errorf("store: put draft: %w", err)
	}
	return nil
}

const draftCols = `id, owner, chat_id, message_id, payload, created_at, expires_at, consumed_at`

func scanDraft(row interface{ Scan(...any) error }) (*Draft, error) {
	var d Draft
	var created, expires int64
	var consumed sql.NullInt64
	if err := row.Scan(&d.ID, &d.Owner, &d.ChatID, &d.MessageID, &d.Payload, &created, &expires, &consumed); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	d.CreatedAt = time.Unix(created, 0)
	d.ExpiresAt = time.Unix(expires, 0)
	if consumed.Valid {
		t := time.Unix(consumed.Int64, 0)
		d.ConsumedAt = &t
	}
	return &d, nil
}

// GetDraft looks a draft up by id (nil, nil when absent).
func (s *Store) GetDraft(id string) (*Draft, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return scanDraft(s.db.QueryRow(`SELECT `+draftCols+` FROM drafts WHERE id = ?`, id))
}

// ConsumeDraft is the idempotency gate behind the «تأیید» button: it marks the
// draft consumed and returns it, but only once, and only for the owner.
//
// A second press — a double tap, a retry, a duplicate update — finds the row
// already consumed and gets nil, so the entry is never written twice.
func (s *Store) ConsumeDraft(id, requesterKey string) (*Draft, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	err := s.withTx(func(tx *sql.Tx) error {
		res, err := tx.Exec(`
UPDATE drafts SET consumed_at = ?
WHERE id = ? AND owner = ? AND consumed_at IS NULL`,
			nowSec(), id, requesterKey)
		if err != nil {
			return fmt.Errorf("store: consume draft: %w", err)
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return ErrNotFound
		}
		return nil
	})
	if err == ErrNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return scanDraft(s.db.QueryRow(`SELECT `+draftCols+` FROM drafts WHERE id = ?`, id))
}

// ExpireDrafts consumes every draft past its deadline and returns how many
// were retired. Stale cards must not stay confirmable forever.
func (s *Store) ExpireDrafts(now time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	res, err := s.db.Exec(`
UPDATE drafts SET consumed_at = ?
WHERE consumed_at IS NULL AND expires_at <= ?`, now.Unix(), now.Unix())
	if err != nil {
		return 0, fmt.Errorf("store: expire drafts: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ---- ui state ----

// SetUI records the one-step flow the chat is parked in (for example
// «waiting for a typed amount» after «ثبت مبلغ»).
func (s *Store) SetUI(chatID int64, userID, state, data string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.db.Exec(`
INSERT INTO ui_state (chat_id, user_id, state, data, updated_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT(chat_id) DO UPDATE SET
  user_id=excluded.user_id, state=excluded.state, data=excluded.data, updated_at=excluded.updated_at`,
		chatID, userID, state, data, nowSec())
	if err != nil {
		return fmt.Errorf("store: set ui: %w", err)
	}
	return nil
}

// GetUI reads the parked flow (ok=false when the chat has none).
func (s *Store) GetUI(chatID int64) (userID, state, data string, ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	e := s.db.QueryRow(`SELECT user_id, state, data FROM ui_state WHERE chat_id = ?`, chatID)
	if err := e.Scan(&userID, &state, &data); err != nil {
		if err == sql.ErrNoRows {
			return "", "", "", false, nil
		}
		return "", "", "", false, fmt.Errorf("store: get ui: %w", err)
	}
	return userID, state, data, true, nil
}

// ClearUI drops the parked flow.
func (s *Store) ClearUI(chatID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`DELETE FROM ui_state WHERE chat_id = ?`, chatID)
	if err != nil {
		return fmt.Errorf("store: clear ui: %w", err)
	}
	return nil
}
