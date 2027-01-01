#!/bin/bash
# The project's scripts in a container (docker-compose.check.yml, services script and theme-check), for a computer
# without make, Go or Node. They work on a copy of the code; what a script is there to write is taken back into the
# folder, nothing else is.
#   script.sh 'i18n help'                       web/scripts/i18n.mjs: source | check | help | offers | zh-Hant
#   script.sh 'currency-names'                  web/scripts/currency-names.mjs
#   script.sh 'help-check'                      make help-check, and so on: open-shapes, review-status, review-prs,
#   script.sh 'theme-new KEY=gallery NAME=画廊'   review-plan, review-record (PLAN is a name: .check/review/<name>)
#   script.sh 'perf-pages /s/makati NET=1'       scripts/perf/pages.cjs and perf-open, open-pages.cjs, on the store of this
#                                               computer (http://localhost:8000)
#   script.sh theme-check 'gallery QUICK=1'     make theme-check THEME=gallery QUICK=1; all is every template
REPO=${REPO:-/repo}; OUT=${OUT:-/out}; WORK=${WORK:-/work}; MODS=${MODS:-/mods}; PAGES=${PAGES:-/pages}; DEST=${DEST:-/dest}
usage() { echo "可以跑的：i18n source|check|help|offers|zh-Hant、currency-names、help-check、open-shapes、theme-new KEY=… NAME=…、review-status、review-prs、review-plan …、review-record …、perf-pages 页面 …、perf-open 页面 …"; exit 2; }
[ "$1" != theme-check ] || { what=theme-check; shift; }
read -ra words <<< "$*"
[ -n "$what" ] || { what=${words[0]}; words=("${words[@]:1}"); }
# NAME=value; a word without = goes on with the value before it (NAME_EN=Fresh Market), or stands by itself at the front
plain=(); declare -A var=(); last=''
for w in "${words[@]}"; do
  if [[ $w =~ ^([A-Z][A-Z_]*)=(.*)$ ]]; then last=${BASH_REMATCH[1]}; var[$last]=${BASH_REMATCH[2]}
  elif [ -n "$last" ]; then var[$last]+=" $w"; else plain+=("$w"); fi
done
writes=()
case "$what" in
  i18n) case "${plain[0]}" in
      source|check) ;; help) writes=(internal/help/texts.json) ;; zh-Hant) writes=(web/src/locales/zh-Hant.json) ;;
      offers) writes=(internal/app/systexts/offer_texts.json web/src/offerText.ts) ;; *) usage ;; esac ;;
  currency-names) writes=(internal/app/systexts/currency_names.json) ;;
  theme-new) writes=(web/src/themes) ;;
  open-shapes) writes=(internal/httpapi/open_shapes.txt) ;;
  review-record) writes=(docs/reviews) ;;
  help-check|theme-check|review-status|review-plan|review-prs) ;;
  perf-pages|perf-open) [ ${#plain[@]} -gt 0 ] || usage ;;
  *) usage ;;
esac
# a plan's folder is one in .check/, by its name
if [ -n "${var[PLAN]}" ]; then
  [[ ${var[PLAN]} =~ ^[A-Za-z0-9_-]+$ ]] || { echo "PLAN 写一个名字就行，例如 PLAN=r13，会放在 .check/review/r13"; exit 2; }
  mkdir -p "$OUT/review"; var[PLAN]=$OUT/review/${var[PLAN]}
elif [[ $what == review-plan || $what == review-record ]]; then echo "要写 PLAN=名字，例如 PLAN=r13，会放在 .check/review/r13"; exit 2; fi

# reading all of the code from Windows takes ten seconds; these need little of it
case "$what" in i18n|currency-names|theme-new) COPY="./web ./internal" ;; perf-*) COPY=./scripts ;; review-*) PICTURES=1 ;; esac
echo "准备代码……"
for f in copy mods pages db; do tr -d '\r' < "$REPO/scripts/check/$f.sh" > "/tmp/$f.sh"; done
. /tmp/copy.sh
max=$(cat /sys/fs/cgroup/memory.max 2>/dev/null); case "$max" in ''|max) max=4294967296 ;; esac
export GOMEMLIMIT=$((max / 10 * 6)) GOFLAGS="-p=2 -buildvcs=false"
for w in "${writes[@]}"; do mkdir -p "/tmp/before/$(dirname "$w")"; cp -r "$w" "/tmp/before/$w" 2>/dev/null; done
# git has the copy for its files and a copy of the history: read from Windows bit by bit it is many times slower
with_git() {
  git config --global safe.directory '*'; git config --global core.autocrlf false
  cp -r "$REPO/.git" /tmp/history || return 1
  export GIT_DIR=/tmp/history GIT_WORK_TREE=$WORK
}
web() { cd "$WORK/web" && . /tmp/mods.sh; }
log=$OUT/script.log
# the settings a script knows; one it does not know was taken and forgotten, and nobody was told (review 1184f67 B33-9)
case "$what" in
  perf-pages) knows='NET LANG_CODE CPU V PASSWORD' ;; perf-open) knows='SECS HIDDEN PASSWORD' ;;
  theme-check) knows='SINCE BASE QUICK' ;; theme-new) knows='KEY NAME NAME_EN' ;;
  review-*) knows=${!var[*]} ;; *) knows='' ;;
esac
for k in "${!var[@]}"; do [[ " $knows " == *" $k "* ]] || { echo "$what 不认识 $k=…${knows:+，能写的有：$knows}"; usage; }; done
run() {
  case "$what" in
    i18n|currency-names) web && node "scripts/$what.mjs" "${plain[@]}" ;;
    theme-new) web && node scripts/theme-new.mjs "${var[KEY]}" "${var[NAME]}" ${var[NAME_EN]:+"${var[NAME_EN]}"} ;;
    help-check) (web) && make help-check ;;
    open-shapes)
      . /tmp/db.sh; psql -q -d postgres -c 'CREATE DATABASE waimai_test' || exit 1
      unset PGHOST PGUSER PGPASSWORD
      touch /tmp/shapes-before; sleep 1
      # on a database of their own a few of the other tests fail, which is all right (Makefile)
      TEST_DATABASE_URL='postgres://postgres:check@127.0.0.1:5432/waimai_test?sslmode=disable' UPDATE_OPEN_SHAPES=1 go test -count=1 -p 1 ./internal/httpapi/
      # written at the end of the run: not when it did not get that far (it did not compile; review 1184f67 B33-4)
      [ internal/httpapi/open_shapes.txt -nt /tmp/shapes-before ] || { echo "清单没有重新生成：测试没跑到最后（上面是原因）"; return 1; } ;;
    review-*)
      with_git || return 1; local a=(); for k in "${!var[@]}"; do a+=("$k=${var[$k]}"); done
      make "$what" "${a[@]}" ;;
    perf-*)
      local a=(); for k in $knows; do [ -z "${var[$k]}" ] || a+=("$k=${var[$k]}"); done
      local f=pages; [ "$what" = perf-pages ] || f=open-pages
      env BASE_URL="${SHOP_URL:-http://host.docker.internal:8000}" "${a[@]}" node "scripts/perf/$f.cjs" "${plain[@]}" ;;
    theme-check)
      local keys=("${plain[@]}") since=${var[SINCE]} base=() quick=() bad=0
      [ "${keys[*]}" != all ] || keys=()
      [ -z "${var[BASE]}" ] || base=(--base "$ALL/${var[BASE]}/theme-report")
      [ -z "${var[QUICK]}" ] || quick=(--quick --no-lighthouse)
      with_git || return 1; [ -n "$since" ] || since=$(git merge-base HEAD origin/main 2>/dev/null)
      web || return 1
      node scripts/theme-check.mjs "${keys[@]}" ${since:+--since "$since"} || return 1
      (cd "$WORK" && go test -count=1 -run TestThemesMatchTheirFiles ./internal/app/) || return 1
      # make has the types checked as well; not while a template is being made
      [ -n "${quick[*]}" ] || node --max-old-space-size=$((max / 1048576 * 85 / 100)) node_modules/vue-tsc/bin/vue-tsc.js --noEmit || return 1
      . /tmp/pages.sh; cd "$WORK/web" || return 1
      node scripts/theme-render.mjs "${keys[@]}" "${quick[@]}" "${base[@]}" ${since:+--since "$since"} --out /tmp/theme-report || bad=1
      rm -rf "$OUT/theme-report"; cp -r /tmp/theme-report "$OUT/theme-report" && echo "报告：$LOGS/theme-report/report.html"
      return "$bad" ;;
  esac
}
start=$SECONDS
echo "开始：$what ${words[*]/#PASSWORD=*/PASSWORD=…}（日志 $LOGS/script.log）"
(run) > "$log" 2>&1; code=$?
if [ "$(wc -l < "$log")" -gt 80 ]; then echo "（前面还有 $(($(wc -l < "$log") - 80)) 行，在 $LOGS/script.log）"; fi
tail -80 "$log" | cut -c1-600
if [ "$code" != 0 ]; then
  echo "没过，用了 $((SECONDS - start)) 秒，退出码 $code。没有改动任何文件。"
  if grep -q "JavaScript heap out of memory" "$log"; then echo "内存不够，不是代码没过。"; exit 137; fi
  exit "$code"
fi
cd "$WORK" || exit 1
# take back what it wrote: only what it is there to write, and not over a change somebody made meanwhile
kept=0
[ ${#writes[@]} = 0 ] || while read -r f; do
  [ -f "/tmp/before/$f" ] && cmp -s "$f" "/tmp/before/$f" && continue
  if [ -f "$DEST/$f" ]; then
    tr -d '\r' < "$DEST/$f" > /tmp/now
    cmp -s "$f" /tmp/now && continue
    [ -f "/tmp/before/$f" ] && cmp -s /tmp/now "/tmp/before/$f" || { echo "没有写 $f：运行期间有人改过它，再跑一次"; kept=1; continue; }
    if grep -q $'\r$' "$DEST/$f"; then perl -pe 's/\n/\r\n/' "$f" > /tmp/new; else cp "$f" /tmp/new; fi
  else cp "$f" /tmp/new; fi
  mkdir -p "$DEST/$(dirname "$f")" && cat /tmp/new > "$DEST/$f" && echo "写好了：$f" || kept=1
done < <(find "${writes[@]}" -type f | sort)
[ "$kept" = 0 ] || exit 1
echo "好了，用了 $((SECONDS - start)) 秒。"
