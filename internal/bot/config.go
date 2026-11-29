// Package bot wires the parser, the store and the Telegram client together.
//
// It owns everything that is *not* pure logic: the screens and menus, the §5
// one-message-per-user lifecycle, the button entry flow, fail-closed callback
// re-validation, undo, pair notifications, the Friday reminder, the 04:00
// retention sweep and the per-user rate limit. The parser stays pure and the
// store stays the only writer of money.
package bot

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/thugbit/hisab-bot/internal/money"
	"github.com/thugbit/hisab-bot/internal/parser"
)

// Config is everything the process reads from the environment.
type Config struct {
	Token       string
	DBPath      string
	MembersFile string
	LogPath     string
	Heartbeat   string
	LogLevel    slog.Level
	Location    *time.Location
	Parser      parser.Options

	// The weekly reminder is always on: these only say when it fires.
	ReminderWeek time.Weekday
	ReminderHour int
	ReminderMin  int

	RetainDays  int
	RatePerMin  int
	PollSeconds int
	DraftTTL    time.Duration

	Version string

	// Warnings are problems ConfigFromEnv worked around instead of failing
	// on; New logs each one as soon as the logger exists.
	Warnings []string
}

// Defaults, all overridable through the environment.
const (
	defaultPollSeconds = 30
	defaultRetainDays  = 60
	defaultRatePerMin  = 20
	defaultDraftTTL    = 15 * time.Minute
	defaultReminder    = "FRI 18:00"
	defaultTZ          = "Asia/Tehran"
)

// ConfigFromEnv builds a Config from the process environment. It fails fast
// on anything that would silently misbehave (an unreadable timezone, a bad
// limit). The one exception is REMINDER_CRON: the weekly reminder cannot be
// switched off, so an unusable value falls back to the default slot with a
// warning rather than failing the boot or disabling the reminder.
func ConfigFromEnv() (Config, error) {
	var c Config

	c.Token = strings.TrimSpace(os.Getenv("BOT_TOKEN"))
	if c.Token == "" {
		return c, fmt.Errorf("BOT_TOKEN is not set")
	}

	c.DBPath = envOr("DB_PATH", "hisab.db")
	c.MembersFile = envOr("MEMBERS_FILE", "members.json")
	c.Heartbeat = envOr("HEARTBEAT_PATH", "/tmp/hisab.heartbeat")
	// The binary's -ldflags version wins only when VERSION is not set.
	c.Version = strings.TrimSpace(os.Getenv("VERSION"))

	c.LogPath = os.Getenv("LOG_PATH")
	if c.LogPath == "" {
		// Next to the database: /data in the container, ./ locally.
		c.LogPath = filepath.Join(filepath.Dir(c.DBPath), "hisab.log")
	}

	lvl, err := parseLevel(envOr("LOG_LEVEL", "info"))
	if err != nil {
		return c, err
	}
	c.LogLevel = lvl

	tz := envOr("TZ", defaultTZ)
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return c, fmt.Errorf("TZ=%q: %w", tz, err)
	}
	c.Location = loc

	c.Parser = parser.Options{
		BareMultiplier: int64(envInt("BARE_NUMBER_MULTIPLIER", money.DefaultBareMultiplier)),
		BareThreshold:  int64(envInt("BARE_NUMBER_THRESHOLD", money.DefaultBareThreshold)),
		MaxAmount:      int64(envInt("MAX_AMOUNT", int(money.DefaultMaxAmount))),
	}

	c.ReminderWeek, c.ReminderHour, c.ReminderMin, err = parseReminder(envOr("REMINDER_CRON", defaultReminder))
	if err != nil {
		c.Warnings = append(c.Warnings, fmt.Sprintf("%v; using the default %q", err, defaultReminder))
		c.ReminderWeek, c.ReminderHour, c.ReminderMin, _ = parseReminder(defaultReminder)
	}

	c.RetainDays = envInt("RETAIN_DAYS", defaultRetainDays)
	if c.RetainDays < 1 {
		return c, fmt.Errorf("RETAIN_DAYS must be >= 1")
	}
	c.RatePerMin = envInt("RATE_PER_MIN", defaultRatePerMin)
	if c.RatePerMin < 1 {
		return c, fmt.Errorf("RATE_PER_MIN must be >= 1")
	}
	c.PollSeconds = envInt("POLL_SECONDS", defaultPollSeconds)
	if c.PollSeconds < 1 || c.PollSeconds > 50 {
		return c, fmt.Errorf("POLL_SECONDS must be between 1 and 50")
	}
	c.DraftTTL = defaultDraftTTL

	return c, nil
}

// parseLevel maps the LOG_LEVEL string onto a slog level.
func parseLevel(s string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug, nil
	case "", "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	}
	return 0, fmt.Errorf("LOG_LEVEL=%q must be debug, info, warn or error", s)
}

// parseReminder understands the single-shot cron form used by the spec:
// a three-letter English weekday and a 24h HH:MM clock time, evaluated in
// the configured timezone. Example: "FRI 18:00".
func parseReminder(s string) (time.Weekday, int, int, error) {
	parts := strings.Fields(strings.TrimSpace(s))
	if len(parts) != 2 {
		return 0, 0, 0, fmt.Errorf("REMINDER_CRON=%q must look like %q", s, defaultReminder)
	}

	weekdays := map[string]time.Weekday{
		"SUN": time.Sunday, "MON": time.Monday, "TUE": time.Tuesday,
		"WED": time.Wednesday, "THU": time.Thursday,
		"FRI": time.Friday, "SAT": time.Saturday,
	}
	w, ok := weekdays[strings.ToUpper(parts[0])]
	if !ok {
		return 0, 0, 0, fmt.Errorf("REMINDER_CRON day %q is not SUN..SAT", parts[0])
	}

	clock := strings.Split(parts[1], ":")
	if len(clock) != 2 {
		return 0, 0, 0, fmt.Errorf("REMINDER_CRON time %q must look like 18:00", parts[1])
	}
	h, err := strconv.Atoi(clock[0])
	if err != nil || h < 0 || h > 23 {
		return 0, 0, 0, fmt.Errorf("REMINDER_CRON hour %q is not 00..23", clock[0])
	}
	mi, err := strconv.Atoi(clock[1])
	if err != nil || mi < 0 || mi > 59 {
		return 0, 0, 0, fmt.Errorf("REMINDER_CRON minute %q is not 00..59", clock[1])
	}
	return w, h, mi, nil
}

func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}
