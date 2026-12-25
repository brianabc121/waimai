#!/usr/bin/env bash
# 每个 GET 接口：状态、字节、用时，加上它让数据库跑了几条查询、多少毫秒。
# 先预热一次再量。数据库要开 pg_stat_statements（docs/DEPLOY.md“慢查询”），量的时候别有别的请求。
# 用法：DATABASE_URL=… BASE_URL=http://localhost:8080 scripts/perf/endpoints.sh owner1 demo1234 '/merchant/branches/1/orders?scope=active' …
set -euo pipefail
: "${DATABASE_URL:?}" "${BASE_URL:=http://localhost:8080}"
user=${1:?用户名}; pass=${2:?密码}; shift 2
PGOPTIONS="-c search_path=$(psql -qAt "$DATABASE_URL" -c "SELECT extnamespace::regnamespace FROM pg_extension WHERE extname = 'pg_stat_statements'"),public"
export PGOPTIONS
dir=$(mktemp -d); trap 'rm -rf "$dir"' EXIT
curl -sSf -o /dev/null -c "$dir/jar" -H 'X-Requested-With: perf' -H 'Content-Type: application/json' \
  -d "{\"username\":\"$user\",\"password\":\"$pass\"}" "$BASE_URL/api/v1/auth/login"
printf '%-6s %9s %8s %6s %9s  %s\n' 状态 字节 秒 查询 数据库毫秒 接口
for u in "$@"; do
  curl -s -o /dev/null -b "$dir/jar" "$BASE_URL/api/v1$u"
  psql -qAt "$DATABASE_URL" -c 'SELECT pg_stat_statements_reset()' > /dev/null
  got=$(curl -s -o /dev/null -w '%{http_code} %{size_download} %{time_total}' -b "$dir/jar" "$BASE_URL/api/v1$u")
  sql=$(psql -qAt -F' ' "$DATABASE_URL" -c "SELECT coalesce(sum(calls), 0), round(coalesce(sum(total_exec_time), 0)::numeric, 1)
    FROM pg_stat_statements WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database()) AND query NOT LIKE '%pg_stat_statements%'")
  # shellcheck disable=SC2086
  printf '%-6s %9s %8s %6s %9s  %s\n' $got $sql "$u"
done
