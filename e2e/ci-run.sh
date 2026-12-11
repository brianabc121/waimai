#!/usr/bin/env bash
# Runs one group of the e2e scripts CI runs (e2e/ci.txt) against the server at
# BASE_URL, one after another, and stops at the first that fails. The time of
# each script goes to the job's summary.
# Usage: BASE_URL=http://localhost:8080 e2e/ci-run.sh 2
set -uo pipefail

group=${1:?which group of e2e/ci.txt}
dir=$(cd "$(dirname "$0")" && pwd)
list="$dir/ci.txt"
summary=${GITHUB_STEP_SUMMARY:-/dev/null}

# every script listed once and there, so none is lost or run twice
dupes=$(grep -oE '^[^ #[]+\.cjs' "$list" | sort | uniq -d)
if [ -n "$dupes" ]; then
  echo "::error file=e2e/ci.txt::listed twice: $dupes"
  exit 1
fi
for f in $(grep -oE '^[^ #[]+\.cjs' "$list"); do
  if [ ! -f "$dir/$f" ]; then
    echo "::error file=e2e/ci.txt::no such script: e2e/$f"
    exit 1
  fi
done

{
  echo "### e2e group $group"
  echo
  echo "| script | seconds | |"
  echo "|---|---:|---|"
} >> "$summary"

in=0
n=0
total=0
while IFS= read -r line; do
  case "$line" in
    '' | '#'*) continue ;;
    '['*']')
      if [ "$line" = "[$group]" ]; then in=1; else in=0; fi
      continue
      ;;
  esac
  [ "$in" = 1 ] || continue
  file=${line%%  *}
  what=${line#*  }
  n=$((n + 1))
  echo "::group::$file: $what"
  start=$SECONDS
  node -r "$dir/patient-login.cjs" "$dir/$file" < /dev/null
  code=$?
  took=$((SECONDS - start))
  total=$((total + took))
  echo "::endgroup::"
  if [ "$code" != 0 ]; then
    echo "| $file | $took | failed |" >> "$summary"
    echo "::error title=e2e/$file failed::$what"
    exit "$code"
  fi
  echo "✓ $file ${took}s"
  echo "| $file | $took | |" >> "$summary"
done < "$list"

if [ "$n" = 0 ]; then
  echo "::error file=e2e/ci.txt::group [$group] has no scripts"
  exit 1
fi
echo "| **$n scripts** | **$total** | |" >> "$summary"
echo "group $group: $n scripts in ${total}s"
