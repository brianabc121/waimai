#!/usr/bin/env bash
# Whether CI's run has code to test (.github/workflows/ci.yml, the first step
# of the backend and e2e jobs): a pull request that changes only documents
# (docs/ and .md files, which no build or test reads) has none, and the job's
# other steps are skipped, so it passes. Everything else has, and so do the
# documents a test reads: tools/cicheck holds docs/CI_GUIDE.md to its rules
# (review bea0966 B33-7). Writes
# CODE=true or CODE=false to $GITHUB_ENV; needs the checkout's last two
# commits (fetch-depth: 2).
set -euo pipefail

code=true
if [ "${GITHUB_EVENT_NAME:-}" = pull_request ]; then
  # the pull request's merge commit against the base it would merge into
  files=$(git diff --name-only HEAD^1 HEAD)
  echo "$files"
  if [ -n "$files" ] && ! grep -qvE '^docs/|\.md$' <<< "$files" && ! grep -qx 'docs/CI_GUIDE.md' <<< "$files"; then
    code=false
  fi
fi
echo "CODE=$code"
echo "CODE=$code" >> "${GITHUB_ENV:-/dev/null}"
