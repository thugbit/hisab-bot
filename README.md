# Hisab Bot

A Telegram bot that tracks shared expenses between friends from plain Persian messages.

## Configuration

Copy `.env.example` to `.env` (`chmod 600 .env`) and set the required variables:

- `BOT_TOKEN` - Telegram bot token from @BotFather
- `DOCKERHUB_USERNAME` - Docker Hub account that owns the `hisab-bot` image

Optional (defaults are in `.env.example`): `DB_PATH`, `MEMBERS_FILE`, `LOG_PATH`,
`HEARTBEAT_PATH`, `TZ`, `BARE_NUMBER_MULTIPLIER`, `BARE_NUMBER_THRESHOLD`,
`MAX_AMOUNT`, `REMINDER_CRON`, `RETAIN_DAYS`, `RATE_PER_MIN`, `POLL_SECONDS`,
`LOG_LEVEL`, `VERSION`, `GOMAXPROCS`.

Members (Telegram IDs, names, aliases, cards) go in `config/members.json`; start from
`members.example.json`.

## Run

```bash
docker compose up -d
```

## `hisab` manager

`sudo ./manager.sh install` sets up `/opt/hisab` and installs the `hisab` command.

```
hisab               interactive menu
hisab install       set up /opt/hisab and install the hisab command
hisab uninstall     stop and remove the command (--purge also deletes data; -y skips the prompt)
hisab start         start the bot
hisab stop          stop the bot
hisab restart       recreate the container
hisab status        container state, health and recent logs
hisab logs          show logs (-f to follow, -n N for N lines)
hisab update        pull the latest image and recreate the container
hisab help          list commands
```

## Example message

> عرفان به من ۲۰۰ بستنی

Erfan owes you 200,000 toman for ice cream; the bot replies with a card to confirm.
