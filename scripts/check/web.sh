#!/bin/sh
# The checks of web/ in a container (docker-compose.check.yml, service web), so that they cannot take more memory than
# the container has: test all | test <part of file names> | types.
REPO=${REPO:-/repo}; OUT=${OUT:-/out}; WORK=${WORK:-/work}; MODS=${MODS:-/mods}
case "$1" in
  test) [ -n "$2" ] || { echo "test 后面写 all，或者测试文件名，例如 test 'i18n|orders'"; exit 2; } ;;
  types) ;;
  *) echo "用法：web [test all | test 文件名 | types]"; exit 2 ;;
esac
echo "准备代码……"
for f in copy mods; do tr -d '\r' < "$REPO/scripts/check/$f.sh" > "/tmp/$f.sh"; done
. /tmp/copy.sh
cd web || exit 1
. /tmp/mods.sh
start=$(date +%s)
echo "开始：$*（日志 $LOGS/web.log）"
: > "$OUT/web.log"
bad=0
one() { "$@" >> "$OUT/web.log" 2>&1 || bad=1; }
# files at once by memory, not by threads: a test file takes some 0.1 to 0.4 GB
max=$(cat /sys/fs/cgroup/memory.max 2>/dev/null); case "$max" in ''|max) max=2147483648 ;; esac
at=$((max / 536870912)); [ "$at" -ge 1 ] || at=1; [ "$at" -le "$(nproc)" ] || at=$(nproc)
if [ "$1" = types ]; then
  one node "--max-old-space-size=$((max / 1048576 * 90 / 100))" node_modules/vue-tsc/bin/vue-tsc.js --noEmit
elif [ "$2" = all ]; then
  # as the CI has it: the list in package.json, then the helper's
  list=$(node -p "require('./package.json').scripts.test.replace(/^node --test /, '')")
  case "$list" in tests/*) ;; *) echo "package.json 的 test 变了，改 scripts/check/web.sh"; exit 1 ;; esac
  one node --test --test-concurrency="$at" $list tests/helper*.test.mjs
else
  files=$(ls tests/*.test.mjs | sed 's#^tests/##; s#\.test\.mjs$##' | grep -E -- "$2" | sed 's#.*#tests/&.test.mjs#')
  [ -n "$files" ] || { echo "没有名字对得上“$2”的前端测试文件（web/tests/*.test.mjs）"; exit 1; }
  echo $files
  one node --test --test-concurrency="$at" $files
fi
secs=$(($(date +%s) - start))
# the screen has what failed and the numbers, the log has it all
if [ "$1" = types ]; then grep -E 'error|heap' "$OUT/web.log" | head -40
else grep -E '^(not ok|# (tests|pass|fail|cancelled|skipped) |ℹ (tests|pass|fail|cancelled|skipped) )|^ *✖' "$OUT/web.log" | head -60; fi
if [ "$bad" = 0 ]; then echo "全部通过，用了 $secs 秒。"; else echo "没有全过，用了 $secs 秒。"; fi
# node gave up at its own limit, a little under that of the container: 137, as if stopped for want of memory
if [ "$bad" != 0 ] && grep -q "JavaScript heap out of memory" "$OUT/web.log"; then echo "内存不够，不是代码没过。"; exit 137; fi
exit "$bad"
