# A throwaway PostgreSQL in this container, for run.sh, e2e.sh and script.sh: its files are in memory (tmpfs), nothing
# waits for a disk, little is kept twice (shared_buffers) and the log of changes stays short (wal).
export PGHOST=127.0.0.1 PGUSER=postgres PGPASSWORD=check
POSTGRES_PASSWORD=check docker-entrypoint.sh postgres -c fsync=off -c synchronous_commit=off -c full_page_writes=off \
  -c max_connections=200 -c shared_buffers=128MB -c wal_level=minimal -c max_wal_senders=0 -c max_wal_size=128MB \
  -c min_wal_size=32MB > "$OUT/postgres.log" 2>&1 &
i=0; until pg_isready -q -h 127.0.0.1; do i=$((i + 1)); [ "$i" -lt 60 ] || { echo "临时数据库没起来（$LOGS/postgres.log）"; tail -5 "$OUT/postgres.log"; exit 1; }; sleep 1; done
