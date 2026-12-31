#!/usr/bin/env bash
# Checks deploy/nginx.conf and deploy/nginx.site.conf in the real Nginx image
# (docs/PERFORMANCE_DESIGN.md P1, P3, P4, P12): what a request passed on by Caddy
# gets back compressed, that connections to the api are used again, that a
# recreated api is found without restarting Nginx, and that public pictures,
# and only they, are kept in Nginx. CI runs it on the pages it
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
    # as asked: $uri is /long by now (review bea0966 B33-6)
    add_header X-Path "$request_uri";
    # which question this answers: the same twice, and the answer was kept
    add_header X-Question "$request_id";
    location = /api/v1/images/0dead0 { default_type image/jpeg; root /srv/pictures; add_header Cache-Control "public, max-age=31536000, immutable"; add_header X-Accel-Expires 1; try_files /taken =404; }
    location ~ ^/api/v1/(images|media/[0-9a-f]+/poster) { default_type image/jpeg; root /srv; add_header X-Question "$request_id"; add_header Cache-Control "public, max-age=31536000, immutable"; add_header X-Accel-Expires 86400; try_files /long =404; }
    location = /api/v1/media/f11e { default_type video/mp4; root /srv; add_header X-Question "$request_id"; add_header Cache-Control "public, max-age=31536000"; try_files /long =404; }
    location ~ /chat-images/ { default_type image/jpeg; root /srv; add_header X-Question "$request_id"; add_header Cache-Control "private, max-age=3600"; try_files /long =404; }
    location ~ /events$ { default_type text/event-stream; return 200 "data: 0123456789012345678901234567890123456789\n\n"; }
    location = /__page { default_type text/html; root /srv; try_files /long =404; }
    location / { root /srv; try_files /long =404; }
}
CONF
seq -f '{"n":%g}' 1 400 > "$tmp/long"
mkdir "$tmp/pictures" && cp "$tmp/long" "$tmp/pictures/taken"
chmod -R a+rX "$tmp/api.conf" "$tmp/long" "$tmp/pictures"
api() {
  docker run -d --name "$id-api" --network "$id" --network-alias api \
    -v "$tmp/api.conf:/etc/nginx/conf.d/default.conf:ro" -v "$tmp/long:/srv/long:ro" -v "$tmp/pictures:/srv/pictures:ro" "$image" >/dev/null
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
# the shared code keeps its name from build to build: asked about each time,
# and not sent again while it is the same (web/scripts/core.mjs)
head=$(curl -s -o /dev/null -D - "${caddy[@]}" "$web/assets/core.js" | tr -d '\r')
grep -qi '^cache-control: no-cache$' <<<"$head" || fail "browsers would keep an old assets/core.js"
grep -qi '^content-security-policy: ' <<<"$head" || fail "assets/core.js lost the security headers"
etag=$(sed -n 's/^etag: //Ip' <<<"$head")
[ -n "$etag" ] && [ "$(status "${caddy[@]}" -H "If-None-Match: $etag" "$web/assets/core.js")" = 304 ] || fail "assets/core.js is sent again though it is the same"
[ "$(status "$web/assets/gone-12345678.js")" = 404 ] || fail "a file of an earlier build is not a 404"
ok "assets/core.js is asked about each time and sent once"
[ -z "$(encoding "${caddy[@]}" "$web/api/v1/x/events")" ] || fail "the live stream is compressed (it would be held back)"
ok "the live stream is not compressed"

# 3. a public page is the api's /__page
path=$(curl -s -o /dev/null -D - "$web/" | tr -d '\r' | sed -n 's/^x-path: //Ip')
[ "$path" = /__page ] || fail "a public page asked the api for '$path'"
ok "a public page is the api's /__page"

# 4. connections are used again: at most one a worker, not one a request
conns=$(for _ in $(seq 1 60); do curl -s -o /dev/null -D - "$web/api/v1/config" | tr -d '\r' | sed -n 's/^x-conn: //Ip'; done | sort -u | wc -l)
[ "$conns" -ge 1 ] && [ "$conns" -le 30 ] || fail "60 requests took $conns connections to the api"
ok "60 requests took $conns connections to the api"

# 4b. public pictures are kept in Nginx; what is private, a video and a part
# of one are not (P12)
question() { curl -s -o /dev/null -D - "$@" | tr -d '\r' | sed -n 's/^x-question: //Ip'; }
for path in images/0a1b2c images/0a1b2c/s media/0a1b/poster; do
  first=$(question "$web/api/v1/$path")
  [ -n "$first" ] && [ "$first" = "$(question "$web/api/v1/$path")" ] || fail "$path is asked for again each time"
done
[ "$(question "$web/api/v1/images/0a1b2c?x=1")" = "$(question "$web/api/v1/images/0a1b2c?x=2")" ] || fail "the same picture is kept once for each ?x="
for path in chat-images/0a1b2c media/f11e; do
  [ "$(question "$web/api/v1/$path")" != "$(question "$web/api/v1/$path")" ] || fail "$path is kept in Nginx"
done
[ "$(status -H 'Range: bytes=10-19' "$web/api/v1/media/f11e")" = 206 ] || fail "a part of a video is not answered as a part"
[ -z "$(curl -s -o /dev/null -D - "$web/api/v1/images/0a1b2c" | grep -i '^x-accel' || true)" ] || fail "X-Accel-Expires goes out to the browser"
ok "public pictures are kept, private files and videos are not"
# one taken away is gone once its time is over, for everybody who asks
[ "$(status "$web/api/v1/images/0dead0")" = 200 ] || fail "the picture to be taken away is not there"
rm "$tmp/pictures/taken"
sleep 3
for _ in 1 2 3 4; do
  [ "$(status "$web/api/v1/images/0dead0")" = 404 ] || fail "a picture taken away is still sent from Nginx's copy past its time"
done
ok "a picture taken away is gone after its time"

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
