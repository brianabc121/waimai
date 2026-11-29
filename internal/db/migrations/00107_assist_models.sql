-- +goose Up
-- The message assistant spends less (docs/MESSAGE_ASSISTANT_COST_DESIGN.md
-- §4, §5, §10): every step has its own model, chosen by the platform's
-- administrators; the reply's model goes by how hard the question is; the
-- debug page compares models.

-- Which reply tier answered (s, m, l) and whether the call went in a batch
-- (half price).
ALTER TABLE ai_calls ADD COLUMN tier TEXT NOT NULL DEFAULT '',
    ADD COLUMN batch BOOLEAN NOT NULL DEFAULT false;

-- An inquiry's reply tier only goes up (§4.2): changing models starts the
-- cache again. rolling_summary is what the earlier messages said, once the
-- inquiry is long (the latest 8 go to the model as they are), and
-- rolling_upto the last message it covers.
ALTER TABLE assist_cases ADD COLUMN tier TEXT NOT NULL DEFAULT '' CHECK (tier IN ('', 's', 'm', 'l')),
    ADD COLUMN tier_why TEXT NOT NULL DEFAULT '',
    ADD COLUMN rolling_summary TEXT NOT NULL DEFAULT '',
    ADD COLUMN rolling_upto BIGINT NOT NULL DEFAULT 0;
ALTER TABLE assist_call_logs ADD COLUMN tier TEXT NOT NULL DEFAULT '';

-- The models of each step, one row per save: the latest is in use, and going
-- back to a version saves it again as the newest (§5.3).
CREATE TABLE assist_model_configs (
    id            BIGSERIAL PRIMARY KEY, -- the version
    config        JSONB NOT NULL,
    note          TEXT NOT NULL DEFAULT '',
    reverted_from BIGINT,
    created_by    BIGINT REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- What a model service offers, read when an administrator tests it: the
-- models for the drop-downs and whether it takes batches (§5.2, §4.4).
-- service is a hash of the address, the format and the key.
CREATE TABLE ai_service_info (
    service    TEXT PRIMARY KEY,
    models     TEXT[] NOT NULL DEFAULT '{}',
    batch      TEXT NOT NULL DEFAULT '' CHECK (batch IN ('', 'yes', 'no')),
    checked_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Batches sent to the model service (half price, back within a day). Each
-- item says what its answer is for; the worker reads the results.
CREATE TABLE ai_batches (
    id          BIGSERIAL PRIMARY KEY,
    kind        TEXT NOT NULL,        -- what reads the answers
    -- the relay line the batch went to: its answers are read there too
    -- ('' while there is one service)
    line        TEXT NOT NULL DEFAULT '',
    external_id TEXT NOT NULL DEFAULT '',
    model       TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL CHECK (status IN ('sent', 'done', 'failed')),
    items       JSONB NOT NULL,       -- [{id, use, ref}]
    error       TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    checked_at  TIMESTAMPTZ,
    done_at     TIMESTAMPTZ
);
CREATE INDEX ai_batches_open ON ai_batches (id) WHERE status = 'sent';

-- The evaluation set: conversations with what a good answer must and must
-- not do (§5.5, §6). Seeded ones carry a key; real ones are masked first.
CREATE TABLE assist_eval_cases (
    id         BIGSERIAL PRIMARY KEY,
    key        TEXT UNIQUE,                 -- seeded cases
    kind       TEXT NOT NULL DEFAULT 'store' CHECK (kind IN ('store', 'support')),
    title      TEXT NOT NULL,
    source     TEXT NOT NULL CHECK (source IN ('seed', 'typed', 'thread', 'debug')),
    lang       TEXT NOT NULL DEFAULT '',
    messages   JSONB NOT NULL,              -- [{from, text}]
    reference  TEXT NOT NULL DEFAULT '',    -- a good answer, when someone marked one
    expect     JSONB NOT NULL DEFAULT '{}', -- {handoff, intent, must_not: [...]}
    tags       TEXT[] NOT NULL DEFAULT '{}',
    archived   BOOLEAN NOT NULL DEFAULT false,
    created_by BIGINT REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- One comparison on the debug page: one conversation, or a set of them,
-- under two to four configurations. Nothing in it reaches a customer.
CREATE TABLE assist_debug_runs (
    id           BIGSERIAL PRIMARY KEY,
    kind         TEXT NOT NULL CHECK (kind IN ('one', 'batch')),
    branch_id    BIGINT REFERENCES branches(id) ON DELETE SET NULL,
    source       TEXT NOT NULL DEFAULT '',  -- typed, thread, eval; a batch: eval set and sample
    configs      JSONB NOT NULL,            -- [{label, models}], the first is the one in use
    blind        BOOLEAN NOT NULL DEFAULT false,
    status       TEXT NOT NULL CHECK (status IN ('running', 'judging', 'done', 'failed')),
    items        INT NOT NULL DEFAULT 0,
    items_done   INT NOT NULL DEFAULT 0,
    estimate_usd NUMERIC(12, 4),
    summary      JSONB,                     -- a batch: each configuration's totals
    error        TEXT NOT NULL DEFAULT '',
    created_by   BIGINT REFERENCES users(id),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at  TIMESTAMPTZ
);
CREATE INDEX assist_debug_runs_time ON assist_debug_runs (created_at DESC);

-- One conversation of a comparison, with what the code looked up for it
-- (the same for every configuration) and the blind pick between them.
CREATE TABLE assist_debug_items (
    id           BIGSERIAL PRIMARY KEY,
    run_id       BIGINT NOT NULL REFERENCES assist_debug_runs(id) ON DELETE CASCADE,
    n            INT NOT NULL,
    eval_case_id BIGINT REFERENCES assist_eval_cases(id) ON DELETE SET NULL,
    title        TEXT NOT NULL DEFAULT '',
    messages     JSONB NOT NULL,
    lookup       JSONB,
    expect       JSONB NOT NULL DEFAULT '{}',
    reference    TEXT NOT NULL DEFAULT '',
    differs      BOOLEAN NOT NULL DEFAULT false, -- the configurations answered differently
    sampled      BOOLEAN NOT NULL DEFAULT false, -- one of the 20 for the blind comparison
    pick         INT,                            -- the configuration picked; -1: as good
    picked_by    BIGINT REFERENCES users(id),
    picked_at    TIMESTAMPTZ,
    UNIQUE (run_id, n)
);

-- One configuration's answer to one conversation.
CREATE TABLE assist_debug_results (
    id           BIGSERIAL PRIMARY KEY,
    run_id       BIGINT NOT NULL REFERENCES assist_debug_runs(id) ON DELETE CASCADE,
    item_id      BIGINT NOT NULL REFERENCES assist_debug_items(id) ON DELETE CASCADE,
    cfg          INT NOT NULL,
    route        JSONB,
    route_ok     BOOLEAN NOT NULL DEFAULT true,
    tier         TEXT NOT NULL DEFAULT '',
    tier_why     TEXT NOT NULL DEFAULT '',
    reply        TEXT NOT NULL DEFAULT '',
    stage        TEXT NOT NULL DEFAULT '',
    handed       TEXT NOT NULL DEFAULT '',
    rewritten    BOOLEAN NOT NULL DEFAULT false,
    checks       JSONB NOT NULL DEFAULT '{}',
    fields       JSONB NOT NULL DEFAULT '[]',
    input_tokens BIGINT NOT NULL DEFAULT 0,
    output_tokens BIGINT NOT NULL DEFAULT 0,
    cache_read_tokens BIGINT NOT NULL DEFAULT 0,
    millis       INT NOT NULL DEFAULT 0,
    cost_usd     NUMERIC(14, 6),
    priced       BOOLEAN NOT NULL DEFAULT true,
    error        TEXT NOT NULL DEFAULT '',
    lookup       JSONB,                     -- what the code looked up for this configuration
    calls        JSONB NOT NULL DEFAULT '[]', -- each call: step, model, tokens, time, cost
    judge_score  INT,
    judge_note   TEXT NOT NULL DEFAULT '',
    rating       TEXT CHECK (rating IN ('good', 'ok', 'bad')),
    rating_note  TEXT NOT NULL DEFAULT '',
    rated_by     BIGINT REFERENCES users(id),
    rated_at     TIMESTAMPTZ,
    UNIQUE (item_id, cfg)
);
CREATE INDEX assist_debug_results_run ON assist_debug_results (run_id, item_id, cfg);

-- +goose Down
DROP TABLE assist_debug_results;
DROP TABLE assist_debug_items;
DROP TABLE assist_debug_runs;
DROP TABLE assist_eval_cases;
DROP TABLE ai_batches;
DROP TABLE ai_service_info;
DROP TABLE assist_model_configs;
ALTER TABLE assist_call_logs DROP COLUMN tier;
ALTER TABLE assist_cases DROP COLUMN rolling_upto, DROP COLUMN rolling_summary, DROP COLUMN tier_why, DROP COLUMN tier;
ALTER TABLE ai_calls DROP COLUMN batch, DROP COLUMN tier;
