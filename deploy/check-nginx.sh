#!/usr/bin/env bash
# Checks deploy/nginx.conf and deploy/nginx.site.conf in the real Nginx image
# (docs/PERFORMANCE_DESIGN.md P1, P3, P4): what a request passed on by Caddy
# gets back compressed, that connections to the api are used again, and that a
# recreated api is found without restarting Nginx. CI runs it on the pages it
# has just built; by hand: deploy/check-nginx.sh [web/dist]
set -euo pipefail
cd "$(dirname "$0")/.."
dist=$(cd "${1:-web/dist}" && pwd)
image=$(sed -n 's/^FROM \(nginx:[^ ]*\).*/\1/p' deploy/Dockerfile.web)
id=nginxcheck-$$
tmp=$(mktemp -d)
clean() {
  docker rm -f "$id-web" "$id-site" "$id-api" "$id-filler" >/dev/null 2>&1 || true
  docker network rm "$id" >/dev/null 2>&1 || true
  rm -rf "$tmp"
}
trap clean EXIT
fail() { echo "FAIL: $*"; docker logs --tail 20 "$id-web" 2>&1 || true; exit 1; }
ok() { echo "ok: $*"; }

for _ in 1 2 3; do docker image inspect "$image" >/dev/null 2>&1 && break; docker pull -q "$image" || sleep 5; done

# the pages as the web image has them
cp -r "$dist" "$tmp/html"
node web/scripts/precompress.mjs "$tmp/html"
mkdir "$tmp/site" && { echo '<!doctype html><title>x</title>'; seq 1 400; } > "$tmp/site/index.html"
# mktemp's folder is this user's only; Nginx's workers run as another
chmod -R a+rX "$tmp"

# stands in for the api: answers with the path it was asked for and the
# connection the question came on
cat > "$tmp/api.conf" <<'CONF'
server {
    listen 8080;
    default_type application/json;
    add_header X-Conn "$connection";
    add_header X-Path "$uri";
    location ~ /events$ { default_type text/event-stream; return 200 "data: 0123456789012345678901234567890123456789\n\n"; }
    location = /__page { default_type text/html; root /srv; try_files /long =404; }
    location / { root /srv; try_files /long =404; }
}
CONF
seq -f '{"n":%g}' 1 400 > "$tmp/long"
chmod a+r "$tmp/api.conf" "$tmp/long"
api() {
  docker run -d --name "$id-api" --network "$id" --network-alias api \
    -v "$tmp/api.conf:/etc/nginx/conf.d/default.conf:ro" -v "$tmp/long:/srv/long:ro" "$image" >/dev/null
}
status() { curl -s -o /dev/null -w '%{http_code}' --max-time 5 "$@" || true; }
until_ok() { # what, url
  for _ in $(seq 1 30); do [ "$(status "$2")" = 200 ] && return 0; sleep 1; done
  fail "$1"
}

docker network create "$id" >/dev/null

# 1. Nginx starts before there is an api, and finds it once there is
docker run -d --name "$id-web" --network "$id" -p 127.0.0.1::80 \
  -v "$PWD/deploy/nginx.conf:/etc/nginx/conf.d/default.conf:ro" \
  -v "$PWD/deploy/security-headers.conf:/etc/nginx/security-headers.conf:ro" \
  -v "$tmp/html:/usr/share/nginx/html:ro" "$image" >/dev/null
sleep 1
[ "$(docker inspect -f '{{.State.Running}}' "$id-web")" = true ] || fail "Nginx does not start without the api"
web=http://$(docker port "$id-web" 80/tcp | head -1)
until_ok "the pages are not served" "$web/merchant/orders"
api
until_ok "the api is not found after it started" "$web/api/v1/config"
ok "starts before the api and finds it"

# 2. compressed for a request that came through Caddy, plain for who cannot read it
caddy=(-H 'Via: 2.0 Caddy' -H 'Accept-Encoding: gzip')
encoding() { curl -s -o /dev/null -D - "$@" | tr -d '\r' | sed -n 's/^content-encoding: //Ip'; }
js=$(cd "$tmp/html" && ls assets/index-*.js | head -1)
for path in "/$js" /api/v1/config / /merchant/orders; do
  [ "$(encoding "${caddy[@]}" "$web$path")" = gzip ] || fail "$path is not compressed behind Caddy"
  [ -z "$(encoding "$web$path")" ] || fail "$path is compressed for a browser that did not ask"
done
ok "compressed behind Caddy"
curl -s "${caddy[@]}" "$web/$js" | cmp -s - "$tmp/html/$js.gz" || fail "$js is compressed at each request, not at the build"
ok "scripts are sent as compressed at the build"
[ -z "$(encoding "${caddy[@]}" "$web/api/v1/x/events")" ] || fail "the live stream is compressed (it would be held back)"
ok "the live stream is not compressed"

# 3. a public page is the api's /__page
path=$(curl -s -o /dev/null -D - "$web/" | tr -d '\r' | sed -n 's/^x-path: //Ip')
[ "$path" = /__page ] || [ "$path" = /long ] || fail "a public page asked the api for '$path'"

# 4. connections are used again: at most one a worker, not one a request
conns=$(for _ in $(seq 1 60); do curl -s -o /dev/null -D - "$web/api/v1/config" | tr -d '\r' | sed -n 's/^x-conn: //Ip'; done | sort -u | wc -l)
[ "$conns" -ge 1 ] && [ "$conns" -le 30 ] || fail "60 requests took $conns connections to the api"
ok "60 requests took $conns connections to the api"

# 5. the api recreated at another address
old=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$id-api")
docker rm -f "$id-api" >/dev/null
docker run -d --name "$id-filler" --network "$id" "$image" >/dev/null # takes the address left free
api
new=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$id-api")
[ "$old" != "$new" ] || fail "the api came back at the same address, nothing is tested"
until_ok "the api is not found at its new address" "$web/api/v1/config"
ok "the api moved from $old to $new and is found"

# 6. the company website
docker run -d --name "$id-site" --network "$id" -p 127.0.0.1::80 \
  -v "$PWD/deploy/nginx.site.conf:/etc/nginx/conf.d/default.conf:ro" \
  -v "$PWD/deploy/site-security-headers.conf:/etc/nginx/site-security-headers.conf:ro" \
  -v "$tmp/site:/usr/share/nginx/html:ro" "$image" >/dev/null
site=http://$(docker port "$id-site" 80/tcp | head -1)
until_ok "the website is not served" "$site/index.html"
[ "$(encoding "${caddy[@]}" "$site/index.html")" = gzip ] || fail "the website is not compressed behind Caddy"
ok "the website is compressed behind Caddy"
