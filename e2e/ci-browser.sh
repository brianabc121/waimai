#!/usr/bin/env bash
# Chromium and the system packages it needs, for the installed playwright,
# without sitting on a slow mirror (as ci-apt.sh; review d70f746 B33-9):
#   bash e2e/ci-browser.sh
# playwright calls apt-get itself, so the limits of a download go into apt's
# own settings; a try that does not finish in a few minutes is stopped and
# made once more. As root: timeout must be able to stop apt-get, and one
# started through a sudo of playwright's own is out of its reach.
set -u
cli=node_modules/playwright/cli.js
node=$(command -v node)
printf '%s\n' 'Acquire::Retries "3";' 'Acquire::http::Timeout "30";' 'Acquire::https::Timeout "30";' 'DPkg::Lock::Timeout "120";' |
  sudo tee /etc/apt/apt.conf.d/80ci-slow-mirror > /dev/null
for try in 1 2 3; do
  if sudo timeout -k 20 480 "$node" "$cli" install-deps chromium && timeout -k 20 300 "$node" "$cli" install chromium; then
    exit 0
  fi
  echo "ci-browser: try $try did not finish, trying again" >&2
  # a try stopped half way may leave packages unpacked and not set up
  sudo dpkg --configure -a || true
  sleep 5
done
echo "ci-browser: could not install chromium" >&2
exit 1
