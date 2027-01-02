#!/bin/bash
# The browser tests in a container (docker-compose.check.yml, service e2e), set up as in .github/workflows/ci.yml, job
# e2e-group: the built pages, the API, a new database with the demo data. The store on this computer is not touched.
#   e2e.sh 'flow|chat'   the scripts of e2e/ with such a name, one after another, on one database
#   e2e.sh all           what CI runs (e2e/ci.txt): its groups, up to three side by side, each with its own database and API
# Every script runs, also after one that failed. The screenshots are in .check/<run>/shots, what the scripts said in e2e-….log beside them.
REPO=${REPO:-/repo}; OUT=${OUT:-/out}; WORK=${WORK:-/work}; MODS=${MODS:-/mods}; PAGES=${PAGES:-/pages}
want=$1
[ -n "$want" ] || { echo "用法：e2e all，或者 e2e/ 里脚本的名字，例如 e2e 'flow|chat'"; exit 2; }
echo "准备代码……"
for f in copy mods pages db; do tr -d '\r' < "$REPO/scripts/check/$f.sh" > "/tmp/$f.sh"; done
. /tmp/copy.sh

# lib.cjs and the like are no tests: one that is opens a browser
listed=$(grep -oE '^[^ #[]+\.cjs' e2e/ci.txt)
known=$( (echo "$listed"; cd e2e && grep -l "require('playwright')" ./*.cjs | sed 's#^\./##' | sort) | awk '!seen[$0]++')
known=$(grep -vxE 'android\.cjs|patient-login\.cjs' <<< "$known")
pick=''
if [ "$want" != all ]; then
  # a whole name is that script alone, anything else a part of names
  IFS='|' read -ra parts <<< "$want"
  for w in "${parts[@]}"; do
    w=${w%.cjs}; [ -n "$w" ] || continue
    if grep -qxF -- "$w.cjs" <<< "$known"; then hit="$w.cjs"; else hit=$(sed 's/\.cjs$//' <<< "$known" | grep -E -- "$w" | sed 's/$/.cjs/'); fi
    [ -n "$hit" ] || { echo "e2e/ 里没有名字对得上“$w”的浏览器测试（android.cjs 要安卓模拟器，这里跑不了）"; exit 1; }
    pick+="$hit"$'\n'
  done
  # in CI's order, since some use what an earlier one made
  pick=$(grep -xF -- "$(sed '/^$/d' <<< "$pick")" <<< "$known")
  [ "$(wc -l <<< "$pick")" -le 60 ] || { echo "对得上的脚本有 $(wc -l <<< "$pick") 个，太多了：名字写细一点，或者用 all"; exit 2; }
fi

max=$(cat /sys/fs/cgroup/memory.max 2>/dev/null); case "$max" in ''|max) max=8589934592 ;; esac
export GOMEMLIMIT=$((max / 10 * 6)) GOFLAGS=-p=4 CGO_ENABLED=0
. /tmp/pages.sh
echo "编译后台……"
go build -o bin/ ./cmd/api ./cmd/media ./cmd/migrate ./cmd/seed ./cmd/admin > "$OUT/e2e-build.log" 2>&1 || { tail -30 "$OUT/e2e-build.log"; echo "后台没编译成"; exit 1; }
unset GOMEMLIMIT GOFLAGS

rm -rf "$OUT/shots" "$OUT"/e2e-*.log; mkdir -p "$OUT/shots"
. /tmp/db.sh
# the demo data once, a copy of it for each group
url() { echo "postgres://postgres:check@127.0.0.1:5432/$1?sslmode=disable"; }
psql -q -d postgres -c 'CREATE DATABASE demo' || exit 1
{ DATABASE_URL=$(url demo) ./bin/migrate && DATABASE_URL=$(url demo) ./bin/seed; } > "$OUT/e2e-seed.log" 2>&1 || { tail -20 "$OUT/e2e-seed.log"; echo "演示数据没建好"; exit 1; }

# ffmpeg and the .xlsx reader run in the media process, with no key in its environment (docs/SECURITY_DESIGN.md Q18)
env -i PATH="$PATH" ADDR=127.0.0.1:8090 ./bin/media > "$OUT/e2e-media.log" 2>&1 &
export E2E_S3_KEY=minioadmin E2E_S3_SECRET=minioadmin
if [ "$want" = all ] || (cd e2e && grep -lq E2E_S3_ENDPOINT $pick); then
  MINIO_ROOT_USER=$E2E_S3_KEY MINIO_ROOT_PASSWORD=$E2E_S3_SECRET minio server /tmp/minio-data --address :9000 > "$OUT/e2e-minio.log" 2>&1 &
  up=''; for _ in $(seq 60); do curl -sf http://127.0.0.1:9000/minio/health/live && up=1 && break; sleep 0.5; done
  [ -n "$up" ] || { tail "$OUT/e2e-minio.log"; echo "对象存储没起来"; exit 1; }
  S3_PROVIDER=minio S3_ENDPOINT=http://127.0.0.1:9000 S3_ACCESS_KEY_ID=$E2E_S3_KEY S3_SECRET_ACCESS_KEY=$E2E_S3_SECRET S3_BUCKET_PUBLIC=e2e-public \
    S3_BUCKET_PRIVATE=e2e-private CDN_BASE_URL=http://127.0.0.1:9000/e2e-public DATABASE_URL=$(url demo) ./bin/admin buckets >> "$OUT/e2e-minio.log" 2>&1 ||
    { tail "$OUT/e2e-minio.log"; echo "对象存储没建好"; exit 1; }
  export E2E_S3_ENDPOINT=http://127.0.0.1:9000
fi

# theme_check.cjs draws every template in full, some 12 minutes, unless it can tell from git what changed: here that is
# what the code has that main had not when the branch left it, as for a pull request, the commits of the branch too
# (review 1184f67 B33-6); without an origin/main, what the last commit has not. (Every file from Windows counts as a
# program: fileMode.)
if [ "$want" = all ] || grep -qx theme_check.cjs <<< "$pick"; then
  if (git config --global safe.directory '*' && git init -q . && git config core.autocrlf false && git config core.fileMode false &&
    git config user.name check &&
    git config user.email check@localhost && git remote add origin "file://$REPO/.git" && git config remote.origin.fetch HEAD &&
    base=$(git -C "$REPO" merge-base HEAD origin/main 2>/dev/null || echo HEAD) && echo "since $base" &&
    git fetch -q --no-tags --depth=1 --upload-pack='git -c uploadpack.allowAnySHA1InWant=true upload-pack' origin "$base" && git reset -q --soft FETCH_HEAD && git add -A . &&
    git commit -q --allow-empty -m changes) > "$OUT/e2e-git.log" 2>&1; then export GITHUB_EVENT_NAME=pull_request; fi
fi

# serve and run the scripts named on stdin: the group's number
group() {
  local n=$1 port=$((8079 + $1)) log="$OUT/e2e-$1.log" api="$OUT/e2e-api-$1.log" list ok='' f t code lost=0 mark=''
  [ "$groups" = 1 ] || mark="[$n] "
  list=$(cat)
  psql -q -d postgres -c "CREATE DATABASE g$n TEMPLATE demo" || return 1
  export DATABASE_URL BASE_URL=http://localhost:$port; DATABASE_URL=$(url "g$n")
  # the feature helper's button stays out of the other scripts' way: e2e/helper.cjs turns it on and back off
  ADDR=127.0.0.1:$port MEDIA_URL=http://127.0.0.1:8090 STATIC_DIR=web/dist EMBED_WORKER=true OTP_DEV_ECHO=true GOOGLE_MAPS_API_KEY=stub \
    MENU_VISION_MODEL=stub FX_SOURCE=stub SEO_NOINDEX=false PAGE_CACHE_SECONDS=0 NEWS_FETCH_LOCAL=true GEO_TRUST_LOCAL=true WEBHOOK_LOCAL=true TELEGRAM_API=http://127.0.0.1:8099 \
    THEME_DEV=true CF_IPCOUNTRY_TRUSTED=true HELPER_CUSTOMER_ON=false HELPER_MERCHANT_ON=false HELPER_WORK_ON=false HELPER_ADMIN_ON=false \
    LIVEKIT_URL=ws://127.0.0.1:7880 LIVEKIT_API_KEY=e2e LIVEKIT_API_SECRET=e2e-secret-e2e-secret-e2e-secret-0001 ./bin/api > "$api" 2>&1 &
  local pid=$!
  for _ in $(seq 60); do curl -sf "$BASE_URL/api/v1/config" > /dev/null && ok=1 && break; sleep 0.5; done
  [ -n "$ok" ] || { tail -20 "$api"; echo "${mark}后台没起来"; return 1; }
  : > "$log"
  for f in $list; do
    t=$SECONDS; echo "===== $f" >> "$log"
    SHOTS_DIR="$OUT/shots" timeout -k 10 1800 node -r ./e2e/patient-login.cjs "e2e/$f" < /dev/null > "/tmp/said-$n" 2>&1; code=$?
    cat "/tmp/said-$n" >> "$log"; t=$((SECONDS - t))
    if [ "$code" = 0 ]; then echo "${mark}✓ ${f%.cjs}  $t 秒"
    else
      echo "${mark}✗ ${f%.cjs}  $t 秒，退出码 $code。最后几行："; tail -12 "/tmp/said-$n" | cut -c1-400 | sed 's/^/      /'
      lost=1; echo "$f" >> /tmp/lost
      kill -0 "$pid" 2>/dev/null || { echo "${mark}后台自己停了（$LOGS/e2e-api-$n.log），后面的不跑了"; tail -5 "$api" | cut -c1-400; echo "（没跑完）" >> /tmp/lost; break; }
    fi
    echo "$f" >> /tmp/ran
  done
  kill "$pid" 2>/dev/null
  return "$lost"
}

start=$SECONDS; : > /tmp/lost; : > /tmp/ran; bad=0
if [ "$want" = all ]; then
  # a browser, its API and its database take some 1.5 GB
  groups=$(grep -cE '^\[[0-9]+\]' e2e/ci.txt); at=$(((max / 1048576 - 1000) / 1500)); [ "$at" -ge 1 ] || at=1; [ "$at" -le 3 ] || at=3
  echo "开始：e2e/ci.txt 里 $(wc -l <<< "$listed") 个脚本，分 $groups 组，同时跑 $at 组（日志 $LOGS/e2e-1.log 到 e2e-$groups.log，截图 $LOGS/shots）"
  for n in $(seq "$groups"); do
    while [ "$(jobs -rp | grep -cxF -f <(printf '%s\n' "${running[@]:-none}"))" -ge "$at" ]; do sleep 1; done
    awk -v g="[$n]" '/^\[/ { on = $0 == g; next } on && /^[^ #]+\.cjs/ { print $1 }' e2e/ci.txt > "/tmp/list-$n"
    group "$n" < "/tmp/list-$n" & running+=($!)
  done
  for p in "${running[@]}"; do wait "$p" || bad=1; done
  [ "$(sort -u /tmp/ran | wc -l)" = "$(wc -l <<< "$listed")" ] || { echo "只跑了 $(sort -u /tmp/ran | wc -l) 个，应该是 $(wc -l <<< "$listed") 个"; bad=1; }
else
  groups=1
  echo "开始：$(wc -l <<< "$pick") 个脚本（日志 $LOGS/e2e-1.log，截图 $LOGS/shots）"
  group 1 <<< "$pick" || bad=1
fi
took=$((SECONDS - start))
if [ "$bad" = 0 ]; then echo "全部通过，$(wc -l < /tmp/ran) 个脚本，用了 $took 秒。"
else echo "没有全过，用了 $took 秒。没过的：$(sed 's/\.cjs$//' /tmp/lost | tr '\n' ' ')"; echo "同一组里排在后面的，可能是受前面没过的影响：可以单独再跑一次看。"; fi
exit "$bad"
