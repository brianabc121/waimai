-- +goose Up
-- Review a8647ba of the open API, third batch: limits, signatures and
-- reliability (docs/OPEN_API_DESIGN.md §14.1 “审查 a8647ba 第 3 批”).

-- D-6: the order the events are published in. One fan-out at a time
-- numbers what it hands out, after the events before it were numbered and
-- committed, so a transaction that commits late gets a later number: GET
-- /open/v1/events reads by it and never passes an event still being
-- written. The events handed out already keep their order.
ALTER TABLE open_events ADD COLUMN seq BIGINT;
UPDATE open_events SET seq = id WHERE fanned_at IS NOT NULL;
CREATE UNIQUE INDEX open_events_seq_idx ON open_events (seq) WHERE seq IS NOT NULL;
CREATE INDEX open_events_merchant_seq_idx ON open_events (merchant_id, seq) WHERE seq IS NOT NULL;

-- A-5: a key changed twice within a day: the value before the one before
-- keeps its own day.
ALTER TABLE api_keys ADD COLUMN older_hash BYTEA, ADD COLUMN older_until TIMESTAMPTZ;
CREATE INDEX api_keys_older_hash_idx ON api_keys (older_hash) WHERE older_hash IS NOT NULL;

-- +goose Down
DROP INDEX api_keys_older_hash_idx;
ALTER TABLE api_keys DROP COLUMN older_hash, DROP COLUMN older_until;
DROP INDEX open_events_merchant_seq_idx;
DROP INDEX open_events_seq_idx;
ALTER TABLE open_events DROP COLUMN seq;
