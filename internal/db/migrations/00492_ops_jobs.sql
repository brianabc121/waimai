-- +goose Up
-- 平台运营接口第二批上② (docs/OPS_API_DESIGN.md YY34, YY40, YY41, §16):
-- batches of posts written by the worker, item by item, with each item's
-- result; and what the key's own address is told (Webhook). No money, no
-- balance.

-- A batch (YY34): up to 2,000 items, at most two at work a key. Kept 30 days.
CREATE TABLE ops_jobs (
    id            BIGSERIAL PRIMARY KEY,
    key_id        BIGINT NOT NULL REFERENCES ops_keys(id),
    kind          TEXT NOT NULL CHECK (kind IN ('posts')),
    status        TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'cancelled')),
    validate_only BOOLEAN NOT NULL DEFAULT false,
    -- the items go out evenly between the two (YY40)
    spread_from   TIMESTAMPTZ,
    spread_to     TIMESTAMPTZ,
    total         INT NOT NULL CHECK (total BETWEEN 1 AND 2000),
    done          INT NOT NULL DEFAULT 0,
    -- how many came to each result
    counts        JSONB NOT NULL DEFAULT '{}',
    note          TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    locked_until  TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    started_at    TIMESTAMPTZ,
    finished_at   TIMESTAMPTZ,
    CHECK (spread_from IS NULL OR spread_to > spread_from)
);
CREATE INDEX ops_jobs_key_idx ON ops_jobs (key_id, id DESC);
CREATE INDEX ops_jobs_todo_idx ON ops_jobs (id) WHERE status IN ('queued', 'running');

-- Each item and what came of it: written (ok), waiting for a person
-- (checking), put off till its time (scheduled), put off to a later day
-- because the day was full (rolled), the same as one before (duplicate),
-- refused with why, or only checked (valid).
CREATE TABLE ops_job_items (
    job_id     BIGINT NOT NULL REFERENCES ops_jobs(id) ON DELETE CASCADE,
    seq        INT NOT NULL,
    ref        TEXT NOT NULL DEFAULT '',
    input      JSONB NOT NULL,
    status     TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'ok', 'checking', 'scheduled', 'rolled', 'duplicate',
        'refused', 'valid', 'cancelled')),
    post_id    BIGINT,
    publish_at TIMESTAMPTZ,
    error      JSONB,
    at         TIMESTAMPTZ,
    -- what the items of a batch are compared by among themselves (YY42):
    -- the address it came from, its words
    url_print  TEXT NOT NULL DEFAULT '',
    text_key   TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (job_id, seq)
);
CREATE INDEX ops_job_items_status_idx ON ops_job_items (job_id, status, seq);

-- the post a batch wrote, for 运营内容抽查's "its first ten" (YY23)
ALTER TABLE ops_posts ADD COLUMN job_id BIGINT REFERENCES ops_jobs(id) ON DELETE SET NULL;
CREATE INDEX ops_posts_job_idx ON ops_posts (job_id) WHERE job_id IS NOT NULL;

-- The key's own address (YY34, YY41): HTTPS, signed as the merchants'
-- webhooks are (Standard Webhooks) with its own secret, sealed.
ALTER TABLE ops_keys ADD COLUMN webhook_url TEXT NOT NULL DEFAULT '',
    ADD COLUMN webhook_secret BYTEA,
    ADD COLUMN webhook_last4 TEXT NOT NULL DEFAULT '';

-- What the key's address is told, tried for three days (YY10).
CREATE TABLE ops_callbacks (
    id           BIGSERIAL PRIMARY KEY,
    key_id       BIGINT NOT NULL REFERENCES ops_keys(id),
    type         TEXT NOT NULL CHECK (type IN ('ops.job.finished', 'ops.content.decided')),
    data         JSONB NOT NULL DEFAULT '{}',
    status       TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'ok', 'failed')),
    attempts     INT NOT NULL DEFAULT 0,
    next_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    locked_until TIMESTAMPTZ,
    last_code    INT NOT NULL DEFAULT 0,
    last_error   TEXT NOT NULL DEFAULT '',
    last_ms      INT NOT NULL DEFAULT 0,
    last_at      TIMESTAMPTZ,
    done_at      TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX ops_callbacks_due_idx ON ops_callbacks (next_at) WHERE status = 'pending';
CREATE INDEX ops_callbacks_key_idx ON ops_callbacks (key_id, id DESC);

-- +goose Down
DROP TABLE ops_callbacks;
ALTER TABLE ops_keys DROP COLUMN webhook_last4, DROP COLUMN webhook_secret, DROP COLUMN webhook_url;
ALTER TABLE ops_posts DROP COLUMN job_id;
DROP TABLE ops_job_items;
DROP TABLE ops_jobs;
