#!/bin/bash
# The template lab (make theme-lab) in a container (docker-compose.check.yml, service theme-lab): the pages are built
# from the code as it is now; after a change start it again. It stops by itself after 8 hours.
REPO=${REPO:-/repo}; OUT=${OUT:-/out}; WORK=${WORK:-/work}; MODS=${MODS:-/mods}; PAGES=${PAGES:-/pages}
for f in copy mods pages; do tr -d '\r' < "$REPO/scripts/check/$f.sh" > "/tmp/$f.sh"; done
. /tmp/copy.sh
. /tmp/pages.sh
# the lab answers this machine only, which is the container: hand on what comes in from outside
node -e "require('node:net').createServer(c => { const to = require('node:net').connect(4319, '127.0.0.1'); c.pipe(to).pipe(c); c.on('error', () => to.destroy()); to.on('error', () => c.destroy()) }).listen(4318, '0.0.0.0')" &
cd web && PORT=4319 exec timeout 28800 node scripts/theme-lab.mjs
