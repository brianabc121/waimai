#!/bin/sh
# Wipes the open API's sandbox and makes it again (docs/DEPLOY.md §27,
# docs/OPEN_API_DESIGN.md §10). Everything on it goes: stores, orders, keys,
# partners, webhooks, files. Then the code is built, the database made again,
# the platform administrator made from ADMIN_PASSWORD (and ADMIN_TWO_STEP_KEY)
# and the demo stores loaded.
#
# Run it in the sandbox's own checkout, whose .env is deploy/env.sandbox.example
# filled in. It refuses anywhere else: where .env does not say
# OPEN_SANDBOX=true, where COMPOSE_PROJECT_NAME does not say sandbox, or where
# the running api of the project is not the sandbox.
#
# Every Sunday at 03:30 (the server's clock), in the crontab of the user who
# runs docker:
#   30 3 * * 0  cd /srv/waimai-sandbox && ./deploy/sandbox-rebuild.sh >> "$HOME/sandbox-rebuild.log" 2>&1
#
# SANDBOX_PULL=yes brings the code up to date first (git pull --ff-only);
# SANDBOX_DEMO=no leaves the demo stores out.
set -eu
cd "$(dirname "$0")/.."

say() { printf '%s sandbox-rebuild: %s\n' "$(date '+%Y-%m-%d %H:%M:%S')" "$*"; }
refuse() { say "$* Nothing was deleted." >&2; exit 1; }

[ -f .env ] || refuse "there is no .env here ($(pwd)): copy deploy/env.sandbox.example."
# the value of a line NAME=value of .env, quotes taken off
envOf() { sed -n "s/^$1=//p" .env | tail -n 1 | tr -d "\"'\r" | sed 's/[[:space:]]*$//'; }

[ "$(envOf OPEN_SANDBOX)" = true ] || refuse ".env here does not say OPEN_SANDBOX=true: this is not the sandbox."
project=$(envOf COMPOSE_PROJECT_NAME)
case "$project" in
*sandbox*) ;;
*) refuse ".env here does not name the project (COMPOSE_PROJECT_NAME=waimai-sandbox): the live site's containers could have the same name." ;;
esac
# the variables of this shell win over .env: none may point elsewhere
[ -z "${COMPOSE_PROJECT_NAME:-}" ] || [ "$COMPOSE_PROJECT_NAME" = "$project" ] ||
	refuse "COMPOSE_PROJECT_NAME is set to $COMPOSE_PROJECT_NAME in this shell."
[ -z "${OPEN_SANDBOX:-}" ] || [ "$OPEN_SANDBOX" = true ] || refuse "OPEN_SANDBOX is set to $OPEN_SANDBOX in this shell."
pw=$(envOf ADMIN_PASSWORD)
[ "${#pw}" -ge 10 ] && [ "$pw" != CHANGE ] || refuse "set ADMIN_PASSWORD in .env (at least 10 characters)."
export COMPOSE_PROJECT_NAME="$project"

# the api of this project, when it runs, must be the sandbox too
running=$(docker compose ps -q api 2>/dev/null || true)
if [ -n "$running" ]; then
	now=$(docker compose exec -T api printenv OPEN_SANDBOX 2>/dev/null || true)
	[ "$now" = true ] || refuse "the running api of project $project is not the sandbox (OPEN_SANDBOX=$now)."
fi

if [ "${SANDBOX_PULL:-}" = yes ]; then
	say "updating the code"
	git pull --ff-only
fi

say "building"
docker compose --profile tools build migrate api worker web admin seed
say "stopping project $project and deleting its database and files"
docker compose down --volumes --remove-orphans
say "starting"
docker compose up -d web worker
docker compose run --rm admin
if [ "${SANDBOX_DEMO:-yes}" != no ]; then
	say "loading the demo stores"
	docker compose run --rm seed
fi
for i in 1 2 3 4 5 6 7 8 9 10; do
	if docker compose exec -T api wget -qO- http://localhost:8080/readyz >/dev/null 2>&1; then
		say "done"
		exit 0
	fi
	sleep 3
done
say "the api did not answer /readyz: docker compose logs api" >&2
exit 1
