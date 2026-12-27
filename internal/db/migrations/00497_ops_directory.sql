-- +goose Up
-- 平台运营接口第四批上① (docs/OPS_API_DESIGN.md §10, YY61–YY70): the
-- directory's entries a key puts in (导入), where each is from, the ones
-- that may be one there already (kept for a person to merge or let in), and
-- batches of them. No money, no balance.

-- An entry put in through /ops/v1 says where it is from (YY63): the
-- source's credit, its kind, its date and address, as its page shows it
-- ("资料来源：Overture Maps 开放数据（2026-11）"). NULL on everybody else's.
ALTER TABLE yp_entries ADD COLUMN ops_src JSONB;

-- what the key did to put it in (YY63–YY70)
CREATE TABLE ops_yp (
    entry_id    BIGINT PRIMARY KEY REFERENCES yp_entries(id) ON DELETE CASCADE,
    key_id      BIGINT NOT NULL REFERENCES ops_keys(id),
    source_id   BIGINT NOT NULL REFERENCES ops_sources(id),
    source_url  TEXT NOT NULL DEFAULT '',
    ref         TEXT NOT NULL DEFAULT '',
    job_id      BIGINT REFERENCES ops_jobs(id) ON DELETE SET NULL,
    -- its city and category, for "50 of a kind in a city first" (YY70)
    plaza_id    BIGINT NOT NULL,
    category_id BIGINT NOT NULL,
    -- the platform's day it came in on, for 2,000 a day (YY70)
    day         DATE NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX ops_yp_day_idx ON ops_yp (day);
CREATE INDEX ops_yp_trial_idx ON ops_yp (plaza_id, category_id, created_at);
CREATE INDEX ops_yp_key_idx ON ops_yp (key_id, entry_id DESC);
CREATE INDEX ops_yp_source_idx ON ops_yp (source_id);

-- One that may be an entry there already (YY65): not put in, kept for the
-- back office's 黄页 › 导入 to merge into that one (filling in what it
-- lacks), to let in as not the same, or to drop. Kept 90 days once decided.
CREATE TABLE ops_yp_held (
    id          BIGSERIAL PRIMARY KEY,
    key_id      BIGINT NOT NULL REFERENCES ops_keys(id),
    job_id      BIGINT REFERENCES ops_jobs(id) ON DELETE SET NULL,
    seq         INT,
    ref         TEXT NOT NULL DEFAULT '',
    input       JSONB NOT NULL,
    -- the entries it may be: [{"code", "name", "kind", "area", "why"}]
    same        JSONB NOT NULL DEFAULT '[]',
    status      TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'merged', 'created', 'dropped')),
    entry_id    BIGINT REFERENCES yp_entries(id) ON DELETE SET NULL,
    note        TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    decided_by  BIGINT REFERENCES users(id),
    decided_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX ops_yp_held_status_idx ON ops_yp_held (status, id DESC);
CREATE UNIQUE INDEX ops_yp_held_ref_idx ON ops_yp_held (key_id, ref) WHERE ref <> '' AND status = 'pending';

-- batches of entries (kind directory) and what each item came to
ALTER TABLE ops_jobs DROP CONSTRAINT ops_jobs_kind_check;
ALTER TABLE ops_jobs ADD CONSTRAINT ops_jobs_kind_check CHECK (kind IN ('posts', 'directory'));
ALTER TABLE ops_job_items ADD COLUMN object_id BIGINT,
    ADD COLUMN code TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE ops_job_items DROP COLUMN code, DROP COLUMN object_id;
DELETE FROM ops_jobs WHERE kind = 'directory';
ALTER TABLE ops_jobs DROP CONSTRAINT ops_jobs_kind_check;
ALTER TABLE ops_jobs ADD CONSTRAINT ops_jobs_kind_check CHECK (kind IN ('posts'));
DROP TABLE ops_yp_held;
DROP TABLE ops_yp;
ALTER TABLE yp_entries DROP COLUMN ops_src;
