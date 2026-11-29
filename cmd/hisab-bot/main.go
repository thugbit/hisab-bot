// Command hisab-bot runs the Hisab Bot: a long-polling Telegram bot backed
// by SQLite. It has two modes:
//
//	hisab-bot              run the bot (the default)
//	hisab-bot healthcheck  exit 0 when the running process is alive
//	hisab-bot announce     one-shot: wipe each member's chat and post the
//	                       v3 announcement (stop the regular bot first)
//
// The healthcheck deliberately touches no network: a container must not be
// restarted because of a Telegram outage.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/thugbit/hisab-bot/internal/bot"
)

// version is stamped by -ldflags at build time; CI does not set it, so the
// container reports "dev" unless VERSION is provided through the environment.
var version = "dev"

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "healthcheck":
			os.Exit(healthcheck())
		case "announce":
			if err := announce(); err != nil {
				fmt.Fprintln(os.Stderr, "hisab-bot:", err)
				os.Exit(1)
			}
			return
		case "version", "-v", "--version":
			fmt.Println(version)
			return
		case "help", "-h", "--help":
			fmt.Println("usage: hisab-bot [healthcheck|announce|version|help]")
			return
		default:
			fmt.Fprintln(os.Stderr, "hisab-bot: unknown command:", os.Args[1])
			os.Exit(2)
		}
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "hisab-bot:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := bot.ConfigFromEnv()
	if err != nil {
		return err
	}
	if cfg.Version == "" {
		cfg.Version = version
	}

	b, err := bot.New(cfg)
	if err != nil {
		return err
	}
	defer b.Close()

	// Fail fast on a mistyped token: an unauthorised getMe is unambiguous,
	// while a silent 403 in the poll loop would just look like an outage.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	me, err := b.Client().GetMe(ctx)
	if err != nil {
		return fmt.Errorf("telegram rejected the token: %w", err)
	}
	b.Log().Info("bot started",
		"version", cfg.Version, "username", me.Username, "tz", cfg.Location)

	if err := b.Run(ctx); err != nil && ctx.Err() == nil {
		return err
	}
	b.Log().Info("bot stopped")
	return nil
}

// announce is the `hisab-bot announce` one-shot. It shares the bot's
// configuration (token, database, members file) but never polls, so it must be
// run while the regular bot container is stopped.
func announce() error {
	cfg, err := bot.ConfigFromEnv()
	if err != nil {
		return err
	}
	b, err := bot.New(cfg)
	if err != nil {
		return err
	}
	defer b.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := b.Announce(ctx); err != nil {
		return err
	}
	fmt.Println("announcement sent to every member")
	return nil
}

// healthcheck is the container HEALTHCHECK. It passes when the poll loop
// stamped a heartbeat recently and the database file exists.
func healthcheck() int {
	fail := func(reason string) int {
		fmt.Fprintln(os.Stderr, "unhealthy:", reason)
		return 1
	}

	hb := envOr("HEARTBEAT_PATH", "/tmp/hisab.heartbeat")
	info, err := os.Stat(hb)
	if err != nil {
		return fail("no heartbeat: " + hb)
	}
	if age := time.Since(info.ModTime()); age > 4*time.Minute {
		return fail(fmt.Sprintf("heartbeat is %s old", age.Round(time.Second)))
	}

	db := envOr("DB_PATH", "hisab.db")
	if _, err := os.Stat(db); err != nil {
		return fail("no database: " + db)
	}
	return 0
}

func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}
