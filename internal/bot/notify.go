package bot

import (
	"context"
	"strings"

	"github.com/thugbit/hisab-bot/internal/money"
	"github.com/thugbit/hisab-bot/internal/store"
)

// Notifications (§10) reach the other party as a banner on top of their main
// menu. If they are idle the menu is pushed as a brand-new message (their
// phone rings and their chat still holds a single bot message); if they are in
// the middle of something the banner waits in their ui_state for the next menu.

// notify delivers a banner to member key on that member's own chat queue, so
// it can never interleave with whatever they are doing.
func (b *Bot) notify(ctx context.Context, key, banner string) {
	to := b.memberByKey(key)
	if to == nil {
		return
	}
	b.enqueue(to.ChatID, func() { b.deliverBanner(ctx, key, banner) })
}

func (b *Bot) deliverBanner(ctx context.Context, key, banner string) {
	m, err := b.st.MemberByKey(key)
	if err != nil || m == nil {
		return
	}
	b.withState(m, func(st *uiState) {
		b.queueBanner(st, banner)
		if b.busy(m, st) {
			return
		}
		b.takeOver(ctx, m, st, scHome)
		b.showFresh(ctx, m, st)
	})
}

// takeOver clears an idle chat's leftovers (spent card, abandoned flow, the
// user's own pending texts) so a pushed screen starts from a clean slate.
func (b *Bot) takeOver(ctx context.Context, m *store.Member, st *uiState, screen string) {
	b.spend(m, st)
	b.dropUsers(ctx, m.ChatID, st, 0)
	st.Screen, st.Arg, st.Flow, st.Err, st.Hint = screen, "", nil, "", ""
}

// queueBanner appends a banner, dropping the oldest beyond the cap.
func (b *Bot) queueBanner(st *uiState, banner string) {
	st.Banners = append(st.Banners, banner)
	if n := len(st.Banners); n > maxBanners {
		st.Banners = st.Banners[n-maxBanners:]
	}
}

// who is the creator's name as the recipient reads it.
func (b *Bot) who(key string) string { return esc(b.displayName(key)) }

// clause describes one entry from the recipient's side:
// «تو ۲۰۰٬۰۰۰ بهش بدهکار شدی (بستنی)» or «۲۰۰٬۰۰۰ بهت بدهکار شد (بستنی)».
func (b *Bot) clause(e store.Entry, rec string) string {
	tag := ""
	if e.Reason != "" && e.Reason != dashReason {
		tag = " (" + esc(e.Reason) + ")"
	}
	if e.Debtor == rec {
		return "تو " + money.Format(e.Amount) + " بهش بدهکار شدی" + tag
	}
	return money.Format(e.Amount) + " بهت بدهکار شد" + tag
}

// recipients lists every member other than creator that the entries touch, in
// first-appearance order.
func recipients(creator string, es []store.Entry) []string {
	seen := map[string]bool{creator: true}
	var out []string
	for _, e := range es {
		for _, k := range []string{e.Debtor, e.Creditor} {
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	return out
}

// clausesFor joins the clauses of the entries that involve rec.
func (b *Bot) clausesFor(es []store.Entry, rec string) string {
	var parts []string
	for _, e := range es {
		if e.Debtor == rec || e.Creditor == rec {
			parts = append(parts, b.clause(e, rec))
		}
	}
	return strings.Join(parts, "؛ ")
}

// notifyAdded: «🛎 علی ثبت کرد: تو ۲۰۰٬۰۰۰ بهش بدهکار شدی (بستنی)».
// Each recipient only ever reads lines of their own pair with the creator.
func (b *Bot) notifyAdded(ctx context.Context, creator string, es []store.Entry) {
	for _, rec := range recipients(creator, es) {
		b.notify(ctx, rec, glyphBanner+" "+b.who(creator)+" ثبت کرد: "+b.clausesFor(es, rec))
	}
}

// notifyUndone tells the other party what was taken back.
func (b *Bot) notifyUndone(ctx context.Context, creator string, es []store.Entry) {
	for _, rec := range recipients(creator, es) {
		if len(es) > 0 && es[0].Reason == store.SettleReason {
			b.notify(ctx, rec, glyphBanner+" "+b.who(creator)+" تسویه‌ی قبلی رو لغو کرد؛ حساب شما برگشت به قبل")
			continue
		}
		b.notify(ctx, rec, glyphBanner+" "+b.who(creator)+" این ثبت رو لغو کرد: "+b.clausesFor(es, rec))
	}
}

// notifySettled: «🛎 علی حسابش رو با تو تسویه کرد (۱۰۰٬۰۰۰ تومان)». settled
// maps each other member to the signed net that was zeroed.
func (b *Bot) notifySettled(ctx context.Context, creator string, settled map[string]int64) {
	for rec, n := range settled {
		b.notify(ctx, rec, glyphBanner+" "+b.who(creator)+" حسابش رو با تو تسویه کرد ("+money.Toman(abs64(n))+")")
	}
}

// ---- weekly reminder ----

// deliverReminder shows the Friday reminder to key: it replaces an idle
// member's screen and waits as a banner for a busy one. Members who owe
// nobody get nothing.
func (b *Bot) deliverReminder(ctx context.Context, key string) {
	m, err := b.st.MemberByKey(key)
	if err != nil || m == nil {
		return
	}
	debts := b.debtsOf(key)
	if len(debts) == 0 {
		return
	}
	b.withState(m, func(st *uiState) {
		if b.busy(m, st) {
			var parts []string
			for _, d := range debts {
				parts = append(parts, "به "+esc(d.to.DisplayName)+" "+money.Toman(d.amount))
			}
			b.queueBanner(st, title(glyphReminder, nameReminder)+": "+strings.Join(parts, " و ")+" بدهکاری")
			return
		}
		b.takeOver(ctx, m, st, scRem)
		b.showFresh(ctx, m, st)
	})
}
