#!/usr/bin/env bash
# hisab - manager for Hisab Bot (docker compose deployment).
#
#   sudo ./manager.sh install     set up /opt/hisab and install this script as `hisab`
#   hisab                         interactive menu
#   hisab help                    list all commands
#
# Environment:
#   HISAB_DIR   install directory (default /opt/hisab)
set -euo pipefail

HISAB_DIR="${HISAB_DIR:-/opt/hisab}"
HISAB_DIR="${HISAB_DIR%/}"
BIN_PATH="${HISAB_BIN:-/usr/local/bin/hisab}"
SERVICE="hisab-bot"
APP_UID=65532 # distroless "nonroot"
APP_GID=65532
export HISAB_DIR

SELF="$(readlink -f "${BASH_SOURCE[0]}")"
SELF_DIR="$(dirname "$SELF")"

say() { printf '%s\n' "$*"; }
warn() { printf 'warning: %s\n' "$*" >&2; }
die() {
	printf 'error: %s\n' "$*" >&2
	exit 1
}

usage() {
	cat <<EOF
Hisab Bot manager (directory: $HISAB_DIR)

Usage: hisab [command] [options]

With no command an interactive menu is shown.

Commands:
  install                 Create $HISAB_DIR, copy compose files, set permissions,
                          install this script as $BIN_PATH (root)
  uninstall [--purge] [-y]
                          Stop the bot and remove $BIN_PATH (root).
                          Keeps data/, config/ and .env unless --purge, which
                          deletes $HISAB_DIR entirely. -y skips the question.
  start                   Validate configuration, then start the bot
  stop                    Stop the bot
  restart                 Recreate the container (re-reads .env)
  status                  Container state, health and the last 20 log lines
  logs [-f] [-n N] [--docker]
                          Show the last N log lines (default 100); -f follows.
                          Reads data/hisab.log; --docker shows container output.
  update                  Pull the latest image and recreate the container
  help                    Show this help
EOF
}

# ---------------------------------------------------------------- helpers

is_root() { [ "$(id -u)" -eq 0 ]; }

require_root() {
	is_root || die "'$1' must be run as root (try: sudo hisab $1)"
}

# Ask a yes/no question; default is No. Returns 1 when stdin is not a terminal.
confirm() {
	local answer
	read -r -p "$1 [y/N] " answer || return 1
	case "$answer" in
	y | Y | yes | YES) return 0 ;;
	*) return 1 ;;
	esac
}

have_docker() {
	command -v docker >/dev/null 2>&1 || die "docker is not installed (https://docs.docker.com/engine/install/)"
	docker compose version >/dev/null 2>&1 || die "the docker compose plugin is not installed (apt install docker-compose-plugin)"
}

need_docker() {
	have_docker
	docker info >/dev/null 2>&1 || die "cannot reach the Docker daemon (is it running? are you root?)"
}

# Run `docker compose` inside the install directory.
compose() {
	(cd "$HISAB_DIR" && docker compose "$@")
}

need_installed() {
	[ -f "$HISAB_DIR/docker-compose.yml" ] || die "$HISAB_DIR/docker-compose.yml not found (run: sudo hisab install)"
}

# Value of KEY in .env: last assignment, inline comment and quotes removed.
env_get() {
	local line
	line="$(grep -E "^[[:space:]]*$1=" "$HISAB_DIR/.env" 2>/dev/null | tail -n 1)" || true
	line="${line#*=}"
	printf '%s' "$line" | sed -E \
		-e 's/[[:space:]]+#.*$//' \
		-e 's/^[[:space:]]+//' -e 's/[[:space:]]+$//' \
		-e 's/^"(.*)"$/\1/' -e "s/^'(.*)'\$/\\1/"
}

check_env() {
	[ -f "$HISAB_DIR/.env" ] || die "$HISAB_DIR/.env is missing (copy .env.example to .env and fill it in)"
	[ -r "$HISAB_DIR/.env" ] || die "cannot read $HISAB_DIR/.env (try sudo)"
	[ -n "$(env_get BOT_TOKEN)" ] || die "BOT_TOKEN is empty in $HISAB_DIR/.env"
	[ -n "$(env_get DOCKERHUB_USERNAME)" ] || die "DOCKERHUB_USERNAME is empty in $HISAB_DIR/.env"
}

check_members() {
	local f="$HISAB_DIR/config/members.json"
	[ -f "$f" ] || die "$f is missing (copy members.example.json and edit it)"
	[ -s "$f" ] || die "$f is empty"
}

# Ownership and modes the distroless nonroot container (65532) needs.
fix_perms() {
	is_root || return 0
	cd "$HISAB_DIR"
	if [ -d data ]; then
		chown -R "$APP_UID:$APP_GID" data
		chmod 0750 data
	fi
	if [ -d config ]; then
		chown "root:$APP_GID" config
		chmod 0750 config
		if [ -f config/members.json ]; then
			chown "root:$APP_GID" config/members.json
			chmod 0640 config/members.json
		fi
	fi
	if [ -f .env ]; then
		chmod 0600 .env
	fi
	return 0
}

# Copy $1 to $2 when $2 is missing; mention it when an existing copy differs.
sync_file() {
	local src="$1" dst="$2"
	if [ ! -e "$dst" ]; then
		cp "$src" "$dst"
		say "  created $dst"
	elif ! cmp -s "$src" "$dst"; then
		warn "$dst differs from $src (kept as is)"
	fi
}

# First existing copy of $1 in the script's directory or the current one.
find_source() {
	local dir
	for dir in "$SELF_DIR" "$PWD"; do
		if [ -f "$dir/$1" ]; then
			printf '%s\n' "$dir/$1"
			return 0
		fi
	done
	return 1
}

# ---------------------------------------------------------------- commands

cmd_install() {
	require_root install
	have_docker

	say "Installing into $HISAB_DIR"
	mkdir -p "$HISAB_DIR/config" "$HISAB_DIR/data"

	local f src
	for f in docker-compose.yml .env.example members.example.json; do
		if src="$(find_source "$f")"; then
			sync_file "$src" "$HISAB_DIR/$f"
		elif [ ! -e "$HISAB_DIR/$f" ] && [ "$f" != members.example.json ]; then
			warn "$f not found next to the script; copy it to $HISAB_DIR manually"
		fi
	done

	if [ ! -f "$HISAB_DIR/.env" ]; then
		if [ -f "$HISAB_DIR/.env.example" ]; then
			cp "$HISAB_DIR/.env.example" "$HISAB_DIR/.env"
			say "  created $HISAB_DIR/.env"
		else
			: >"$HISAB_DIR/.env"
			warn "created an empty $HISAB_DIR/.env"
		fi
	fi
	chmod 0600 "$HISAB_DIR/.env"

	fix_perms

	if [ -f "$SELF" ] && ! [ "$SELF" -ef "$BIN_PATH" ]; then
		install -m 0755 "$SELF" "$BIN_PATH"
		say "  installed $BIN_PATH"
	fi

	say
	say "Next steps:"
	say "  1. Edit $HISAB_DIR/.env and set BOT_TOKEN and DOCKERHUB_USERNAME."
	if [ ! -f "$HISAB_DIR/config/members.json" ]; then
		say "  2. Create $HISAB_DIR/config/members.json (see $HISAB_DIR/members.example.json)."
		say "  3. Run: hisab start"
	else
		say "  2. Run: hisab start"
	fi
	if [ "$HISAB_DIR" != "/opt/hisab" ]; then
		say "Note: export HISAB_DIR=$HISAB_DIR when running hisab."
	fi
}

cmd_uninstall() {
	local purge=0 yes=0 arg
	for arg in "$@"; do
		case "$arg" in
		--purge) purge=1 ;;
		-y | --yes) yes=1 ;;
		*) die "uninstall: unknown option '$arg'" ;;
		esac
	done
	require_root uninstall

	if [ "$purge" -eq 1 ]; then
		# Never rm -rf something like / or /opt.
		case "$HISAB_DIR" in
		/?*/?*) ;;
		*) die "refusing to purge '$HISAB_DIR'" ;;
		esac
	fi

	if [ "$yes" -eq 0 ]; then
		if [ "$purge" -eq 1 ]; then
			confirm "Stop the bot and DELETE $HISAB_DIR including the database, config and .env?" || die "aborted"
		else
			confirm "Stop the bot and remove $BIN_PATH (data, config and .env are kept)?" || die "aborted"
		fi
	fi

	if [ -f "$HISAB_DIR/docker-compose.yml" ] && command -v docker >/dev/null 2>&1; then
		compose down --remove-orphans || warn "docker compose down failed"
	fi

	rm -f "$BIN_PATH"
	say "removed $BIN_PATH"

	if [ "$purge" -eq 1 ]; then
		cd /
		rm -rf "$HISAB_DIR"
		say "deleted $HISAB_DIR"
	else
		say "kept $HISAB_DIR (data/, config/, .env); delete it with: sudo rm -rf $HISAB_DIR"
	fi
}

cmd_start() {
	need_docker
	need_installed
	check_env
	check_members
	fix_perms
	compose up -d
	compose ps
}

cmd_stop() {
	need_docker
	need_installed
	compose stop
}

# `docker compose restart` would keep the old environment, so recreate.
cmd_restart() {
	need_docker
	need_installed
	check_env
	check_members
	compose up -d --force-recreate
	compose ps
}

# Image ID the running (or stopped) container was created from; empty if none.
current_image_id() {
	local cid
	cid="$(compose ps -a -q "$SERVICE" 2>/dev/null | head -n 1)" || true
	[ -n "$cid" ] || return 0
	docker inspect -f '{{.Image}}' "$cid" 2>/dev/null || true
}

# show_logs LINES FOLLOW(0|1) DOCKER(0|1)
show_logs() {
	local lines="$1" follow="$2" from_docker="$3"
	local file="$HISAB_DIR/data/hisab.log"
	if [ "$from_docker" -eq 0 ] && [ -r "$file" ]; then
		if [ "$follow" -eq 1 ]; then
			tail -n "$lines" -F "$file"
		else
			tail -n "$lines" "$file"
		fi
		return 0
	fi
	if [ "$from_docker" -eq 0 ]; then
		warn "$file is not readable yet; showing container output"
	fi
	if [ "$follow" -eq 1 ]; then
		compose logs --tail "$lines" -f "$SERVICE"
	else
		compose logs --tail "$lines" "$SERVICE"
	fi
}

cmd_status() {
	need_docker
	need_installed
	compose ps -a || warn "docker compose ps failed (is .env filled in?)"
	echo
	local cid
	cid="$(compose ps -a -q "$SERVICE" 2>/dev/null | head -n 1)" || true
	if [ -n "$cid" ]; then
		say "state:  $(docker inspect -f '{{.State.Status}}' "$cid" 2>/dev/null || echo unknown)"
		say "health: $(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}' "$cid" 2>/dev/null || echo unknown)"
	else
		say "state:  container not created (run: hisab start)"
	fi
	echo
	say "--- last 20 log lines ---"
	show_logs 20 0 0 || true
}

cmd_logs() {
	local follow=0 lines=100 from_docker=0
	while [ $# -gt 0 ]; do
		case "$1" in
		-f | --follow) follow=1 ;;
		--docker) from_docker=1 ;;
		-n | --lines)
			[ $# -ge 2 ] || die "logs: $1 needs a number"
			lines="$2"
			shift
			;;
		-n[0-9]*) lines="${1#-n}" ;;
		*) die "logs: unknown option '$1' (usage: hisab logs [-f] [-n N] [--docker])" ;;
		esac
		shift
	done
	case "$lines" in
	'' | *[!0-9]*) die "logs: N must be a non-negative integer" ;;
	esac
	need_docker
	need_installed
	show_logs "$lines" "$follow" "$from_docker"
}

cmd_update() {
	need_docker
	need_installed
	check_env
	check_members
	fix_perms

	local old_id new_id
	old_id="$(current_image_id)"

	compose pull
	compose up -d --remove-orphans

	# The previous image is now untagged ("dangling"); remove just that one.
	new_id="$(current_image_id)"
	if [ -n "$old_id" ] && [ "$old_id" != "$new_id" ]; then
		if docker image rm "$old_id" >/dev/null 2>&1; then
			say "removed old image ${old_id#sha256:}"
		fi
	fi

	echo
	cmd_status
}

# ---------------------------------------------------------------- menu

# Run a subcommand in a child process so its failures cannot end the menu.
run_sub() {
	bash "$SELF" "$@" || true
}

cmd_menu() {
	trap ':' INT # Ctrl+C stops "follow logs" without leaving the menu
	local choice
	while true; do
		cat <<EOF

Hisab Bot manager ($HISAB_DIR)
  1) Status
  2) Start
  3) Stop
  4) Restart
  5) Show logs (last 100 lines)
  6) Follow logs (Ctrl+C to stop)
  7) Update to the latest image
  8) Install / repair
  9) Uninstall
  0) Exit
EOF
		read -r -p "Choose: " choice || {
			echo
			break
		}
		case "$choice" in
		1) run_sub status ;;
		2) run_sub start ;;
		3) run_sub stop ;;
		4) run_sub restart ;;
		5) run_sub logs ;;
		6) run_sub logs -f ;;
		7) run_sub update ;;
		8) run_sub install ;;
		9) run_sub uninstall ;;
		0 | q | Q) break ;;
		'') ;;
		*) say "Invalid choice: $choice" ;;
		esac
	done
}

# ---------------------------------------------------------------- main

main() {
	if [ $# -eq 0 ]; then
		cmd_menu
		return 0
	fi
	local cmd="$1"
	shift
	case "$cmd" in
	install) cmd_install "$@" ;;
	uninstall) cmd_uninstall "$@" ;;
	start) cmd_start "$@" ;;
	stop) cmd_stop "$@" ;;
	restart) cmd_restart "$@" ;;
	status) cmd_status "$@" ;;
	logs) cmd_logs "$@" ;;
	update) cmd_update "$@" ;;
	help | -h | --help) usage ;;
	*)
		printf 'unknown command: %s\n\n' "$cmd" >&2
		usage >&2
		exit 2
		;;
	esac
}

main "$@"
