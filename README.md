# حیساب بات — Hisab Bot

A Telegram bot that settles shared expenses between three friends (علی، عرفان،
ممد). You write one Persian sentence — «عرفان ۲۰۰ ناهار» — and get back a card to
confirm.

- **Stack:** Go 1.26, SQLite (`modernc.org/sqlite`, no CGO), long polling.
- **Deployment:** one distroless image, no open ports, no webhook.

## What it does

- **Free-text parsing** — deterministic, rule-based Persian parser (no ML):
  amounts, direction, splits, aliases with typo tolerance, Jalali-free input.
- **Pair scoping** — every screen, notification and settlement shows only the
  pairs you are part of. Button presses are re-validated on every use.
- **One message per user** — menus are edited in place; the chat never fills up.
- **Cards** — visible to all three, editable by the owner.
- **تسویه** — «تسویه کردم» zeroes a pair and records a settlement row.
- **Reminders & retention** — Friday 18:00 Tehran reminder, 60-day history and
  log retention, both swept once a day after 04:00 Tehran.

## Layout

```
cmd/hisab-bot/        entry point + healthcheck subcommand
internal/parser/      deterministic Persian expense parser
internal/bot/         menus, lifecycle, callbacks, notifications, scheduler
internal/store/       SQLite: entries, balances, drafts, UI state, retention
internal/telegram/    minimal Bot API client (net/http only)
internal/money/       amount rules: bare numbers, ×1000, Persian digits
internal/jalali/      Jalali date conversion for history
internal/logx/        size- and age-bounded file logger (never stdout)
manager.sh            server operations: start/stop/restart/status/doctor
```

## Development

```bash
go vet ./...
go test -race ./...
go run ./cmd/hisab-bot    # requires BOT_TOKEN
```

Configuration is read from the environment — see `.env.example`.

## Deployment

```bash
cp .env.example .env && chmod 600 .env   # fill BOT_TOKEN
cp members.example.json config/members.json && chmod 600 config/members.json
./manager.sh start
```

CI builds and pushes the image on every push to `main` using the repository
secrets `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN`. On the server:

```bash
./manager.sh pull     # fetch the new image and restart
./manager.sh doctor   # env, members, disk, in-container healthcheck
```

## Security notes

- Allowlist enforced on every message **and** every button press.
- The bot token and card numbers are never written to logs (full message text
  only at `LOG_LEVEL=debug`).
- Container runs as non-root, read-only root filesystem, `cpus: "0.5"`,
  `mem_limit: 64m`, no published ports.
