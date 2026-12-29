#!/usr/bin/env bash
# One of the three backend jobs of CI (.github/workflows/ci.yml): part K of
# the app package's tests, cut by tools/goshard, then the packages that job
# also runs, all under -race and one package at a time on the job's own
# database (they share it and the job queue, as when it was one job).
#
#   job 1: app part 1 (the job also checks gofmt, go vet and the address sets)
#   job 2: app part 2, then every package but app and httpapi
#   job 3: app part 3, then httpapi
#
# The test binaries are built first, side by side. go test -json goes through
# goshard report: the log shows what failed (and a line every two minutes),
# the job's summary the packages and the slowest tests, and times-K.tsv every
# test's seconds (kept by the job, for GOSHARD_SHARES and goshard -times).
#
# Usage: TEST_DATABASE_URL=... tools/goshard/shard.sh K
set -uo pipefail

k=${1:?which backend job, 1 to 3}
mod=$(go list -m) || exit 2
case $k in
  1) also=() ;;
  2) # the list first: go list failing inside <( ) would leave the packages out
     # and the job green (review bea0966 B33-4)
     all=$(go list ./...) || { echo "::error::go list ./... failed"; exit 2; }
     mapfile -t also < <(grep -vx -e "$mod/internal/app" -e "$mod/internal/httpapi" <<< "$all")
     printf '%s\n' "${also[@]}" | grep -qx "$mod/internal/pricing" || { echo "::error::the small packages are not in go list's answer"; exit 2; } ;;
  3) also=("$mod/internal/httpapi") ;;
  *) echo "::error::there is no backend job $k"; exit 2 ;;
esac

go build -o "${RUNNER_TEMP:-/tmp}/goshard" ./tools/goshard || exit 2
goshard="${RUNNER_TEMP:-/tmp}/goshard"
# each job's share of the app package's tests, by how many there are. The
# checks over every order and the whole books (zz_*_test.go,
# docs/PRICING_CHECK.md §3, docs/BALANCE_CHECK.md) run at the end of every
# part, over the orders and books that part's tests made: so every order is
# checked in the part that made it.
cut=(-parts 3 -part "$k" -shares "${GOSHARD_SHARES:-1,1,1}" -every 'zz_*_test.go')
pattern=$("$goshard" run "${cut[@]}" ./internal/app) || exit 2
"$goshard" run "${cut[@]}" -list ./internal/app | sed -n "${k}p"

echo "::group::build the test binaries"
go test -race -count=1 -exec /bin/true ./internal/app "${also[@]}"
built=$?
echo "::endgroup::"
[ "$built" = 0 ] || { echo "::error::the tests do not build"; exit 1; }

failed=$(mktemp)
flags=(-json -count=1 -race -p 1 -timeout "${GO_TEST_TIMEOUT:-40m}")
{
  go test "${flags[@]}" -run "$pattern" ./internal/app || echo app >> "$failed"
  if [ ${#also[@]} -gt 0 ]; then
    go test "${flags[@]}" "${also[@]}" || echo also >> "$failed"
  fi
} 2>&1 | "$goshard" report -times "times-$k.tsv"
report=$?
if [ -s "$failed" ] || [ "$report" != 0 ]; then
  exit 1
fi
