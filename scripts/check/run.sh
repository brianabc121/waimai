#!/bin/sh
# The money checks in a container (docker-compose.check.yml): a copy of the code, a new database, make, and what came
# of it. balance (default) and pricing run the tests of internal/app in several groups at once (parallel.mjs); serial is
# balance the old way, one after another, to compare with; quick <test names> in whichever packages have them; vet is
# gofmt and go vet.
REPO=${REPO:-/repo}; OUT=${OUT:-/out}; WORK=${WORK:-/work}
what=${1:-balance}
case "$what" in
  balance|pricing|serial|vet) ;;
  quick) [ -n "$2" ] || { echo "quick 后面写测试名，例如 quick 'ZLS|TestOrder'"; exit 2; } ;;
  *) echo "用法：check [balance | pricing | serial | vet | quick 测试名]"; exit 2 ;;
esac
echo "准备代码……"
for f in copy db; do tr -d '\r' < "$REPO/scripts/check/$f.sh" > "/tmp/$f.sh"; done
. /tmp/copy.sh
# compiling internal/app takes some 4 GB by itself, so only a few packages at once, not one a thread
max=$(cat /sys/fs/cgroup/memory.max 2>/dev/null); case "$max" in ''|max) max=8589934592 ;; *) export GOMEMLIMIT=$((max / 10 * 6)) ;; esac
if [ "$max" -ge 6442450944 ]; then export GOFLAGS=-p=4; else export GOFLAGS=-p=2; fi
if [ "$what" = vet ]; then
  bad=0
  f=$(gofmt -l .); [ -z "$f" ] || { echo "gofmt 要改的文件："; echo "$f"; bad=1; }
  go vet ./... > "$OUT/last.log" 2>&1 || { tail -60 "$OUT/last.log"; bad=1; }
  if [ "$bad" = 0 ]; then echo "gofmt 和 go vet 都通过。"; else echo "没有全过。"; fi
  exit "$bad"
fi
# the packages that have a test of such a name, those with a database last and one at a time: they share one
if [ "$what" = quick ]; then
  top=$(printf '%s' "$2" | sed 's#/[^|]*##g')
  pkgs='' dbs=''
  for d in $(find . -name '*_test.go' -not -path './web/*' | sed 's#/[^/]*$##' | sort -u); do
    cat "$d"/*_test.go | grep -oE '^func (Test|Example|Fuzz)[[:alnum:]_]*' | cut -d' ' -f2 | grep -qE -- "$top" || continue
    if grep -q TEST_DATABASE_URL "$d"/*_test.go; then dbs="$dbs $d/"; else pkgs="$pkgs $d/"; fi
  done
  [ -n "$pkgs$dbs" ] || { echo "没有名字对得上“$2”的 Go 测试"; exit 1; }
  echo "要跑的包：$pkgs$dbs"
  at=4; [ "$(echo $dbs | wc -w)" -le 1 ] || at=1
fi
if [ "$what" = quick ] && [ -z "$dbs" ]; then :; else
  . /tmp/db.sh
  psql -q -d postgres -c 'CREATE DATABASE waimai_test' || exit 1
  export TEST_DATABASE_URL="postgres://$PGUSER:$PGPASSWORD@$PGHOST:5432/waimai_test?sslmode=disable"
  # the tests make their own connection from the address alone
  unset PGHOST PGUSER PGPASSWORD
fi
if [ "$what" = quick ] && [ -n "$dbs" ]; then
  # the tables first, so that the numbers of the rows can start further on (ids.sql); the tests find them there
  mkdir -p cmd/zz-check-migrate
  cat > cmd/zz-check-migrate/main.go <<'GO'
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/brianabc121/waimai/internal/db"
)

func main() {
	if err := db.Migrate(context.Background(), os.Getenv("TEST_DATABASE_URL")); err != nil {
		fmt.Println("migrate:", err)
		os.Exit(1)
	}
}
GO
  go run ./cmd/zz-check-migrate > "$OUT/last.log" 2>&1 && psql -q -v ON_ERROR_STOP=1 "$TEST_DATABASE_URL" -f scripts/check/ids.sql >> "$OUT/last.log" 2>&1 ||
    { echo "临时数据库的表没建好："; tail -20 "$OUT/last.log"; exit 1; }
  rm -rf cmd/zz-check-migrate
fi
# whatever time the Makefile gives internal/app, twice that and more: this computer may be slower (review 1184f67 B33-2)
sed -E 's/-timeout [0-9]+m/-timeout 120m/' Makefile > Makefile.check
grep -q -- '-timeout 120m .*internal/app' Makefile.check || { echo "Makefile 里跑 internal/app 的那一行没有 -timeout 了，放宽不了时限：改 scripts/check/run.sh"; exit 1; }
: > "$OUT/last.log"  # not what an earlier run said (B33-5)
start=$(date +%s)
echo "开始：$what（日志 $LOGS/last.log）"
case "$what" in
  # packages at once, unless two have the database: httpapi has tests that need what those of app leave, so app goes
  # first, as in ./...
  quick) set -- go test -count=1 -p "$at" -timeout 60m -run "$2" $pkgs $dbs ;;
  serial) set -- make -f Makefile.check balance-check ;;
  *) set -- ;;
esac
# why a test failed: its lines stand after its name, with -v before it
cat > /tmp/why.awk <<'AWK'
/^ *--- FAIL|^panic:|^not ok/ { print; printf "%s", b; b = ""; n = 8; next }
/^=== RUN|^ *--- / { b = ""; n = 0; next }
/^ / { if (n > 0) { print; n-- } else if (length(b) < 1500) b = b $0 "\n"; next }
{ n = 0 }
AWK
# the log has it all; the screen the results
if [ $# = 0 ]; then OUT="$OUT" node scripts/check/parallel.mjs "$what"; echo $? > /tmp/code; else
{ "$@" 2>&1; echo $? > /tmp/code; } | tee "$OUT/last.log" | grep --line-buffered -E '^(ok|FAIL|---? ?FAIL|--- FAIL|panic:|go test|make:|# (pass|fail) |not ok)'
fi
code=$(cat /tmp/code); mins=$(( ($(date +%s) - start) / 60 ))
{ echo; if [ "$code" = 0 ]; then echo "全部通过，用了 $mins 分钟。"; else echo "没有全过，用了 $mins 分钟。没过的："; awk -f /tmp/why.awk "$OUT/last.log" | cut -c1-600 | head -60; fi; } > /tmp/sum
cat /tmp/sum; cat /tmp/sum >> "$OUT/last.log"
exit "$code"
