#!/usr/bin/env bash
# Installs system packages for a CI job without sitting on a slow mirror:
#   bash e2e/ci-apt.sh ffmpeg poppler-utils
# Each download gives up after 30 seconds and is tried again, and a whole try
# that does not finish in a few minutes is stopped and made once more. Plain
# "apt-get install" waits for ever: on 2026-12-22 one job sat in it for 58
# minutes until the job's own time limit cancelled it.
set -u
opts=(-o Acquire::Retries=3 -o Acquire::http::Timeout=30 -o Acquire::https::Timeout=30 -o DPkg::Lock::Timeout=120)
for try in 1 2 3; do
  if sudo timeout -k 20 180 apt-get "${opts[@]}" update -qq &&
    sudo timeout -k 20 480 apt-get "${opts[@]}" install -y -qq --no-install-recommends "$@"; then
    exit 0
  fi
  echo "ci-apt: try $try did not finish, trying again" >&2
  # a try stopped half way may leave packages unpacked and not set up
  sudo dpkg --configure -a || true
  sleep 5
done
echo "ci-apt: could not install: $*" >&2
exit 1
