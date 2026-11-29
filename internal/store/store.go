// Package store is the SQLite persistence layer for Hisab Bot (v2).
//
// It owns the schema, the balance model and the 60-day retention rule. All
// timestamps are Unix seconds. The Store is safe for concurrent use: every
// exported method takes a single mutex around the shared *sql.DB.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	_ "modernc.org/sqlite" // CGO-free SQLite driver
)

// ErrNotFound is returned by methods that must fail loudly instead of
// returning a nil, nil pair.
var ErrNotFound = errors.New("store: not found")

// Store wraps a SQLite database.
type Store struct {
	db *sql.DB
	mu sync.Mutex
}

const schema = `
PRAGMA journal_mode=WAL;
PRAGMA foreign_keys=ON;

CREATE TABLE IF NOT EXISTS members (
  key         TEXT PRIMARY KEY,
  chat_id     INTEGER NOT NULL UNIQUE,
  display_name TEXT NOT NULL,
  card        TEXT NOT NULL DEFAULT '',
  card_status TEXT NOT NULL DEFAULT 'ok' CHECK (card_status IN ('ok','needs_review','missing')),
  aliases     TEXT NOT NULL DEFAULT '[]',
  created_at  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS entries (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  group_id   TEXT NOT NULL,
  debtor     TEXT NOT NULL REFERENCES members(key),
  creditor   TEXT NOT NULL REFERENCES members(key),
  amount     INTEGER NOT NULL CHECK (amount > 0),
  reason     TEXT NOT NULL DEFAULT '',
  created_by TEXT NOT NULL REFERENCES members(key),
  created_at INTEGER NOT NULL,
  CHECK (debtor <> creditor)
);

CREATE INDEX IF NOT EXISTS idx_entries_pair ON entries(debtor, creditor);
CREATE INDEX IF NOT EXISTS idx_entries_created ON entries(created_at);

CREATE TABLE IF NOT EXISTS pair_carry (
  debtor     TEXT NOT NULL,
  creditor   TEXT NOT NULL,
  carry      INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (debtor, creditor),
  CHECK (debtor <> creditor)
);

CREATE TABLE IF NOT EXISTS drafts (
  id          TEXT PRIMARY KEY,
  owner       TEXT NOT NULL REFERENCES members(key),
  chat_id     INTEGER NOT NULL,
  message_id  INTEGER NOT NULL,
  payload     TEXT NOT NULL,
  created_at  INTEGER NOT NULL,
  expires_at  INTEGER NOT NULL,
  consumed_at INTEGER
);

CREATE TABLE IF NOT EXISTS ui_state (
  chat_id    INTEGER PRIMARY KEY,
  user_id    TEXT NOT NULL,
  state      TEXT NOT NULL,
  data       TEXT NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS meta (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
`

// Open opens (creating it if needed) the database at path and migrates it.
// The path may be ":memory:" for tests.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("store: open: %w", err)
	}
	// modernc's driver is happy with one connection, and a single connection
	// removes SQLITE_BUSY retries from a single-writer bot.
	db.SetMaxOpenConns(1)

	s := &Store{db: db}
	if err := s.Migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Migrate applies the schema. It is idempotent.
func (s *Store) Migrate() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("store: migrate: %w", err)
	}
	return nil
}

// Close releases the database handle.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.Close()
}

// withTx runs fn inside a transaction, committing only when fn returns nil.
func (s *Store) withTx(fn func(tx *sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// nowSec is the clock, overridable in tests.
func nowSec() int64 { return time.Now().Unix() }
