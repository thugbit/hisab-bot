package bot

import (
	"context"
	"errors"
	"fmt"

	"github.com/thugbit/hisab-bot/internal/money"
	"github.com/thugbit/hisab-bot/internal/store"
)

// commitAdd writes a confirmed card in one transaction, then does the §5 end:
// toast «ثبت شد ✅», T1 and C1 deleted, a fresh main menu with the undo button.
func (b *Bot) commitAdd(ctx context.Context, m *store.Member, st *uiState, p *payload, cb *cbCtx) {
	// Re-check after the round trip through storage: the member table or the
	// limits may have changed since the card was minted.
	if err := b.checkLines(p.Lines, m.Key); err != nil {
		b.log.Warn("stored lines rejected", "member", m.Key, "err", err.Error())
		cb.say("⛔️ این حساب قابل ثبت نیست")
		b.toHome(ctx, m, st, true)
		return
	}
	now := b.now()
	entries := make([]store.Entry, 0, len(p.Lines))
	for _, l := range p.Lines {
		entries = append(entries, store.Entry{
			Debtor: l.D, Creditor: l.C, Amount: l.A, Reason: l.R,
			CreatedBy: m.Key, CreatedAt: now,
		})
	}
	gid, err := b.st.AddEntries(entries)
	if err != nil {
		b.log.Error("add entries failed", "err", err.Error())
		cb.say("ثبت نشد؛ دوباره امتحان کن")
		b.toHome(ctx, m, st, true)
		return
	}
	b.log.Info("entries added", "member", m.Key, "group", gid, "lines", len(entries))
	cb.say("ثبت شد ✅")

	st.Undo = &undoWin{Group: gid, Until: now.Add(undoWindow).Unix()}
	b.toHome(ctx, m, st, true)
	b.notifyAdded(ctx, m.Key, entries)
}

// commitSettle zeroes the pairs the card showed, in one transaction. If a net
// moved since the card was drawn nothing is settled: the user confirmed one
// number and must not silently get another.
func (b *Bot) commitSettle(ctx context.Context, m *store.Member, st *uiState, p *payload, cb *cbCtx) {
	expected := map[string]int64{}
	for k, n := range p.Settle {
		if !b.isOther(m.Key, k) {
			b.log.Warn("settle with a bad member", "member", m.Key)
			cb.say("⛔️ نامعتبر")
			b.toHome(ctx, m, st, true)
			return
		}
		expected[k] = n
	}
	now := b.now()
	gid, settled, err := b.st.SettleExpected(m.Key, expected, now)
	switch {
	case errors.Is(err, store.ErrNetChanged):
		cb.say("حساب تغییر کرده؛ دوباره بررسی کن")
		b.toHome(ctx, m, st, true)
		return
	case errors.Is(err, store.ErrNotFound):
		cb.say("حسابی بین شما باز نیست ✅")
		b.toHome(ctx, m, st, true)
		return
	case err != nil:
		b.log.Error("settle failed", "err", err.Error())
		cb.say("ثبت نشد؛ دوباره امتحان کن")
		b.toHome(ctx, m, st, true)
		return
	}
	b.log.Info("settled", "member", m.Key, "group", gid, "pairs", len(settled))
	cb.say("تسویه شد ✅")

	st.Undo = &undoWin{Group: gid, Until: now.Add(undoWindow).Unix()}
	b.toHome(ctx, m, st, true)
	b.notifySettled(ctx, m.Key, settled)
}

// onUndo takes back the creator's last confirmation (§9). Four independent
// checks hold it: the press must match the state's own undo window, the
// window must be open, and the store only deletes a group the member created.
func (b *Bot) onUndo(ctx context.Context, m *store.Member, st *uiState, group string, cb *cbCtx) {
	u := st.Undo
	st.Undo = nil
	if u == nil || u.Group != group || b.now().Unix() >= u.Until {
		cb.say("دیگه قابل لغو نیست")
		b.show(ctx, m, st)
		return
	}
	deleted, err := b.st.DeleteGroup(group, m.Key)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) && !errors.Is(err, store.ErrForbidden) {
			b.log.Error("undo failed", "err", err.Error())
		}
		cb.say("لغو نشد")
		b.show(ctx, m, st)
		return
	}
	b.log.Info("entries undone", "member", m.Key, "group", group, "lines", len(deleted))
	cb.say("↩️ لغو شد")
	b.show(ctx, m, st)
	b.notifyUndone(ctx, m.Key, deleted)
}

// ---- validation, so the bot never trusts the parser or a stored draft blindly ----

func (b *Bot) checkLines(lines []plLine, me string) error {
	if len(lines) == 0 {
		return errors.New("no lines")
	}
	for _, l := range lines {
		if err := b.checkLine(l.D, l.C, l.A, me); err != nil {
			return err
		}
	}
	return nil
}

// checkLine enforces §3 and §4 on one line: both parties are members, one of
// them is me (pair scoping), no self-debt, an amount in range.
func (b *Bot) checkLine(debtor, creditor string, amount int64, me string) error {
	if debtor == "" || creditor == "" {
		return errors.New("missing party")
	}
	if debtor == creditor {
		return errors.New("self debt")
	}
	if amount <= 0 {
		return errors.New("non-positive amount")
	}
	if max := b.maxAmount(); amount > max {
		return fmt.Errorf("amount %d above limit %d", amount, max)
	}
	if b.memberByKey(debtor) == nil || b.memberByKey(creditor) == nil {
		return errors.New("unknown party")
	}
	if debtor != me && creditor != me {
		return fmt.Errorf("pair outside %s's scope", me)
	}
	return nil
}

func (b *Bot) maxAmount() int64 {
	if b.cfg.Parser.MaxAmount > 0 {
		return b.cfg.Parser.MaxAmount
	}
	return money.DefaultMaxAmount
}
