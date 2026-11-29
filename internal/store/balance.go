package store

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"
)

// NetBalance reports how much a owes b, signed: positive means a owes b,
// negative means b owes a, zero means settled.
//
// net(a,b) = carry(a,b) - carry(b,a) + Σ entries(a→b) - Σ entries(b→a).
// The carry rows exist so retention can fold pruned history away without
// ever moving a balance.
func (s *Store) NetBalance(a, b string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.netBalance(a, b)
}

// rowQuerier is what *sql.DB and *sql.Tx share, so the same balance maths can
// run inside or outside a transaction.
type rowQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
}

func (s *Store) netBalance(a, b string) (int64, error) { return netOf(s.db, a, b) }

// carryOf is the folded-history part of net(a,b): positive means a owes b.
func carryOf(q rowQuerier, a, b string) (int64, error) {
	var carry int64
	if err := q.QueryRow(
		`SELECT COALESCE(SUM(CASE WHEN debtor = ? THEN carry ELSE -carry END), 0)
		   FROM pair_carry WHERE (debtor = ? AND creditor = ?) OR (debtor = ? AND creditor = ?)`,
		a, a, b, b, a,
	).Scan(&carry); err != nil {
		return 0, fmt.Errorf("store: carry: %w", err)
	}
	return carry, nil
}

func netOf(q rowQuerier, a, b string) (int64, error) {
	if a == b {
		return 0, nil
	}
	carry, err := carryOf(q, a, b)
	if err != nil {
		return 0, err
	}

	var net int64
	if err := q.QueryRow(
		`SELECT COALESCE(SUM(CASE WHEN debtor = ? THEN amount ELSE -amount END), 0)
		   FROM entries WHERE (debtor = ? AND creditor = ?) OR (debtor = ? AND creditor = ?)`,
		a, a, b, b, a,
	).Scan(&net); err != nil {
		return 0, fmt.Errorf("store: entries: %w", err)
	}
	return carry + net, nil
}

// PairCarry reports the part of net(a,b) that retention folded out of the
// entry list: positive means a owes b. It is what the history screen shows as
// «مانده از قبل».
func (s *Store) PairCarry(a, b string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a == b {
		return 0, nil
	}
	return carryOf(s.db, a, b)
}

// PairBalances returns every non-zero pair involving me. Each unordered pair
// appears once, normalised so Debtor is always the side that owes and Net is
// always positive — that is what the balance card renders directly.
func (s *Store) PairBalances(me string) ([]Balance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rows, err := s.db.Query(`
		SELECT DISTINCT other FROM (
			SELECT creditor AS other FROM entries WHERE debtor = ?
			UNION SELECT debtor FROM entries WHERE creditor = ?
			UNION SELECT creditor FROM pair_carry WHERE debtor = ?
			UNION SELECT debtor FROM pair_carry WHERE creditor = ?
		) WHERE other <> ? ORDER BY other`,
		me, me, me, me, me)
	if err != nil {
		return nil, fmt.Errorf("store: pair peers: %w", err)
	}
	var peers []string
	for rows.Next() {
		var other string
		if err := rows.Scan(&other); err != nil {
			rows.Close()
			return nil, err
		}
		peers = append(peers, other)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]Balance, 0, len(peers))
	for _, other := range peers {
		n, err := s.netBalance(me, other)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			continue
		}
		b := Balance{Debtor: other, Creditor: me, Net: -n}
		if n > 0 {
			b = Balance{Debtor: me, Creditor: other, Net: n}
		}
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Debtor < out[j].Debtor })
	return out, nil
}

// Settle performs the «تسویه کردم» full settlement of one pair: it records a
// single reverse entry for the outstanding net so the pair lands on zero and
// the history keeps showing what happened. It returns the settled amount
// (0 when the pair was already square, or when me == other).
func (s *Store) Settle(me, other string, at time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if me == other {
		return 0, nil
	}
	n, err := s.netBalance(me, other)
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, nil
	}
	// Zeroing net(me, other) means posting an entry whose own contribution
	// is -n: an entry debiting `other` moves net(me, other) down, one
	// debiting `me` moves it up.
	amount := n
	debtor, creditor := other, me
	if amount < 0 {
		amount = -amount
		debtor, creditor = me, other
	}
	_, err = s.db.Exec(`
INSERT INTO entries (group_id, debtor, creditor, amount, reason, created_by, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
		newID(), debtor, creditor, amount, SettleReason, me, at.Unix())
	if err != nil {
		return 0, fmt.Errorf("store: settle: %w", err)
	}
	return amount, nil
}

// ErrNetChanged is returned by SettleExpected when a pair's net is no longer
// the amount the user was shown: they confirmed one number, so they must not
// silently settle another.
var ErrNetChanged = errors.New("store: net changed since it was shown")

// SettleExpected settles several pairs of me in ONE transaction under ONE
// group id, so a single undo reverts the whole confirmation. expected maps the
// other member to the signed net the user saw (positive: me owes other). If
// any pair's current net differs, nothing is written and ErrNetChanged is
// returned. Pairs with an expected net of zero are skipped. The result maps
// each settled member to the signed net that was zeroed.
func (s *Store) SettleExpected(me string, expected map[string]int64, at time.Time) (string, map[string]int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	groupID := newID()
	settled := map[string]int64{}
	err := s.withTx(func(tx *sql.Tx) error {
		for other, want := range expected {
			if want == 0 || other == me {
				continue
			}
			n, err := netOf(tx, me, other)
			if err != nil {
				return err
			}
			if n != want {
				return ErrNetChanged
			}
			amount := n
			debtor, creditor := other, me
			if amount < 0 {
				amount = -amount
				debtor, creditor = me, other
			}
			if _, err := tx.Exec(`
INSERT INTO entries (group_id, debtor, creditor, amount, reason, created_by, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`,
				groupID, debtor, creditor, amount, SettleReason, me, at.Unix()); err != nil {
				return fmt.Errorf("store: settle: %w", err)
			}
			settled[other] = n
		}
		if len(settled) == 0 {
			return ErrNotFound
		}
		return nil
	})
	if err != nil {
		return "", nil, err
	}
	return groupID, settled, nil
}

// SettleReason is the reason text stamped on settlement entries; the history
// screen recognises settlements by it.
const SettleReason = "تسویه"

// addCarry applies a signed adjustment to an ordered carry row.
func addCarry(tx *sql.Tx, debtor, creditor string, delta int64) error {
	if delta == 0 {
		return nil
	}
	_, err := tx.Exec(`
INSERT INTO pair_carry (debtor, creditor, carry, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT(debtor, creditor) DO UPDATE SET carry = carry + excluded.carry, updated_at = excluded.updated_at`,
		debtor, creditor, delta, nowSec())
	if err != nil {
		return fmt.Errorf("store: carry: %w", err)
	}
	return nil
}

// Retain folds every entry older than cutoff into pair_carry and deletes it,
// so the 60-day rule can never move a balance. It returns how many entries
// were pruned.
//
// The invariant — every pairwise net is byte-identical before and after — is
// what store_test.go asserts.
func (s *Store) Retain(cutoff time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Pair the old entries up and net each unordered pair down to one delta
	// before writing anything, so a pair with entries on both sides still
	// folds to exactly its contribution.
	rows, err := s.db.Query(`
		SELECT debtor, creditor, amount FROM entries WHERE created_at < ? ORDER BY id`, cutoff.Unix())
	if err != nil {
		return 0, fmt.Errorf("store: retain scan: %w", err)
	}
	type pair struct{ a, b string }
	deltas := map[pair]int64{}
	var pruned int64
	for rows.Next() {
		var d, c string
		var amt int64
		if err := rows.Scan(&d, &c, &amt); err != nil {
			rows.Close()
			return 0, err
		}
		// Accumulate how much k.a owes k.b so a pair with pruned rows on
		// both sides nets down to a single signed delta.
		k := pair{d, c}
		if k.a > k.b {
			k = pair{c, d}
			amt = -amt
		}
		deltas[k] += amt
		pruned++
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if pruned == 0 {
		return 0, nil
	}

	err = s.withTx(func(tx *sql.Tx) error {
		for k, delta := range deltas {
			// k.a owes k.b `delta` toman net over the pruned rows.
			if delta == 0 {
				continue
			}
			if delta > 0 {
				if err := addCarry(tx, k.a, k.b, delta); err != nil {
					return err
				}
			} else {
				if err := addCarry(tx, k.b, k.a, -delta); err != nil {
					return err
				}
			}
		}
		res, err := tx.Exec(`DELETE FROM entries WHERE created_at < ?`, cutoff.Unix())
		if err != nil {
			return fmt.Errorf("store: retain delete: %w", err)
		}
		n, _ := res.RowsAffected()
		pruned = n
		return nil
	})
	if err != nil {
		return 0, err
	}
	return pruned, nil
}
