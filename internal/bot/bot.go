package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/thugbit/hisab-bot/internal/logx"
	"github.com/thugbit/hisab-bot/internal/parser"
	"github.com/thugbit/hisab-bot/internal/store"
	"github.com/thugbit/hisab-bot/internal/telegram"
)

// Bot is the running process: one Telegram client, one store and the
// immutable member table they both read.
type Bot struct {
	cfg Config
	tc  *telegram.Client
	st  *store.Store
	log *slog.Logger
	lw  *logx.Writer

	mu    sync.RWMutex
	table []store.Member  // members sorted by key
	pmem  *parser.Members // parser-side view of the same table
	rl    *limiter
	now   func() time.Time

	// Per-chat serialisation (§5 rule 5): updates of one chat run one at a
	// time in arrival order, different chats run concurrently.
	qmu    sync.Mutex
	queues map[int64]*chatQueue
	wg     sync.WaitGroup

	denied sync.Map // user id -> day key of the last «دسترسی نداری»
	hinted sync.Map // chat id -> struct{}: «فقط متن» already shown this session

	typingEvery time.Duration // how often the «typing…» indicator is refreshed
	announceGap time.Duration // pause between Telegram calls while announcing
	floodUnit   time.Duration // one second of Telegram's retry_after (tests shrink it)

	// schedule bookkeeping, written only by the scheduler goroutine
	schedMu         sync.Mutex
	lastSweepDay    int
	lastReminderDay int       // in-memory twin of the persisted metaReminderDay
	lastRefresh     time.Time // when the 48-hour refresh last looked at every chat
}

// membersFile mirrors members.example.json exactly.
type membersFile struct {
	Members []memberJSON `json:"members"`
}

type memberJSON struct {
	Key             string   `json:"key"`
	TelegramID      int64    `json:"telegram_id"`
	DisplayName     string   `json:"display_name"`
	Aliases         []string `json:"aliases"`
	CardNumber      string   `json:"card_number"`
	CardNeedsReview bool     `json:"card_needs_review"`
}

// New opens the database, loads members.json and starts the log. Everything
// that can be misconfigured is checked here so a bad deploy dies at boot
// instead of half-working.
func New(cfg Config) (*Bot, error) {
	if cfg.Token == "" {
		return nil, fmt.Errorf("bot: empty token")
	}
	if cfg.Location == nil {
		cfg.Location = time.FixedZone("Tehran", 3*3600)
	}
	if cfg.PollSeconds == 0 {
		cfg.PollSeconds = defaultPollSeconds
	}
	if cfg.RetainDays == 0 {
		cfg.RetainDays = defaultRetainDays
	}
	if cfg.RatePerMin == 0 {
		cfg.RatePerMin = defaultRatePerMin
	}
	if cfg.DraftTTL == 0 {
		cfg.DraftTTL = defaultDraftTTL
	}

	if err := os.MkdirAll(filepath.Dir(cfg.LogPath), 0o755); err != nil {
		return nil, fmt.Errorf("bot: log dir: %w", err)
	}
	logger, lw, err := logx.NewLogger(cfg.LogPath, cfg.LogLevel)
	if err != nil {
		return nil, fmt.Errorf("bot: logger: %w", err)
	}

	for _, w := range cfg.Warnings {
		logger.Warn("config warning", "detail", w)
	}

	st, err := store.Open(cfg.DBPath)
	if err != nil {
		lw.Close()
		return nil, err
	}

	b := &Bot{
		cfg: cfg,
		tc:  telegram.NewClient(cfg.Token),
		st:  st,
		log: logger,
		lw:  lw,
		rl:  newLimiter(cfg.RatePerMin, time.Minute),
		now: time.Now,

		queues:      map[int64]*chatQueue{},
		typingEvery: 4 * time.Second,
		announceGap: 80 * time.Millisecond,
		floodUnit:   time.Second,
	}
	if err := b.ReloadMembers(); err != nil {
		b.Close()
		return nil, err
	}
	return b, nil
}

// Close releases every resource New acquired.
func (b *Bot) Close() error {
	var first error
	if b.st != nil {
		if err := b.st.Close(); err != nil && first == nil {
			first = err
		}
	}
	if b.lw != nil {
		if err := b.lw.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// Client exposes the Telegram client so main can validate the token.
func (b *Bot) Client() *telegram.Client { return b.tc }

// Log exposes the structured logger to the process entrypoint.
func (b *Bot) Log() *slog.Logger { return b.log }

// ReloadMembers re-reads members.json. Used at boot and by `/hisab reload`.
func (b *Bot) ReloadMembers() error {
	raw, err := os.ReadFile(b.cfg.MembersFile)
	if err != nil {
		return fmt.Errorf("bot: read members: %w", err)
	}
	var f membersFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return fmt.Errorf("bot: parse members: %w", err)
	}
	if len(f.Members) == 0 {
		return fmt.Errorf("bot: %s lists no members", b.cfg.MembersFile)
	}

	seenKey := map[string]bool{}
	seenChat := map[int64]bool{}
	pms := make([]parser.Member, 0, len(f.Members))
	for _, m := range f.Members {
		if m.Key == "" || m.TelegramID == 0 || m.DisplayName == "" {
			return fmt.Errorf("bot: member %q needs key, telegram_id and display_name", m.Key)
		}
		if seenKey[m.Key] {
			return fmt.Errorf("bot: duplicate member key %q", m.Key)
		}
		if seenChat[m.TelegramID] {
			return fmt.Errorf("bot: duplicate telegram_id %d", m.TelegramID)
		}
		seenKey[m.Key] = true
		seenChat[m.TelegramID] = true

		status := "ok"
		switch {
		case m.CardNumber == "":
			status = "missing"
		case m.CardNeedsReview:
			status = "needs_review"
		}
		if err := b.st.UpsertMember(store.Member{
			Key:         m.Key,
			ChatID:      m.TelegramID,
			DisplayName: m.DisplayName,
			Card:        m.CardNumber,
			CardStatus:  status,
			Aliases:     m.Aliases,
		}); err != nil {
			return err
		}
		pms = append(pms, parser.Member{Key: m.Key, DisplayName: m.DisplayName, Aliases: m.Aliases})
	}

	table, err := b.st.Members()
	if err != nil {
		return err
	}
	b.mu.Lock()
	b.table = table
	b.pmem = parser.NewMembers(pms)
	b.mu.Unlock()

	if len(table) != 3 {
		// Not fatal — the whitelist is whatever the file says — but the spec
		// expects exactly three, so a deviation is worth a loud line.
		b.log.Warn("member count differs from the expected three", "count", len(table))
	}
	b.log.Info("members loaded", "count", len(table))
	return nil
}

// members returns the parser's immutable member table.
func (b *Bot) members() *parser.Members {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.pmem
}

// snapshot returns the store-side table (cards included) — never log it.
func (b *Bot) snapshot() []store.Member {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return append([]store.Member(nil), b.table...)
}

// memberByKey is a convenience over the cached table.
func (b *Bot) memberByKey(key string) *store.Member {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for i := range b.table {
		if b.table[i].Key == key {
			return &b.table[i]
		}
	}
	return nil
}

// displayName renders a key for humans, falling back to the raw key so a
// dangling reference never becomes an empty cell.
func (b *Bot) displayName(key string) string {
	if m := b.memberByKey(key); m != nil {
		return m.DisplayName
	}
	return key
}

// nameFor renders a key the way it should read in *my* chat — myself as «تو» —
// already escaped for an HTML message.
func (b *Bot) nameFor(key, me string) string {
	if key == me {
		return "تو"
	}
	return esc(b.displayName(key))
}

// refreshTable re-reads the member table after a card changed.
func (b *Bot) refreshTable() {
	table, err := b.st.Members()
	if err != nil {
		b.log.Warn("member table refresh failed", "err", err.Error())
		return
	}
	b.mu.Lock()
	b.table = table
	b.mu.Unlock()
}

// Run long-polls until ctx is cancelled, then waits for the updates already
// accepted to finish. The poll loop only enqueues work, so one slow handler
// never holds up another member (or the next poll).
func (b *Bot) Run(ctx context.Context) error {
	b.writeHeartbeat()

	// Handlers outlive the signal that stopped the poller: a confirmation in
	// flight must still reach the database and the chat.
	work := context.WithoutCancel(ctx)

	stop := make(chan struct{})
	var sched sync.WaitGroup
	sched.Add(1)
	go func() {
		defer sched.Done()
		b.scheduleLoop(work, stop)
	}()
	defer func() {
		close(stop)
		sched.Wait()
		b.wait()
	}()

	offset := 0
	backoff := time.Second
	for {
		// Liveness means "the loop is turning", not "Telegram answered": a
		// network outage must not look like a hung process to the healthcheck.
		b.writeHeartbeat()
		ups, err := b.tc.GetUpdates(ctx, offset, b.cfg.PollSeconds)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			b.log.Warn("poll failed", "err", err.Error())
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(backoff):
			}
			if backoff < 60*time.Second {
				backoff *= 2
			}
			continue
		}
		backoff = time.Second

		for _, u := range ups {
			if u.UpdateID >= int64(offset) {
				offset = int(u.UpdateID) + 1
			}
			b.dispatch(work, u)
		}
	}
}

// dispatch routes one update onto its chat's queue. Anything that is not a
// private chat is dropped here, silently: the whitelist is a set of private
// chats, and a group reply would put balances in front of everyone.
func (b *Bot) dispatch(ctx context.Context, u telegram.Update) {
	if q := u.CallbackQuery; q != nil {
		if q.Message == nil || q.Message.Chat == nil || q.Message.Chat.Type != "private" {
			return
		}
		b.enqueue(q.Message.Chat.ID, func() { b.onCallback(ctx, q) })
		return
	}
	if m := u.EffectiveMessage(); m != nil {
		if m.Chat == nil || m.From == nil || m.Chat.Type != "private" {
			return
		}
		b.enqueue(m.Chat.ID, func() { b.onMessage(ctx, m) })
	}
}

// writeHeartbeat stamps the liveness file the container healthcheck reads.
// It is on tmpfs, so it never touches the read-only root filesystem.
func (b *Bot) writeHeartbeat() {
	if b.cfg.Heartbeat == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(b.cfg.Heartbeat), 0o755); err != nil {
		return
	}
	_ = os.WriteFile(b.cfg.Heartbeat, []byte(time.Now().UTC().Format(time.RFC3339)), 0o644)
}

// DBPath reports where the database lives (used by the healthcheck).
func (b *Bot) DBPath() string { return b.cfg.DBPath }
