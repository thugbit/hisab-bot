package bot

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/thugbit/hisab-bot/internal/money"
	"github.com/thugbit/hisab-bot/internal/parser"
	"github.com/thugbit/hisab-bot/internal/store"
	"github.com/thugbit/hisab-bot/internal/telegram"
)

// onMessage handles one private message, already serialised on its chat.
// Identity comes from the Telegram user id, never from the text; the order of
// the gates is: member, rate limit, kind of message.
func (b *Bot) onMessage(ctx context.Context, msg *telegram.Message) {
	chatID := msg.Chat.ID
	m, err := b.st.MemberByChatID(msg.From.ID)
	if err != nil {
		b.log.Error("member lookup failed", "chat", chatID, "err", err.Error())
		return
	}
	if m == nil || m.ChatID != chatID {
		b.refuse(ctx, chatID, msg.From.ID)
		return
	}

	if !b.rl.allow(chatID, b.now()) {
		// Over quota: the message just disappears, no reply to feed a flood.
		b.log.Debug("rate limited", "member", m.Key)
		b.del(ctx, chatID, msg.MessageID)
		return
	}

	text := strings.TrimSpace(msg.Text)
	if text == "" {
		b.onNonText(ctx, m, msg)
		return
	}

	// Info-level logs carry the length only; the text itself (which may be a
	// card number on the settings screen) never reaches the log at all there.
	b.log.Info("message", "member", m.Key, "runes", len([]rune(text)))

	stop := b.typing(ctx, chatID)
	defer stop()

	if strings.HasPrefix(text, "/") {
		b.onCommand(ctx, m, msg, text)
		return
	}
	b.withState(m, func(st *uiState) { b.onText(ctx, m, st, msg, text) })
}

// refuse answers a non-member, at most once per user per Tehran day.
func (b *Bot) refuse(ctx context.Context, chatID, userID int64) {
	day := dayKey(b.now().In(b.cfg.Location))
	if last, ok := b.denied.Load(userID); ok && last.(int) == day {
		return
	}
	b.denied.Store(userID, day)
	b.log.Info("refused non-member", "user", userID)
	if _, err := b.tc.SendMessage(ctx, chatID, "⛔️ دسترسی نداری", nil); err != nil {
		b.log.Debug("refusal send failed", "err", err.Error())
	}
}

// typing shows «typing…» right away and refreshes it every few seconds until
// the returned stop is called (the caller defers it until the reply is out).
func (b *Bot) typing(ctx context.Context, chatID int64) (stop func()) {
	send := func() {
		if err := b.tc.SendChatAction(ctx, chatID, "typing"); err != nil {
			b.log.Debug("typing failed", "err", err.Error())
		}
	}
	send()

	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		t := time.NewTicker(b.typingEvery)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-t.C:
				send()
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(done)
			wg.Wait()
		})
	}
}

// onNonText deletes a sticker, photo or voice note and puts the current screen
// back; the first one of the session also gets a one-line hint (§5 rule 7).
func (b *Bot) onNonText(ctx context.Context, m *store.Member, msg *telegram.Message) {
	b.del(ctx, m.ChatID, msg.MessageID)
	prefix := ""
	if _, seen := b.hinted.LoadOrStore(m.ChatID, struct{}{}); !seen {
		prefix = "<i>فقط متن 🙂</i>"
	}
	b.withState(m, func(st *uiState) { b.reshow(ctx, m, st, prefix) })
}

// onCommand handles /start and /menu: the command message is deleted and the
// main menu shown. Any other command is deleted and ignored.
func (b *Bot) onCommand(ctx context.Context, m *store.Member, msg *telegram.Message, text string) {
	head := strings.ToLower(strings.Fields(text)[0])
	if at := strings.Index(head, "@"); at > 0 {
		head = head[:at]
	}
	b.del(ctx, m.ChatID, msg.MessageID)
	b.withState(m, func(st *uiState) {
		b.touch(st)
		if head != "/start" && head != "/menu" {
			b.reshow(ctx, m, st, "")
			return
		}
		st.Undo = nil
		b.toHome(ctx, m, st, false)
	})
}

// onText routes typed text: an input prompt consumes it, anything else is a
// quick-entry sentence for the parser.
func (b *Bot) onText(ctx context.Context, m *store.Member, st *uiState, msg *telegram.Message, text string) {
	b.touch(st)
	switch {
	case st.Screen == scSetCard:
		b.onCardInput(ctx, m, st, msg, text)
	case st.Screen == scAddAmount && st.Flow != nil:
		b.onAmountInput(ctx, m, st, msg, text)
	case st.Screen == scAddReason && st.Flow != nil:
		b.onReasonInput(ctx, m, st, msg, text)
	default:
		b.onFreeText(ctx, m, st, msg, text)
	}
}

// onFreeText is Rule 2: the user's text T stays visible while a card (C1, U1
// or a clarification) is pending; a new text retires everything before it.
func (b *Bot) onFreeText(ctx context.Context, m *store.Member, st *uiState, msg *telegram.Message, text string) {
	b.log.Debug("free text", "member", m.Key, "text", text)

	st.Undo = nil
	b.spend(m, st)
	b.dropUsers(ctx, m.ChatID, st, msg.MessageID) // the previous T (an edit keeps its own id)
	st.Flow, st.Arg, st.Err, st.Hint = nil, "", "", ""
	st.Users = []int64{msg.MessageID}

	res := parser.Parse(text, m.Key, b.members(), b.cfg.Parser)
	switch res.Status {
	case parser.Understood:
		if res.Intent == parser.IntentSettle {
			b.textSettle(ctx, m, st, res)
		} else {
			b.textAdd(ctx, m, st, res)
		}
	case parser.Clarify:
		b.textClarify(ctx, m, st, res)
	default:
		b.cardUnint(ctx, m, st, res.Hint)
	}
}

// cardUnint sends U1 «🤔 متوجه نشدم» with the parser's specific hint.
func (b *Bot) cardUnint(ctx context.Context, m *store.Member, st *uiState, hint string) {
	st.Screen, st.Hint = scUnint, unintText(hint)
	b.showFresh(ctx, m, st)
}

// cardNote sends a short notice with only «🏠 منوی اصلی», keeping T1.
func (b *Bot) cardNote(ctx context.Context, m *store.Member, st *uiState, text string) {
	st.Screen, st.Hint = scNote, text
	b.showFresh(ctx, m, st)
}

// cardDraft mints a draft for p and shows its card as a fresh message below T1.
func (b *Bot) cardDraft(ctx context.Context, m *store.Member, st *uiState, screen string, p payload) {
	id, err := b.putDraft(m.Key, m.ChatID, p)
	if err != nil {
		b.log.Error("draft failed", "err", err.Error())
		b.cardUnint(ctx, m, st, "خطای داخلی؛ دوباره بنویس")
		return
	}
	st.Pending, st.Screen = id, screen
	b.showFresh(ctx, m, st)
}

func (b *Bot) textAdd(ctx context.Context, m *store.Member, st *uiState, res parser.Result) {
	p := payloadFromResult(res)
	if err := b.checkLines(p.Lines, m.Key); err != nil {
		b.log.Warn("rejected parsed lines", "member", m.Key, "err", err.Error())
		b.cardUnint(ctx, m, st, "این حساب قابل ثبت نیست")
		return
	}
	b.cardDraft(ctx, m, st, scConf, p)
}

// textSettle turns «با ممد تسویه کردم» into a settlement card showing the
// current net, keeping only pairs the sender really has.
func (b *Bot) textSettle(ctx context.Context, m *store.Member, st *uiState, res parser.Result) {
	want := res.Settle
	if res.SettleAll {
		want = nil
		for _, o := range b.others(m.Key) {
			want = append(want, o.Key)
		}
	}
	nets := b.openNets(m.Key, want)
	if len(nets) == 0 {
		if res.SettleAll {
			b.cardNote(ctx, m, st, "حسابی باز نیست ✅")
		} else {
			b.cardNote(ctx, m, st, "حسابی بین شما باز نیست ✅")
		}
		return
	}
	b.cardDraft(ctx, m, st, scConf, payload{Kind: kindSettle, Settle: nets})
}

// openNets returns the signed net of every listed member with a non-zero
// balance against me. Unknown keys and myself are dropped (fail closed).
func (b *Bot) openNets(me string, keys []string) map[string]int64 {
	out := map[string]int64{}
	for _, k := range keys {
		if !b.isOther(me, k) {
			continue
		}
		n, err := b.st.NetBalance(me, k)
		if err != nil || n == 0 {
			continue
		}
		out[k] = n
	}
	return out
}

// textClarify turns a parser clarification into a card of 2–3 buttons.
func (b *Bot) textClarify(ctx context.Context, m *store.Member, st *uiState, res parser.Result) {
	c := res.Clarify
	if c == nil {
		b.cardUnint(ctx, m, st, "")
		return
	}
	keys := c.Keys(b.members())
	cd := &clarData{Case: c.Case, Keys: keys, Amount: c.Amount, Small: c.SmallValue, IOwe: c.IOwe,
		Reason: c.Reason, Opts: c.Options, Dir: c.Direction}

	switch c.Case {
	case parser.CaseSettleNoMember:
		cd.Keys = nil
		for _, o := range b.others(m.Key) {
			if n, err := b.st.NetBalance(m.Key, o.Key); err == nil && n != 0 {
				cd.Keys = append(cd.Keys, o.Key)
			}
		}
		if len(cd.Keys) == 0 {
			b.cardNote(ctx, m, st, "حسابی باز نیست ✅")
			return
		}
	case parser.CaseAmbiguousMember:
		if len(keys) != 1 || c.Amount <= 0 {
			b.cardUnint(ctx, m, st, "")
			return
		}
	case parser.CaseSplitAmongList:
		if len(keys) < 2 || c.Amount <= 0 {
			b.cardUnint(ctx, m, st, "")
			return
		}
	case parser.CaseSmallToman:
		if len(keys) != 1 || c.SmallValue <= 0 {
			// Nobody (or several people) named: the direction cannot be asked.
			b.cardUnint(ctx, m, st, "اسم طرف حساب رو هم بنویس")
			return
		}
	default:
		b.cardUnint(ctx, m, st, "")
		return
	}
	for _, k := range cd.Keys {
		if !b.isOther(m.Key, k) {
			b.cardUnint(ctx, m, st, "")
			return
		}
	}
	b.cardDraft(ctx, m, st, scClar, payload{Kind: kindClar, Clar: cd})
}

// ---- settings: change my card (§6.3.4) ----

// onCardInput reads the typed card number. The user's reply is deleted at
// once; a mistake is reported inside the same prompt message.
func (b *Bot) onCardInput(ctx context.Context, m *store.Member, st *uiState, msg *telegram.Message, text string) {
	b.del(ctx, m.ChatID, msg.MessageID)
	card, err := money.ValidateCard(text)
	if err != nil {
		switch {
		case errors.Is(err, money.ErrCardChars):
			st.Err = "شماره کارت فقط باید عدد باشه"
		case errors.Is(err, money.ErrCardLuhn):
			st.Err = "این شماره کارت معتبر نیست؛ یه بار دیگه دقیق چکش کن"
		default:
			st.Err = "شماره کارت باید ۱۶ رقم باشه"
		}
		b.show(ctx, m, st)
		return
	}
	if err := b.st.SetCard(m.Key, card); err != nil {
		b.log.Error("set card failed", "member", m.Key, "err", err.Error())
		st.Err = "ذخیره نشد؛ دوباره امتحان کن"
		b.show(ctx, m, st)
		return
	}
	b.refreshTable()
	b.log.Info("card changed", "member", m.Key)
	st.Err = ""
	st.Screen, st.Hint = scSet, "✅ شماره کارتت ذخیره شد"
	b.show(ctx, m, st)
}
