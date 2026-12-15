-- +goose Up
-- The open API, first batch (docs/OPEN_API_DESIGN.md §5, §8, §9): a
-- merchant's keys, the limits the platform sets, and what was called.

-- A key acts as an account of its own that cannot sign in (§4 rule 2):
-- "接口：<name>" is who did what it did in every record.
ALTER TABLE users ADD COLUMN kind TEXT NOT NULL DEFAULT 'person' CHECK (kind IN ('person', 'api'));

CREATE TABLE api_keys (
    id            BIGSERIAL PRIMARY KEY,
    merchant_id   BIGINT NOT NULL REFERENCES merchants(id),
    user_id       BIGINT NOT NULL UNIQUE REFERENCES users(id),
    name          TEXT NOT NULL,
    mode          TEXT NOT NULL DEFAULT 'live' CHECK (mode IN ('live', 'test')),
    -- HMAC of the key with the server's secret; the key itself is shown once
    hash          BYTEA NOT NULL UNIQUE,
    last4         TEXT NOT NULL,
    -- the key before "换一把新的" works until old_until (§5.2)
    old_hash      BYTEA,
    old_last4     TEXT NOT NULL DEFAULT '',
    old_until     TIMESTAMPTZ,
    all_branches  BOOLEAN NOT NULL DEFAULT false,
    branch_ids    BIGINT[] NOT NULL DEFAULT '{}',
    perms         TEXT[] NOT NULL DEFAULT '{}',
    -- 动钱 (Q4): currency → the most the key may move a day, in cents
    money         BOOLEAN NOT NULL DEFAULT false,
    money_caps    JSONB NOT NULL DEFAULT '{}',
    -- 顾客联系方式 (Q5)
    pii           BOOLEAN NOT NULL DEFAULT false,
    -- addresses or ranges (CIDR) it may be used from; none = anywhere
    allowed_ips   TEXT[] NOT NULL DEFAULT '{}',
    expires_at    TIMESTAMPTZ,
    created_by    BIGINT NOT NULL REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by    BIGINT REFERENCES users(id),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at    TIMESTAMPTZ,
    revoked_by    BIGINT REFERENCES users(id),
    revoke_reason TEXT NOT NULL DEFAULT '',
    -- the platform stops a key for a while (§9.2): paused_by is an admin
    paused_at     TIMESTAMPTZ,
    paused_by     BIGINT REFERENCES users(id),
    pause_reason  TEXT NOT NULL DEFAULT '',
    last_used_at  TIMESTAMPTZ,
    last_used_ip  TEXT NOT NULL DEFAULT '',
    CHECK (char_length(name) BETWEEN 1 AND 40)
);
CREATE INDEX api_keys_merchant_idx ON api_keys (merchant_id);
CREATE INDEX api_keys_old_hash_idx ON api_keys (old_hash) WHERE old_hash IS NOT NULL;

-- What the platform sets (开放平台 → 额度规则, §8.2): scope default holds the
-- defaults, merchant and key a merchant's or a key's own. A layer missing
-- keeps the default; rate is per second (heavy: per minute), burst the bucket.
CREATE TABLE api_limit_rules (
    scope      TEXT NOT NULL CHECK (scope IN ('default', 'merchant', 'key', 'partner')),
    scope_id   BIGINT NOT NULL DEFAULT 0,
    layer      TEXT NOT NULL CHECK (layer IN ('read', 'write', 'heavy', 'quarter', 'concurrent',
        'merchant', 'merchant_heavy', 'merchant_daily')),
    rate       INT NOT NULL CHECK (rate >= 0),
    burst      INT NOT NULL DEFAULT 0 CHECK (burst >= 0),
    note       TEXT NOT NULL DEFAULT '',
    updated_by BIGINT REFERENCES users(id),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (scope, scope_id, layer)
);

-- Counts per caller, route and status class (§9.3, §9.4): grain m is a
-- minute (7 days), h an hour (90 days), d a day (13 months). The counts of
-- every api process add up in the same row; hist is app.LatencyBuckets.
CREATE TABLE open_api_stats (
    grain       CHAR(1) NOT NULL CHECK (grain IN ('m', 'h', 'd')),
    bucket      TIMESTAMPTZ NOT NULL,
    key_id      BIGINT NOT NULL DEFAULT 0,
    partner_id  BIGINT NOT NULL DEFAULT 0,
    merchant_id BIGINT NOT NULL DEFAULT 0,
    method      TEXT NOT NULL,
    route       TEXT NOT NULL,
    class       INT NOT NULL,
    count       INT NOT NULL,
    limited     INT NOT NULL DEFAULT 0,
    sum_ms      BIGINT NOT NULL,
    max_ms      INT NOT NULL,
    hist        INT[] NOT NULL,
    PRIMARY KEY (grain, bucket, key_id, partner_id, merchant_id, method, route, class)
);
CREATE INDEX open_api_stats_key_idx ON open_api_stats (grain, key_id, bucket) WHERE key_id <> 0;
CREATE INDEX open_api_stats_merchant_idx ON open_api_stats (grain, merchant_id, bucket);

-- One row a request (§9.2 请求记录), without the bodies (Q20): what was
-- called, by whom, for which store, what came of it. Kept 7 days, those that
-- failed 30.
CREATE TABLE open_api_requests (
    id          BIGSERIAL PRIMARY KEY,
    at          TIMESTAMPTZ NOT NULL,
    request_id  TEXT NOT NULL,
    key_id      BIGINT NOT NULL DEFAULT 0,
    partner_id  BIGINT NOT NULL DEFAULT 0,
    merchant_id BIGINT NOT NULL DEFAULT 0,
    branch_id   BIGINT NOT NULL DEFAULT 0,
    method      TEXT NOT NULL,
    route       TEXT NOT NULL,
    status      INT NOT NULL,
    code        TEXT NOT NULL DEFAULT '',
    field       TEXT NOT NULL DEFAULT '',
    duration_ms INT NOT NULL,
    ip          TEXT NOT NULL DEFAULT '',
    idem_key    TEXT NOT NULL DEFAULT '',
    replayed    BOOLEAN NOT NULL DEFAULT false,
    limit_layer TEXT NOT NULL DEFAULT '',
    remaining   INT,
    -- what went wrong inside, for the platform only (5xx)
    message     TEXT NOT NULL DEFAULT ''
);
CREATE INDEX open_api_requests_at_idx ON open_api_requests (at DESC);
CREATE INDEX open_api_requests_key_idx ON open_api_requests (key_id, at DESC) WHERE key_id <> 0;
CREATE INDEX open_api_requests_merchant_idx ON open_api_requests (merchant_id, at DESC);
CREATE INDEX open_api_requests_rid_idx ON open_api_requests (request_id);

-- A key that may read customers' contact details leaves a trace of whose it
-- read (Q5): one row a customer a day.
CREATE TABLE api_pii_reads (
    key_id    BIGINT NOT NULL REFERENCES api_keys(id),
    day       DATE NOT NULL,
    kind      TEXT NOT NULL CHECK (kind IN ('order', 'member')),
    object_id BIGINT NOT NULL,
    PRIMARY KEY (key_id, day, kind, object_id)
);

-- Orders pulled "changed since" (§6.4 增量拉) need updated_at to move on
-- every change, whoever made it.
-- +goose StatementBegin
CREATE FUNCTION orders_touch() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.updated_at IS NOT DISTINCT FROM OLD.updated_at THEN
        NEW.updated_at := now();
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER orders_touch BEFORE UPDATE ON orders FOR EACH ROW EXECUTE FUNCTION orders_touch();
CREATE INDEX orders_branch_updated_idx ON orders (branch_id, updated_at, id);

-- +goose Down
DROP INDEX IF EXISTS orders_branch_updated_idx;
DROP TRIGGER IF EXISTS orders_touch ON orders;
DROP FUNCTION IF EXISTS orders_touch();
DROP TABLE IF EXISTS api_pii_reads, open_api_requests, open_api_stats, api_limit_rules, api_keys;
ALTER TABLE users DROP COLUMN IF EXISTS kind;
