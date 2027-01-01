-- +goose Up
-- 平台运营接口第一批 (docs/OPS_API_DESIGN.md §5, §6, §7, YY17, YY18): the
-- platform's keys to /ops/v1, the platform's own accounts (运营号) that the
-- keys write as, and what the keys did. No money, no balance: an account of
-- the platform orders nothing and holds nothing (YY15).

-- A key of the platform (YY1–YY5): made by a platform administrator, from
-- fixed addresses only, for 90 days at most. Only an HMAC of it is kept.
CREATE TABLE ops_keys (
    id            BIGSERIAL PRIMARY KEY,
    name          TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
    mode          TEXT NOT NULL DEFAULT 'live' CHECK (mode IN ('live', 'test')),
    hash          BYTEA NOT NULL UNIQUE,
    last4         TEXT NOT NULL,
    -- the key before "换一把新的" works until old_until (YY4)
    old_hash      BYTEA,
    old_last4     TEXT NOT NULL DEFAULT '',
    old_until     TIMESTAMPTZ,
    perms         TEXT[] NOT NULL CHECK (cardinality(perms) > 0 AND perms <@ ARRAY['accounts', 'feed', 'comment', 'post', 'chat',
        'support', 'directory', 'news', 'fx']::text[]),
    -- the accounts it may write as: these, or those of these cities; both
    -- empty is every account (YY3)
    account_ids   BIGINT[] NOT NULL DEFAULT '{}',
    plaza_ids     BIGINT[] NOT NULL DEFAULT '{}',
    allowed_ips   TEXT[] NOT NULL CHECK (cardinality(allowed_ips) > 0),
    expires_at    TIMESTAMPTZ NOT NULL,
    note          TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    created_by    BIGINT NOT NULL REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by    BIGINT REFERENCES users(id),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at    TIMESTAMPTZ,
    revoked_by    BIGINT REFERENCES users(id),
    revoke_reason TEXT NOT NULL DEFAULT '',
    paused_at     TIMESTAMPTZ,
    paused_by     BIGINT REFERENCES users(id),
    pause_reason  TEXT NOT NULL DEFAULT '',
    last_used_at  TIMESTAMPTZ,
    last_used_ip  TEXT NOT NULL DEFAULT '',
    -- told once each (YY4): it ends within 14 days, nobody used it for 30
    told_expiry_at TIMESTAMPTZ,
    told_unused_at TIMESTAMPTZ
);
CREATE INDEX ops_keys_old_hash_idx ON ops_keys (old_hash) WHERE old_hash IS NOT NULL;

-- the door counts and logs a call with an ops key under it (YY7)
ALTER TABLE open_api_stats ADD COLUMN ops_key_id BIGINT NOT NULL DEFAULT 0;
ALTER TABLE open_api_stats DROP CONSTRAINT open_api_stats_pkey;
ALTER TABLE open_api_stats ADD PRIMARY KEY (grain, bucket, key_id, partner_id, ops_key_id, merchant_id, method, route, class);
CREATE INDEX open_api_stats_ops_idx ON open_api_stats (grain, ops_key_id, bucket) WHERE ops_key_id <> 0;
ALTER TABLE open_api_requests ADD COLUMN ops_key_id BIGINT NOT NULL DEFAULT 0;
CREATE INDEX open_api_requests_ops_idx ON open_api_requests (ops_key_id, at DESC) WHERE ops_key_id <> 0;

-- An account of the platform (YY11–YY13): a customer that cannot sign in
-- (its phone is ops:<id>), that a key writes as, and that says whose it is.
-- There is no setting that shows it nowhere (§3.7): ops_label has two values.
ALTER TABLE customers DROP CONSTRAINT customers_phone_e164;
ALTER TABLE customers ADD CONSTRAINT customers_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^closed:[0-9]+$'
    OR phone ~ '^ops:[0-9]+$');
ALTER TABLE customers
    ADD COLUMN ops_at         TIMESTAMPTZ,
    ADD COLUMN ops_topic      TEXT NOT NULL DEFAULT '' CHECK (char_length(ops_topic) <= 40),
    ADD COLUMN ops_owner      BIGINT REFERENCES users(id),
    ADD COLUMN ops_note       TEXT NOT NULL DEFAULT '' CHECK (char_length(ops_note) <= 200),
    ADD COLUMN ops_intro      TEXT NOT NULL DEFAULT '' CHECK (char_length(ops_intro) <= 120),
    ADD COLUMN ops_label      TEXT NOT NULL DEFAULT 'everywhere' CHECK (ops_label IN ('everywhere', 'profile')),
    ADD COLUMN ops_label_text TEXT NOT NULL DEFAULT '' CHECK (char_length(ops_label_text) <= 6),
    ADD COLUMN ops_paused_at  TIMESTAMPTZ,
    ADD COLUMN ops_pause_why  TEXT NOT NULL DEFAULT '',
    -- the name it went by before its last change (YY21: once in 30 days)
    ADD COLUMN ops_named_at   TIMESTAMPTZ,
    ADD COLUMN ops_old_name   TEXT NOT NULL DEFAULT '',
    ADD COLUMN ops_key_id     BIGINT REFERENCES ops_keys(id),
    ADD CONSTRAINT customers_ops_phone CHECK (ops_at IS NULL OR phone ~ '^(ops|closed):[0-9]+$');
CREATE INDEX customers_ops_idx ON customers (id) WHERE ops_at IS NOT NULL;

-- "平台运营号可以评论、关注和私聊我" (YY18): on unless the customer says no
ALTER TABLE community_profiles ADD COLUMN ops_ok BOOLEAN NOT NULL DEFAULT true;

-- an account of the platform following someone (YY17): in the lists, never
-- in the numbers (YY16)
ALTER TABLE customer_follows ADD COLUMN by_ops BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE customer_favorites ADD COLUMN by_ops BOOLEAN NOT NULL DEFAULT false;

-- What a key did (YY7): one row a thing done, kept two years.
CREATE TABLE ops_actions (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    key_id      BIGINT REFERENCES ops_keys(id),
    -- or a platform administrator, in the back office
    admin_id    BIGINT REFERENCES users(id),
    account_id  BIGINT REFERENCES customers(id),
    action      TEXT NOT NULL,
    object_kind TEXT NOT NULL DEFAULT '',
    object_id   BIGINT NOT NULL DEFAULT 0,
    ref         TEXT NOT NULL DEFAULT '',
    plaza_id    BIGINT,
    detail      JSONB NOT NULL DEFAULT '{}'
);
CREATE INDEX ops_actions_at_idx ON ops_actions (at DESC);
CREATE INDEX ops_actions_account_idx ON ops_actions (account_id, at DESC) WHERE account_id IS NOT NULL;
CREATE INDEX ops_actions_key_idx ON ops_actions (key_id, at DESC) WHERE key_id IS NOT NULL;
CREATE INDEX ops_actions_day_idx ON ops_actions (action, plaza_id, at);

-- the caller's own number (ref) of a thing in a batch, done once a key (YY8)
CREATE TABLE ops_refs (
    key_id     BIGINT NOT NULL REFERENCES ops_keys(id),
    kind       TEXT NOT NULL,
    ref        TEXT NOT NULL CHECK (char_length(ref) BETWEEN 1 AND 100),
    object_id  BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (key_id, kind, ref)
);

-- the platform's numbers of the accounts and what they may do a day (YY19, YY30, YY17)
ALTER TABLE community_settings ADD COLUMN ops_rules JSONB NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE community_settings DROP COLUMN ops_rules;
DROP TABLE ops_refs;
DROP TABLE ops_actions;
ALTER TABLE customer_favorites DROP COLUMN by_ops;
ALTER TABLE customer_follows DROP COLUMN by_ops;
ALTER TABLE community_profiles DROP COLUMN ops_ok;
DROP INDEX customers_ops_idx;
ALTER TABLE customers DROP CONSTRAINT customers_ops_phone, DROP COLUMN ops_key_id, DROP COLUMN ops_old_name, DROP COLUMN ops_named_at,
    DROP COLUMN ops_pause_why, DROP COLUMN ops_paused_at, DROP COLUMN ops_label_text, DROP COLUMN ops_label, DROP COLUMN ops_intro,
    DROP COLUMN ops_note, DROP COLUMN ops_owner, DROP COLUMN ops_topic, DROP COLUMN ops_at;
ALTER TABLE customers DROP CONSTRAINT customers_phone_e164;
-- the platform's own accounts are closed ones to what came before
UPDATE customers SET phone = 'closed:' || id, closed_at = coalesce(closed_at, now()) WHERE phone ~ '^ops:';
ALTER TABLE customers ADD CONSTRAINT customers_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^closed:[0-9]+$');
DROP INDEX open_api_requests_ops_idx;
ALTER TABLE open_api_requests DROP COLUMN ops_key_id;
DROP INDEX open_api_stats_ops_idx;
DELETE FROM open_api_stats WHERE ops_key_id <> 0;
ALTER TABLE open_api_stats DROP CONSTRAINT open_api_stats_pkey;
ALTER TABLE open_api_stats DROP COLUMN ops_key_id;
ALTER TABLE open_api_stats ADD PRIMARY KEY (grain, bucket, key_id, partner_id, merchant_id, method, route, class);
DROP TABLE ops_keys;
