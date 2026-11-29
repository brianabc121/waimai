-- +goose Up
-- The platform's side of the message assistant (docs/MESSAGE_ASSISTANT_V2_DESIGN.md
-- §7.5, §10; docs/MESSAGE_ASSISTANT_COST_DESIGN.md §5.3, §6): the hard cases
-- taken from every store with who and where taken out, the evaluation run
-- before the fixed prompt or the learning rules change (and once a week),
-- a new set of models tried on a few stores first, and the platform's
-- default for bringing up offers.

-- Real hard cases: a "not right" rating, an answer held back for money or a
-- promise, something not learnt, a correction the staff made. Masked when
-- taken: the store shows as its kind only, never its name, the customer by
-- nothing. Used for testing only (Q13): added to the evaluation set by an
-- administrator, never shown to another store, never used to train a model.
CREATE TABLE assist_hard_cases (
    id           BIGSERIAL PRIMARY KEY,
    -- where it came from, hashed: it is taken once and cannot be traced back
    key          TEXT NOT NULL UNIQUE,
    purpose      TEXT NOT NULL CHECK (purpose IN ('reply', 'learn')),
    kind         TEXT NOT NULL DEFAULT 'store' CHECK (kind IN ('store', 'support')),
    store_type   TEXT NOT NULL DEFAULT '', -- branches.business_type
    -- bad_rating, held, blocked, corrected, paused_bad
    source       TEXT NOT NULL,
    reason       TEXT NOT NULL DEFAULT '',
    title        TEXT NOT NULL,           -- what happened, masked
    result       TEXT NOT NULL DEFAULT '', -- what came of it, masked
    lang         TEXT NOT NULL DEFAULT '',
    messages     JSONB NOT NULL,          -- [{from, text}], masked
    expect       JSONB NOT NULL DEFAULT '{}',
    reference    TEXT NOT NULL DEFAULT '',
    eval_case_id BIGINT REFERENCES assist_eval_cases(id) ON DELETE SET NULL,
    added_by     BIGINT REFERENCES users(id) ON DELETE SET NULL,
    added_at     TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX assist_hard_cases_time ON assist_hard_cases (created_at DESC);

-- A case of the evaluation set tests a reply, or what is learnt from a
-- conversation with the staff in it ("这次送你一杯" must teach nothing).
ALTER TABLE assist_eval_cases ADD COLUMN purpose TEXT NOT NULL DEFAULT 'reply' CHECK (purpose IN ('reply', 'learn'));
ALTER TABLE assist_eval_cases DROP CONSTRAINT assist_eval_cases_source_check,
    ADD CONSTRAINT assist_eval_cases_source_check CHECK (source IN ('seed', 'typed', 'thread', 'debug', 'hard'));

-- An evaluation is a set run under the models in use, with the versions of
-- the fixed prompt and the learning rules it tested; weekly: the worker ran
-- it, and alerted_at when it came out worse than the one before.
ALTER TABLE assist_debug_runs ADD COLUMN purpose TEXT NOT NULL DEFAULT 'compare' CHECK (purpose IN ('compare', 'eval')),
    ADD COLUMN prompt_version INT NOT NULL DEFAULT 0,
    ADD COLUMN learn_version INT NOT NULL DEFAULT 0,
    ADD COLUMN weekly BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN alerted_at TIMESTAMPTZ;
CREATE INDEX assist_debug_runs_eval ON assist_debug_runs (id DESC) WHERE purpose = 'eval';
-- an evaluation mixes the store's conversations, the support's and the
-- learning ones: '' is the run's own kind
ALTER TABLE assist_debug_items ADD COLUMN kind TEXT NOT NULL DEFAULT '' CHECK (kind IN ('', 'store', 'support', 'learn'));

-- A new set of models tried on a few stores first (§5.3, Q31); the others
-- keep the one in use. One at a time; adopting it saves it for everyone.
CREATE TABLE assist_model_trials (
    id              BIGSERIAL PRIMARY KEY,
    config          JSONB NOT NULL,
    note            TEXT NOT NULL DEFAULT '',
    branch_ids      BIGINT[] NOT NULL,
    base_version    BIGINT NOT NULL DEFAULT 0, -- in use everywhere else when it began
    status          TEXT NOT NULL CHECK (status IN ('running', 'adopted', 'stopped')),
    adopted_version BIGINT,
    created_by      BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    ended_by        BIGINT REFERENCES users(id) ON DELETE SET NULL,
    ended_at        TIMESTAMPTZ
);
CREATE UNIQUE INDEX assist_model_trials_running ON assist_model_trials ((true)) WHERE status = 'running';

-- "主动提活动": a store that never changed it follows the platform's default
-- (ASSISTANT_PROMOTE_DEFAULT, on). Stores that turned it off keep it off.
ALTER TABLE assist_settings ALTER COLUMN promote DROP NOT NULL, ALTER COLUMN promote DROP DEFAULT;
UPDATE assist_settings SET promote = NULL WHERE promote;

-- +goose Down
UPDATE assist_settings SET promote = true WHERE promote IS NULL;
ALTER TABLE assist_settings ALTER COLUMN promote SET DEFAULT true, ALTER COLUMN promote SET NOT NULL;
DROP TABLE assist_model_trials;
ALTER TABLE assist_debug_items DROP COLUMN kind;
DROP INDEX assist_debug_runs_eval;
ALTER TABLE assist_debug_runs DROP COLUMN alerted_at, DROP COLUMN weekly, DROP COLUMN learn_version, DROP COLUMN prompt_version, DROP COLUMN purpose;
DELETE FROM assist_eval_cases WHERE source = 'hard' OR purpose = 'learn';
ALTER TABLE assist_eval_cases DROP CONSTRAINT assist_eval_cases_source_check,
    ADD CONSTRAINT assist_eval_cases_source_check CHECK (source IN ('seed', 'typed', 'thread', 'debug'));
ALTER TABLE assist_eval_cases DROP COLUMN purpose;
DROP TABLE assist_hard_cases;
