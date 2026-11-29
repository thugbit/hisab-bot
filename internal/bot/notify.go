package bot

import (
	"context"
	"strings"

	"github.com/thugbit/hisab-bot/internal/money"
	"github.com/thugbit/hisab-bot/internal/store"
	"github.com/thugbit/hisab-bot/internal/telegram"
)

// push delivers a message the user did not ask for: a notification, a
// reminder. It edits the chat's single screen only when no confirmation card
// is live, so a broadcast can never hide a card somebody was about to press.
func (b *Bot) push(ctx context.Context, chatID int64, key, text string, kb [][]telegram.InlineKeyboardButton) {
	st := b.uiLoad(chatID)
	if st.Pending == "" {
		b.renderSt(ctx, chatID, key, st, text, kb)
		return
	}
	if _, err := b.tc.SendMessage(ctx, chatID, text, kb); err != nil {
		b.log.Warn("push send failed", "chat", chatID, "err", err.Error())
	}
}

// notifyEntries tells every party other than the creator, each in their own
// chat. Every message shows only that person's own balance — pair scoping
// holds even for somebody else's entry.
func (b *Bot) notifyEntries(ctx context.Context, creator, groupID string, entries []store.Entry) {
	seen := map[string]bool{}
	var others []string
	for _, e := range entries {
		for _, k := range []string{e.Debtor, e.Creditor} {
			if k != creator && !seen[k] {
				seen[k] = true
				others = append(others, k)
			}
		}
	}
	b.log.Info("notifying counterparties", "group", groupID, "creator", creator, "count", len(others))

	for _, k := range others {
		m := b.memberByKey(k)
		if m == nil {
			continue
		}
		var sb strings.Builder
		sb.WriteString("🔔 " + b.displayName(creator) + " یک حساب ثبت کرد:\n\n")
		for _, e := range entries {
			if e.Debtor != k && e.Creditor != k {
				continue
			}
			sb.WriteString("• " + b.entryLine(e, k) + "\n")
		}
		sb.WriteString(b.tailWith(k, creator))
		b.push(ctx, m.ChatID, k, sb.String(), homeKeyboard())
	}
}

// notifySettle reports a settlement to the other side only, with that pair's
// own amount rather than the batch total.
func (b *Bot) notifySettle(ctx context.Context, me string, paid map[string]int64) {
	for other, amt := range paid {
		m := b.memberByKey(other)
		if m == nil {
			continue
		}
		text := "✅ " + b.displayName(me) + " تسویه کرد.\n\n" +
			b.displayName(me) + " " + money.Toman(amt) + " پرداخت؛ حساب شما صفر شد.\n\n" +
			"در تاریخچه با عنوان «تسویه» ثبت شد."
		b.push(ctx, m.ChatID, other, text, homeKeyboard())
	}
}

// tailWith is the one-line standing balance between me and other.
func (b *Bot) tailWith(me, other string) string {
	n, err := b.st.NetBalance(me, other)
	if err != nil {
		return ""
	}
	name := b.displayName(other)
	switch {
	case n > 0:
		return "\nماندهٔ تو به " + name + ": " + money.Toman(n) + " بدهکاری"
	case n < 0:
		return "\nماندهٔ تو با " + name + ": " + money.Toman(-n) + " طلبکاری"
	default:
		return "\nحساب تو با " + name + " صفر شد."
	}
}

// doneAddText is the success screen right after a confirmation.
func (b *Bot) doneAddText(me string, entries []store.Entry) string {
	var sb strings.Builder
	sb.WriteString("✅ ثبت شد.\n\n")
	seen := map[string]bool{}
	var others []string
	for _, e := range entries {
		sb.WriteString("• " + b.entryLine(e, me) + "\n")
		other := e.Creditor
		if other == me {
			other = e.Debtor
		}
		if !seen[other] {
			seen[other] = true
			others = append(others, other)
		}
	}
	sb.WriteString("\n")
	for i, other := range others {
		if i > 0 {
			sb.WriteString("\n")
		}
		sb.WriteString(b.tailWith(me, other))
	}
	return sb.String()
}
