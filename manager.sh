#!/usr/bin/env bash
# Hisab Bot server manager. Run it from the directory that holds
# docker-compose.yml (on the server: /opt/hisab).
#
#   ./manager.sh start|stop|restart|status|logs|pull|doctor
set -euo pipefail

cd "$(dirname "$0")"

usage() {
	sed -n '2,5p' "$0" | sed 's/^# \{0,1\}//'
	exit 2
}

need_compose() {
	if ! docker compose version >/dev/null 2>&1; then
		echo "docker compose is required" >&2
		exit 1
	fi
}

check_env() {
	if [ ! -f .env ]; then
		echo "missing .env (copy .env.example and fill BOT_TOKEN)" >&2
		exit 1
	fi
	local mode
	mode=$(stat -c '%a' .env 2>/dev/null || echo "")
	if [ -n "$mode" ] && [ "$mode" != "600" ]; then
		echo "warning: .env is $mode, run: chmod 600 .env"
	fi
	if ! grep -q '^BOT_TOKEN=.\+' .env; then
		echo "BOT_TOKEN is empty in .env" >&2
		exit 1
	fi
}

check_members() {
	if [ ! -f config/members.json ]; then
		echo "missing config/members.json (copy members.example.json)" >&2
		exit 1
	fi
	local n
	n=$(grep -c '"key"' config/members.json || true)
	if [ "$n" -lt 1 ]; then
		echo "config/members.json lists no members" >&2
		exit 1
	fi
	echo "members: $n"
	local mode
	mode=$(stat -c '%a' config/members.json 2>/dev/null || echo "")
	if [ -n "$mode" ] && [ "$mode" != "600" ]; then
		echo "warning: config/members.json is $mode, run: chmod 600 config/members.json"
	fi
}

cmd="${1:-status}"
need_compose

case "$cmd" in
start)
	check_env
	check_members
	docker compose up -d
	;;
stop)
	docker compose stop
	;;
restart)
	docker compose restart
	;;
down)
	docker compose down
	;;
pull)
	check_env
	check_members
	docker compose pull
	docker compose up -d
	;;
logs)
	docker compose logs -f --tail 200 hisab-bot
	;;
status)
	docker compose ps
	echo
	docker compose logs --tail 40 hisab-bot 2>/dev/null || true
	;;
doctor)
	check_env
	check_members
	echo "disk: $(df -h . | tail -1)"
	echo "container:"
	docker compose ps
	echo "healthcheck:"
	docker compose exec hisab-bot /hisab-bot healthcheck && echo "healthy" || echo "UNHEALTHY"
	echo "database:"
	ls -la data/ 2>/dev/null || echo "no data/ yet"
	echo "log:"
	ls -la data/*.log* 2>/dev/null || echo "no log yet"
	;;
*)
	usage
	;;
esac
