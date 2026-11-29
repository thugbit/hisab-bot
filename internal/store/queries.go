package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ---- members ----

// UpsertMember inserts or updates one member from the members file.
//
// The file is the source of truth for identity (chat id, display name,
// aliases) but only a *seed* for the card: members edit their own card in the
// bot (SetCard), and that edit must survive the next restart. So the card and
// its status are written only while the stored card is still empty.
func (s *Store) UpsertMember(m Member) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	aliases, err := json.Marshal(m.Aliases)
	if err != nil {
		return fmt.Errorf("store: aliases: %w", err)
	}
	status := m.CardStatus
	if status == "" {
		status = "ok"
	}
	// A zero time.Time has Unix() == -62135596800, not 0, so the old
	// "is it unset?" test never fired and members were stamped with year 1.
	created := nowSec()
	if !m.CreatedAt.IsZero() {
		created = m.CreatedAt.Unix()
	}
	_, err = s.db.Exec(`
INSERT INTO members (key, chat_id, display_name, card, card_status, aliases, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(key) DO UPDATE SET
  chat_id=excluded.chat_id,
  display_name=excluded.display_name,
  card=CASE WHEN members.card = '' THEN excluded.card ELSE members.card END,
  card_status=CASE WHEN members.card = '' THEN excluded.card_status ELSE members.card_status END,
  aliases=excluded.aliases,
  created_at = CASE WHEN members.created_at < 0 THEN excluded.created_at
                    ELSE members.created_at END`,
		m.Key, m.ChatID, m.DisplayName, m.Card, status, string(aliases), created)
	if err != nil {
		return fmt.Errorf("store: upsert member: %w", err)
	}
	return nil
}

// SetCard replaces a member's card and marks it reviewed (status "ok"). The
// caller validates the number; the store only refuses unknown members.
func (s *Store) SetCard(key, card string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	res, err := s.db.Exec(`UPDATE members SET card = ?, card_status = 'ok' WHERE key = ?`, card, key)
	if err != nil {
		return fmt.Errorf("store: set card: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

const memberCols = `key, chat_id, display_name, card, card_status, aliases, created_at`

func scanMember(row interface{ Scan(...any) error }) (*Member, error) {
	var m Member
	var chatID int64
	var created int64
	var aliases string
	if err := row.Scan(&m.Key, &chatID, &m.DisplayName, &m.Card, &m.CardStatus, &aliases, &created); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	m.ChatID = chatID
	m.CreatedAt = time.Unix(created, 0)
	if aliases != "" {
		_ = json.Unmarshal([]byte(aliases), &m.Aliases)
	}
	return &m, nil
}

// Members returns every member ordered by key.
func (s *Store) Members() ([]Member, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rows, err := s.db.Query(`SELECT ` + memberCols + ` FROM members ORDER BY key`)
	if err != nil {
		return nil, fmt.Errorf("store: members: %w", err)
	}
	defer rows.Close()

	var out []Member
	for rows.Next() {
		m, err := scanMember(rows)
		if err != nil {
			return nil, err
		}
		if m != nil {
			out = append(out, *m)
		}
	}
	return out, rows.Err()
}

// MemberByKey looks up a member by its stable key (nil, nil when absent).
func (s *Store) MemberByKey(key string) (*Member, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return scanMember(s.db.QueryRow(`SELECT `+memberCols+` FROM members WHERE key = ?`, key))
}

// MemberByChatID looks up a member by Telegram chat id (nil, nil when absent).
func (s *Store) MemberByChatID(chatID int64) (*Member, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return scanMember(s.db.QueryRow(`SELECT `+memberCols+` FROM members WHERE chat_id = ?`, chatID))
}

// ---- entries ----

// AddEntries writes a batch of entries inside one transaction and returns the
// group id they were filed under. An empty GroupID on the first entry is
// replaced with a freshly generated one, which is what makes a multi-line
// confirmation atomic.
func (s *Store) AddEntries(es []Entry) (string, error) {
	if len(es) == 0 {
		return "", fmt.Errorf("store: AddEntries with no entries")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	groupID := es[0].GroupID
	if groupID == "" {
		groupID = newID()
	}

	err := s.withTx(func(tx *sql.Tx) error {
		stmt, err := tx.Prepare(`
INSERT INTO entries (group_id, debtor, creditor, amount, reason, created_by, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, e := range es {
			g := e.GroupID
			if g == "" {
				g = groupID
			}
			created := nowSec()
			if !e.CreatedAt.IsZero() {
				created = e.CreatedAt.Unix()
			}
			if _, err := stmt.Exec(g, e.Debtor, e.Creditor, e.Amount, e.Reason, e.CreatedBy, created); err != nil {
				return fmt.Errorf("store: add entry: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return groupID, nil
}

const entryCols = `id, group_id, debtor, creditor, amount, reason, created_by, created_at`

func scanEntry(rows *sql.Rows) (Entry, error) {
	var e Entry
	var created int64
	if err := rows.Scan(&e.ID, &e.GroupID, &e.Debtor, &e.Creditor, &e.Amount, &e.Reason, &e.CreatedBy, &created); err != nil {
		return Entry{}, err
	}
	e.CreatedAt = time.Unix(created, 0)
	return e, nil
}

// EntriesSince returns entries created at or after t, oldest first.
func (s *Store) EntriesSince(t time.Time) ([]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rows, err := s.db.Query(`SELECT `+entryCols+` FROM entries WHERE created_at >= ? ORDER BY created_at, id`, t.Unix())
	if err != nil {
		return nil, fmt.Errorf("store: entries since: %w", err)
	}
	defer rows.Close()
	return drainEntries(rows)
}

// History returns the newest entries first, capped at limit (100 when <= 0).
func (s *Store) History(limit int) ([]Entry, error) {
	if limit <= 0 {
		limit = 100
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	rows, err := s.db.Query(`SELECT `+entryCols+` FROM entries ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: history: %w", err)
	}
	defer rows.Close()
	return drainEntries(rows)
}

// HistoryFor returns the newest entries that involve me, capped at limit
// (100 when <= 0). The history screen must never show a pair I am not part
// of (§3.6 pair scoping), so the filter lives in the query rather than in
// the caller.
func (s *Store) HistoryFor(me string, limit int) ([]Entry, error) {
	if limit <= 0 {
		limit = 100
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	rows, err := s.db.Query(
		`SELECT `+entryCols+` FROM entries WHERE debtor = ? OR creditor = ?
		 ORDER BY created_at DESC, id DESC LIMIT ?`, me, me, limit)
	if err != nil {
		return nil, fmt.Errorf("store: history for: %w", err)
	}
	defer rows.Close()
	return drainEntries(rows)
}

// HistoryBetween returns the newest entries between exactly two members,
// capped at limit (100 when <= 0). It is the per-pair history screen's only
// data source, so a caller can never read a pair it is not part of by passing
// a third key: both keys are in the WHERE clause.
func (s *Store) HistoryBetween(a, b string, limit int) ([]Entry, error) {
	if limit <= 0 {
		limit = 100
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	rows, err := s.db.Query(
		`SELECT `+entryCols+` FROM entries
		 WHERE (debtor = ? AND creditor = ?) OR (debtor = ? AND creditor = ?)
		 ORDER BY created_at DESC, id DESC LIMIT ?`, a, b, b, a, limit)
	if err != nil {
		return nil, fmt.Errorf("store: history between: %w", err)
	}
	defer rows.Close()
	return drainEntries(rows)
}

// ErrForbidden is returned when a caller touches rows it did not create.
var ErrForbidden = errors.New("store: not the creator")

// DeleteGroup removes one confirmation group in a single transaction (the §9
// undo). Only the member who created the group may delete it: if any entry of
// the group was created by somebody else, nothing is deleted and ErrForbidden
// is returned. An unknown group is ErrNotFound. The deleted entries are
// returned so the caller can tell the other party what was undone.
func (s *Store) DeleteGroup(groupID, creator string) ([]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var deleted []Entry
	err := s.withTx(func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT `+entryCols+` FROM entries WHERE group_id = ? ORDER BY id`, groupID)
		if err != nil {
			return fmt.Errorf("store: delete group read: %w", err)
		}
		es, err := drainEntries(rows)
		rows.Close()
		if err != nil {
			return err
		}
		if len(es) == 0 {
			return ErrNotFound
		}
		for _, e := range es {
			if e.CreatedBy != creator {
				return ErrForbidden
			}
		}
		if _, err := tx.Exec(`DELETE FROM entries WHERE group_id = ? AND created_by = ?`, groupID, creator); err != nil {
			return fmt.Errorf("store: delete group: %w", err)
		}
		deleted = es
		return nil
	})
	if err != nil {
		return nil, err
	}
	return deleted, nil
}

// EntriesInGroup returns every entry of one confirmation group, oldest first.
func (s *Store) EntriesInGroup(groupID string) ([]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rows, err := s.db.Query(`SELECT `+entryCols+` FROM entries WHERE group_id = ? ORDER BY id`, groupID)
	if err != nil {
		return nil, fmt.Errorf("store: group: %w", err)
	}
	defer rows.Close()
	return drainEntries(rows)
}

func drainEntries(rows *sql.Rows) ([]Entry, error) {
	var out []Entry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
