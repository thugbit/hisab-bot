package store

import (
	"path/filepath"
	"testing"
	"time"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "hisab.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func seedMembers(t *testing.T, s *Store) {
	t.Helper()
	for _, m := range []Member{
		{Key: "ali", ChatID: 111, DisplayName: "علی", Aliases: []string{"میگر"}},
		{Key: "erfan", ChatID: 222, DisplayName: "عرفان", CardStatus: "needs_review"},
		{Key: "mamad", ChatID: 333, DisplayName: "ممد", Aliases: []string{"محمد", "مد"}},
	} {
		if err := s.UpsertMember(m); err != nil {
			t.Fatalf("seed %s: %v", m.Key, err)
		}
	}
}

func TestMemberRoundTrip(t *testing.T) {
	s := newTestStore(t)
	seedMembers(t, s)

	got, err := s.MemberByKey("mamad")
	if err != nil || got == nil {
		t.Fatalf("by key: %v %v", got, err)
	}
	if got.ChatID != 333 || got.DisplayName != "ممد" || len(got.Aliases) != 2 {
		t.Fatalf("member = %+v", got)
	}

	byChat, err := s.MemberByChatID(222)
	if err != nil || byChat == nil || byChat.Key != "erfan" {
		t.Fatalf("by chat: %v %v", byChat, err)
	}

	if m, err := s.MemberByKey("nobody"); err != nil || m != nil {
		t.Fatalf("absent = %v %v, want nil,nil", m, err)
	}
	if m, err := s.MemberByChatID(999); err != nil || m != nil {
		t.Fatalf("absent chat = %v %v, want nil,nil", m, err)
	}

	all, err := s.Members()
	if err != nil || len(all) != 3 {
		t.Fatalf("members = %d (%v)", len(all), err)
	}
	if all[0].Key != "ali" || all[1].Key != "erfan" || all[2].Key != "mamad" {
		t.Fatalf("order = %v, want sorted by key", all)
	}
}

func TestNetBalanceBothDirections(t *testing.T) {
	s := newTestStore(t)
	seedMembers(t, s)

	// ali paid 500k of the groceries; erfan paid 100k of the taxi.
	if _, err := s.AddEntries([]Entry{
		{Debtor: "erfan", Creditor: "ali", Amount: 500000, Reason: "خرید", CreatedBy: "ali"},
		{Debtor: "mamad", Creditor: "ali", Amount: 100000, Reason: "کرایه", CreatedBy: "ali"},
	}); err != nil {
		t.Fatalf("add: %v", err)
	}

	if n, err := s.NetBalance("erfan", "ali"); err != nil || n != 500000 {
		t.Fatalf("erfan→ali = %d (%v), want 500000", n, err)
	}
	if n, err := s.NetBalance("ali", "erfan"); err != nil || n != -500000 {
		t.Fatalf("ali→erfan = %d (%v), want -500000", n, err)
	}
	if n, err := s.NetBalance("ali", "ali"); err != nil || n != 0 {
		t.Fatalf("self = %d (%v), want 0", n, err)
	}

	bs, err := s.PairBalances("ali")
	if err != nil || len(bs) != 2 {
		t.Fatalf("pairs = %v (%v)", bs, err)
	}
	if bs[0].Debtor != "erfan" || bs[0].Creditor != "ali" || bs[0].Net != 500000 {
		t.Fatalf("pair[0] = %+v, want erfan owes ali 500000", bs[0])
	}
	if bs[1].Debtor != "mamad" || bs[1].Creditor != "ali" || bs[1].Net != 100000 {
		t.Fatalf("pair[1] = %+v, want mamad owes ali 100000", bs[1])
	}
}

// snapshots renders every unordered pair's net so the retention test can prove
// nothing moved.
func snapshots(t *testing.T, s *Store, pairs [][2]string) map[[2]string]int64 {
	t.Helper()
	out := map[[2]string]int64{}
	for _, p := range pairs {
		n, err := s.NetBalance(p[0], p[1])
		if err != nil {
			t.Fatalf("net %v: %v", p, err)
		}
		out[p] = n
	}
	return out
}

func TestRetainPreservesEveryBalance(t *testing.T) {
	s := newTestStore(t)
	seedMembers(t, s)

	old := time.Now().Add(-90 * 24 * time.Hour)
	fresh := time.Now().Add(-1 * time.Hour)
	oldCut := time.Now().Add(-60 * 24 * time.Hour)

	// Same pair in both directions, old and fresh, plus a pair only in the
	// old bucket and a pair only in the fresh bucket.
	add := func(e Entry) {
		if _, err := s.AddEntries([]Entry{e}); err != nil {
			t.Fatalf("add %+v: %v", e, err)
		}
	}
	add(Entry{Debtor: "erfan", Creditor: "ali", Amount: 500000, CreatedBy: "ali", CreatedAt: old})
	add(Entry{Debtor: "ali", Creditor: "erfan", Amount: 200000, CreatedBy: "ali", CreatedAt: old})
	add(Entry{Debtor: "erfan", Creditor: "ali", Amount: 50000, CreatedBy: "ali", CreatedAt: fresh})
	add(Entry{Debtor: "mamad", Creditor: "ali", Amount: 300000, CreatedBy: "ali", CreatedAt: old})
	add(Entry{Debtor: "mamad", Creditor: "erfan", Amount: 70000, CreatedBy: "erfan", CreatedAt: fresh})

	pairs := [][2]string{{"ali", "erfan"}, {"ali", "mamad"}, {"erfan", "mamad"}}
	before := snapshots(t, s, pairs)

	// Sanity: the mixed pair nets 300k (500 old - 200 old + 50 fresh).
	if before[[2]string{"ali", "erfan"}] != -350000 {
		t.Fatalf("pre-retain ali/erfan = %d, want -350000", before[[2]string{"ali", "erfan"}])
	}

	pruned, err := s.Retain(oldCut)
	if err != nil {
		t.Fatalf("retain: %v", err)
	}
	if pruned != 3 {
		t.Fatalf("pruned = %d, want 3", pruned)
	}

	after := snapshots(t, s, pairs)
	for p, want := range before {
		if after[p] != want {
			t.Errorf("pair %v moved: %d → %d", p, want, after[p])
		}
	}

	// History must now only contain the fresh rows.
	hist, err := s.History(0)
	if err != nil || len(hist) != 2 {
		t.Fatalf("history after retain = %d (%v), want 2", len(hist), err)
	}

	// Retaining again with an empty cut is a no-op.
	n, err := s.Retain(oldCut)
	if err != nil || n != 0 {
		t.Fatalf("second retain = %d (%v), want 0", n, err)
	}
}

func TestSettle(t *testing.T) {
	s := newTestStore(t)
	seedMembers(t, s)
	at := time.Now()

	// Already square: no row, returns 0.
	if n, err := s.Settle("ali", "erfan", at); err != nil || n != 0 {
		t.Fatalf("settle square = %d (%v)", n, err)
	}

	if _, err := s.AddEntries([]Entry{
		{Debtor: "erfan", Creditor: "ali", Amount: 500000, CreatedBy: "ali"},
		{Debtor: "ali", Creditor: "erfan", Amount: 120000, CreatedBy: "ali"},
	}); err != nil {
		t.Fatalf("add: %v", err)
	}

	// Net: erfan owes ali 380000.
	n, err := s.Settle("ali", "erfan", at)
	if err != nil || n != 380000 {
		t.Fatalf("settle = %d (%v), want 380000", n, err)
	}
	if got, _ := s.NetBalance("ali", "erfan"); got != 0 {
		t.Fatalf("net after settle = %d, want 0", got)
	}

	// Idempotent: settling again finds nothing outstanding.
	if n, err := s.Settle("ali", "erfan", at); err != nil || n != 0 {
		t.Fatalf("second settle = %d (%v), want 0", n, err)
	}

	// The settlement itself shows up in history with the spec reason.
	hist, err := s.History(10)
	if err != nil || len(hist) == 0 {
		t.Fatalf("history: %v", err)
	}
	if hist[0].Reason != "تسویه" || hist[0].Amount != 380000 {
		t.Fatalf("settlement row = %+v", hist[0])
	}

	// Self-settle is a no-op, never an error.
	if n, err := s.Settle("ali", "ali", at); err != nil || n != 0 {
		t.Fatalf("self settle = %d (%v)", n, err)
	}
}

func TestSettleNegativeNet(t *testing.T) {
	s := newTestStore(t)
	seedMembers(t, s)
	at := time.Now()

	if _, err := s.AddEntries([]Entry{
		{Debtor: "ali", Creditor: "erfan", Amount: 250000, CreatedBy: "ali"},
	}); err != nil {
		t.Fatalf("add: %v", err)
	}
	n, err := s.Settle("ali", "erfan", at)
	if err != nil || n != 250000 {
		t.Fatalf("settle = %d (%v), want 250000", n, err)
	}
	if got, _ := s.NetBalance("ali", "erfan"); got != 0 {
		t.Fatalf("net = %d, want 0", got)
	}
}

func TestAddEntriesRejectsInvalidLines(t *testing.T) {
	s := newTestStore(t)
	seedMembers(t, s)

	if _, err := s.AddEntries([]Entry{{Debtor: "ali", Creditor: "ali", Amount: 100}}); err == nil {
		t.Error("debtor == creditor must fail")
	}
	if _, err := s.AddEntries([]Entry{{Debtor: "ali", Creditor: "erfan", Amount: 0}}); err == nil {
		t.Error("amount 0 must fail")
	}
	if _, err := s.AddEntries(nil); err == nil {
		t.Error("empty batch must fail")
	}
}

func TestConsumeDraftIdempotent(t *testing.T) {
	s := newTestStore(t)
	seedMembers(t, s)

	d := Draft{
		ID: "draft-1", Owner: "ali", ChatID: 111, MessageID: 42,
		Payload: `{"lines":[]}`, CreatedAt: time.Now(),
		ExpiresAt: time.Now().Add(time.Hour),
	}
	if err := s.PutDraft(d); err != nil {
		t.Fatalf("put: %v", err)
	}

	// Wrong owner: not consumed, returns nil.
	if got, err := s.ConsumeDraft("draft-1", "erfan"); err != nil || got != nil {
		t.Fatalf("wrong owner = %v (%v), want nil,nil", got, err)
	}
	// Absent draft: nil, nil.
	if got, err := s.ConsumeDraft("nope", "ali"); err != nil || got != nil {
		t.Fatalf("absent = %v (%v), want nil,nil", got, err)
	}

	first, err := s.ConsumeDraft("draft-1", "ali")
	if err != nil || first == nil {
		t.Fatalf("first consume = %v (%v)", first, err)
	}
	if first.MessageID != 42 || first.Payload != `{"lines":[]}` {
		t.Fatalf("consumed draft = %+v", first)
	}

	// Second press: already consumed, so no double write.
	second, err := s.ConsumeDraft("draft-1", "ali")
	if err != nil || second != nil {
		t.Fatalf("second consume = %v (%v), want nil,nil", second, err)
	}
}

func TestExpireDrafts(t *testing.T) {
	s := newTestStore(t)
	seedMembers(t, s)
	now := time.Now()

	live := Draft{ID: "live", Owner: "ali", ChatID: 1, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	stale := Draft{ID: "stale", Owner: "ali", ChatID: 1, CreatedAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(-time.Minute)}
	for _, d := range []Draft{live, stale} {
		if err := s.PutDraft(d); err != nil {
			t.Fatalf("put %s: %v", d.ID, err)
		}
	}

	n, err := s.ExpireDrafts(now)
	if err != nil || n != 1 {
		t.Fatalf("expire = %d (%v), want 1", n, err)
	}
	if got, err := s.ConsumeDraft("stale", "ali"); err != nil || got != nil {
		t.Fatalf("stale still consumable: %v (%v)", got, err)
	}
	if got, err := s.ConsumeDraft("live", "ali"); err != nil || got == nil {
		t.Fatalf("live must stay consumable: %v (%v)", got, err)
	}
}

func TestUISetGetClear(t *testing.T) {
	s := newTestStore(t)

	uid, state, data, ok, err := s.GetUI(111)
	if err != nil || ok {
		t.Fatalf("empty get = %q %q %q %v %v", uid, state, data, ok, err)
	}

	if err := s.SetUI(111, "ali", "await_amount", "erfan"); err != nil {
		t.Fatalf("set: %v", err)
	}
	uid, state, data, ok, err = s.GetUI(111)
	if err != nil || !ok || uid != "ali" || state != "await_amount" || data != "erfan" {
		t.Fatalf("get = %q %q %q %v %v", uid, state, data, ok, err)
	}

	// Overwrite in place, not as a second row.
	if err := s.SetUI(111, "ali", "idle", ""); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	_, state, _, _, _ = s.GetUI(111)
	if state != "idle" {
		t.Fatalf("state = %q, want idle", state)
	}

	if err := s.ClearUI(111); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if _, _, _, ok, _ := s.GetUI(111); ok {
		t.Fatal("cleared ui still present")
	}
}

func TestHistoryForIsPairScoped(t *testing.T) {
	s := newTestStore(t)
	seedMembers(t, s)

	// ali is party to two rows; erfan↔mamad is a pair ali is not in.
	if _, err := s.AddEntries([]Entry{
		{Debtor: "erfan", Creditor: "ali", Amount: 500000, CreatedBy: "ali"},
		{Debtor: "mamad", Creditor: "ali", Amount: 100000, CreatedBy: "ali"},
		{Debtor: "mamad", Creditor: "erfan", Amount: 70000, CreatedBy: "erfan"},
	}); err != nil {
		t.Fatalf("add: %v", err)
	}

	ali, err := s.HistoryFor("ali", 10)
	if err != nil || len(ali) != 2 {
		t.Fatalf("ali history = %d (%v), want 2", len(ali), err)
	}
	mamad, err := s.HistoryFor("mamad", 10)
	if err != nil || len(mamad) != 2 {
		t.Fatalf("mamad history = %d (%v), want 2", len(mamad), err)
	}
	erfan, err := s.HistoryFor("erfan", 10)
	if err != nil || len(erfan) != 2 {
		t.Fatalf("erfan history = %d (%v), want 2", len(erfan), err)
	}

	if n, err := s.HistoryFor("nobody", 10); err != nil || n != nil {
		t.Fatalf("unknown member history = %v (%v), want none", n, err)
	}

	// The limit still applies.
	if h, err := s.HistoryFor("ali", 1); err != nil || len(h) != 1 {
		t.Fatalf("limited = %d (%v), want 1", len(h), err)
	}
}

// TestMemberCreatedAtIsReal: a zero time.Time reports Unix() == -62135596800
// (year 1), so the "unset" test must look at IsZero rather than at the value.
// Rows already stamped with a pre-1970 date are healed on the next upsert.
func TestMemberCreatedAtIsReal(t *testing.T) {
	s := newTestStore(t)
	seedMembers(t, s)

	ali, err := s.MemberByKey("ali")
	if err != nil || ali == nil {
		t.Fatalf("by key: %v %v", ali, err)
	}
	if !ali.CreatedAt.After(time.Unix(0, 0)) {
		t.Fatalf("created_at = %s, want a real date", ali.CreatedAt)
	}

	// Simulate a row written by the old code, then let an upsert heal it.
	if _, err := s.db.Exec(`UPDATE members SET created_at = -62135596800 WHERE key = 'ali'`); err != nil {
		t.Fatalf("break row: %v", err)
	}
	if err := s.UpsertMember(Member{Key: "ali", ChatID: 111, DisplayName: "علی"}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if ali, err = s.MemberByKey("ali"); err != nil || ali == nil {
		t.Fatalf("re-read: %v %v", ali, err)
	}
	if !ali.CreatedAt.After(time.Unix(0, 0)) {
		t.Fatalf("created_at was not healed: %s", ali.CreatedAt)
	}
}

func TestHistoryOrderAndLimit(t *testing.T) {
	s := newTestStore(t)
	seedMembers(t, s)

	base := time.Now()
	for i := 1; i <= 5; i++ {
		if _, err := s.AddEntries([]Entry{{
			Debtor: "erfan", Creditor: "ali", Amount: int64(i) * 1000,
			CreatedBy: "ali", CreatedAt: base.Add(time.Duration(i) * time.Second),
		}}); err != nil {
			t.Fatalf("add %d: %v", i, err)
		}
	}

	h, err := s.History(0)
	if err != nil || len(h) != 5 {
		t.Fatalf("history default = %d (%v), want 5", len(h), err)
	}
	if h[0].Amount != 5000 || h[4].Amount != 1000 {
		t.Fatalf("order = %v, want newest first", h)
	}

	h, err = s.History(2)
	if err != nil || len(h) != 2 {
		t.Fatalf("history limit = %d (%v), want 2", len(h), err)
	}
}

func TestGroupRoundTrip(t *testing.T) {
	s := newTestStore(t)
	seedMembers(t, s)

	gid, err := s.AddEntries([]Entry{
		{Debtor: "mamad", Creditor: "ali", Amount: 100000, Reason: "کرایه", CreatedBy: "ali"},
		{Debtor: "erfan", Creditor: "ali", Amount: 200000, Reason: "ناهار", CreatedBy: "ali"},
	})
	if err != nil || gid == "" {
		t.Fatalf("add group = %q (%v)", gid, err)
	}

	rows, err := s.EntriesInGroup(gid)
	if err != nil || len(rows) != 2 {
		t.Fatalf("group = %d (%v), want 2", len(rows), err)
	}
	for _, r := range rows {
		if r.GroupID != gid {
			t.Fatalf("entry group = %q, want %q", r.GroupID, gid)
		}
	}
}

// TestUpsertDoesNotOverwriteEditedCard: members.json only seeds a card while
// the database has none, so a card the member corrected in the bot survives
// every restart.
func TestUpsertDoesNotOverwriteEditedCard(t *testing.T) {
	s := newTestStore(t)

	seed := Member{Key: "erfan", ChatID: 222, DisplayName: "عرفان",
		Card: "6037991111111111", CardStatus: "needs_review", Aliases: []string{"اشک"}}
	if err := s.UpsertMember(seed); err != nil {
		t.Fatalf("seed: %v", err)
	}
	m, _ := s.MemberByKey("erfan")
	if m.Card != seed.Card || m.CardStatus != "needs_review" {
		t.Fatalf("first upsert should seed the card: %+v", m)
	}

	if err := s.SetCard("erfan", "6037991234567893"); err != nil {
		t.Fatalf("set card: %v", err)
	}
	m, _ = s.MemberByKey("erfan")
	if m.Card != "6037991234567893" || m.CardStatus != "ok" {
		t.Fatalf("SetCard should store the card and clear needs_review: %+v", m)
	}

	// A reboot re-reads members.json: identity may change, the card must not.
	seed.DisplayName = "عرفان ج"
	seed.ChatID = 999
	if err := s.UpsertMember(seed); err != nil {
		t.Fatalf("reseed: %v", err)
	}
	m, _ = s.MemberByKey("erfan")
	if m.Card != "6037991234567893" || m.CardStatus != "ok" {
		t.Fatalf("members.json overwrote the edited card: %+v", m)
	}
	if m.DisplayName != "عرفان ج" || m.ChatID != 999 {
		t.Fatalf("identity fields should still follow members.json: %+v", m)
	}

	// A member without any card is seeded when the file finally has one.
	if err := s.UpsertMember(Member{Key: "mamad", ChatID: 333, DisplayName: "ممد", CardStatus: "missing"}); err != nil {
		t.Fatalf("mamad: %v", err)
	}
	if err := s.UpsertMember(Member{Key: "mamad", ChatID: 333, DisplayName: "ممد", Card: "6104330000000003"}); err != nil {
		t.Fatalf("mamad reseed: %v", err)
	}
	if m, _ = s.MemberByKey("mamad"); m.Card != "6104330000000003" || m.CardStatus != "ok" {
		t.Fatalf("empty card should be seeded from the file: %+v", m)
	}

	if err := s.SetCard("nobody", "1"); err != ErrNotFound {
		t.Fatalf("SetCard unknown = %v, want ErrNotFound", err)
	}
}

func TestDeleteGroupIsCreatorOnlyAndAtomic(t *testing.T) {
	s := newTestStore(t)
	seedMembers(t, s)

	gid, err := s.AddEntries([]Entry{
		{Debtor: "mamad", Creditor: "ali", Amount: 100000, Reason: "کرایه", CreatedBy: "ali"},
		{Debtor: "erfan", Creditor: "ali", Amount: 200000, Reason: "کرایه", CreatedBy: "ali"},
	})
	if err != nil {
		t.Fatalf("add: %v", err)
	}

	if _, err := s.DeleteGroup(gid, "erfan"); err != ErrForbidden {
		t.Fatalf("other member delete = %v, want ErrForbidden", err)
	}
	if rows, _ := s.EntriesInGroup(gid); len(rows) != 2 {
		t.Fatalf("forbidden delete removed rows: %d left", len(rows))
	}

	del, err := s.DeleteGroup(gid, "ali")
	if err != nil || len(del) != 2 {
		t.Fatalf("creator delete = %d (%v)", len(del), err)
	}
	if n, _ := s.NetBalance("ali", "erfan"); n != 0 {
		t.Fatalf("net after undo = %d, want 0", n)
	}
	if _, err := s.DeleteGroup(gid, "ali"); err != ErrNotFound {
		t.Fatalf("second delete = %v, want ErrNotFound", err)
	}
	if _, err := s.DeleteGroup("no-such-group", "ali"); err != ErrNotFound {
		t.Fatalf("unknown group = %v, want ErrNotFound", err)
	}
}

func TestSettleExpected(t *testing.T) {
	s := newTestStore(t)
	seedMembers(t, s)
	at := time.Now()

	if _, err := s.AddEntries([]Entry{
		{Debtor: "erfan", Creditor: "ali", Amount: 500000, CreatedBy: "ali"},
		{Debtor: "ali", Creditor: "mamad", Amount: 70000, CreatedBy: "ali"},
	}); err != nil {
		t.Fatalf("add: %v", err)
	}

	// A stale expectation settles nothing at all, for any pair.
	_, _, err := s.SettleExpected("ali", map[string]int64{"erfan": -500000, "mamad": 1}, at)
	if err != ErrNetChanged {
		t.Fatalf("stale settle = %v, want ErrNetChanged", err)
	}
	if n, _ := s.NetBalance("ali", "erfan"); n != -500000 {
		t.Fatalf("a failed settle changed erfan's net to %d", n)
	}

	gid, settled, err := s.SettleExpected("ali", map[string]int64{"erfan": -500000, "mamad": 70000}, at)
	if err != nil || gid == "" || len(settled) != 2 {
		t.Fatalf("settle = %q %v (%v)", gid, settled, err)
	}
	for _, other := range []string{"erfan", "mamad"} {
		if n, _ := s.NetBalance("ali", other); n != 0 {
			t.Fatalf("net with %s = %d, want 0", other, n)
		}
	}
	rows, _ := s.EntriesInGroup(gid)
	if len(rows) != 2 || rows[0].Reason != SettleReason {
		t.Fatalf("settlement group = %+v", rows)
	}

	// One undo reverts the whole confirmation.
	if _, err := s.DeleteGroup(gid, "ali"); err != nil {
		t.Fatalf("undo settle: %v", err)
	}
	if n, _ := s.NetBalance("ali", "erfan"); n != -500000 {
		t.Fatalf("net after undo = %d, want -500000", n)
	}

	if _, _, err := s.SettleExpected("ali", map[string]int64{"erfan": 0}, at); err != ErrNotFound {
		t.Fatalf("nothing to settle = %v, want ErrNotFound", err)
	}
}

func TestHistoryBetweenAndCarry(t *testing.T) {
	s := newTestStore(t)
	seedMembers(t, s)

	old := time.Now().Add(-100 * 24 * time.Hour)
	for _, e := range []Entry{
		{Debtor: "erfan", Creditor: "ali", Amount: 1000, CreatedBy: "ali", CreatedAt: old},
		{Debtor: "erfan", Creditor: "ali", Amount: 2000, CreatedBy: "ali"},
		{Debtor: "ali", Creditor: "erfan", Amount: 500, CreatedBy: "erfan"},
		{Debtor: "mamad", Creditor: "ali", Amount: 9000, CreatedBy: "ali"},
		{Debtor: "mamad", Creditor: "erfan", Amount: 7000, CreatedBy: "erfan"},
	} {
		if _, err := s.AddEntries([]Entry{e}); err != nil {
			t.Fatalf("add: %v", err)
		}
	}

	h, err := s.HistoryBetween("ali", "erfan", 10)
	if err != nil || len(h) != 3 {
		t.Fatalf("between = %d (%v), want 3", len(h), err)
	}
	for _, e := range h {
		if e.Debtor == "mamad" || e.Creditor == "mamad" {
			t.Fatalf("third member leaked into the pair history: %+v", e)
		}
	}

	if _, err := s.Retain(time.Now().Add(-60 * 24 * time.Hour)); err != nil {
		t.Fatalf("retain: %v", err)
	}
	carry, err := s.PairCarry("erfan", "ali")
	if err != nil || carry != 1000 {
		t.Fatalf("carry = %d (%v), want 1000 (erfan owes ali)", carry, err)
	}
	if c, _ := s.PairCarry("ali", "erfan"); c != -1000 {
		t.Fatalf("reverse carry = %d, want -1000", c)
	}
}
