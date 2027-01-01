# The built pages (web/dist) for e2e.sh, script.sh and lab.sh, in $WORK: built once and kept in $PAGES until something
# they are made of changes. Packing them takes 3 GB and most of a minute. Whoever reads this in holds on to the pages
# it got (descriptor 7) until it ends, so that the next one does not clear them away under it.
cd "$WORK/web" || exit 1
. /tmp/mods.sh
of=$( (cd "$WORK" && node -v && find web internal/app/systexts -type f -not -path 'web/tests/*' -not -path '*/node_modules/*' | LC_ALL=C sort | tr '\n' '\0' | xargs -0 sha256sum) | sha256sum | cut -c1-16)
exec 9> "$PAGES/.lock"; flock 9  # one at a time, the next finds them there
if [ ! -f "$PAGES/$of/ok" ]; then
  echo "打包网页（网页代码变了才打）……"
  t=$(date +%s)
  NODE_OPTIONS=--max-old-space-size=4096 npm run build:pages > /tmp/pages.log 2>&1 || {
    code=$?; tail -30 /tmp/pages.log; echo "网页没打包成"
    if grep -q "heap out of memory" /tmp/pages.log; then echo "内存不够，不是代码没过。"; exit 137; fi
    exit "$code"; }
  rm -rf "${PAGES:?}/$of"; mkdir -p "$PAGES/$of" && cp -r dist "$PAGES/$of/" && touch "$PAGES/$of/ok"
  # the last three, and those in use: the template lab is open for hours (review 1184f67 B33-3)
  ls -1t "$PAGES" | tail -n +4 | while read -r old; do
    [ ! -f "$PAGES/$old/ok" ] || flock -n "$PAGES/$old/ok" true || continue
    rm -rf "${PAGES:?}/$old"
  done
  echo "网页打包好了，$(($(date +%s) - t)) 秒"
fi
touch "$PAGES/$of"
exec 7< "$PAGES/$of/ok"; flock -s 7; exec 9>&-  # held before the next one may clear up
rm -rf dist && ln -s "$PAGES/$of/dist" dist
cd "$WORK" || exit 1
