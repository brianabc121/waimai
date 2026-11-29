-- +goose Up
-- The relay pool (docs/AI_RELAY_POOL_DESIGN.md §11.1): several token relays,
-- each with several keys. A key of a relay is a "line"; every model call
-- picks a line, and moves to another one when the line is rate limited,
-- down, or its key stops working.
CREATE TABLE ai_relays (
    id             BIGSERIAL PRIMARY KEY,
    name           TEXT NOT NULL,
    kind           TEXT NOT NULL DEFAULT 'relay' CHECK (kind IN ('relay', 'anthropic')), -- anthropic: Anthropic itself
    protocol       TEXT NOT NULL DEFAULT 'anthropic' CHECK (protocol IN ('anthropic', 'openai')),
    base_url       TEXT NOT NULL,
    tier           SMALLINT NOT NULL DEFAULT 1 CHECK (tier BETWEEN 1 AND 3), -- 1 main, 2 standby, 3 last resort
    weight         SMALLINT NOT NULL DEFAULT 100 CHECK (weight BETWEEN 1 AND 100),
    models_mode    TEXT NOT NULL DEFAULT 'all' CHECK (models_mode IN ('all', 'list')),
    models         TEXT[] NOT NULL DEFAULT '{}',   -- with models_mode list: the only models it serves
    model_map      JSONB NOT NULL DEFAULT '{}',    -- our name -> the relay's name
    fetched_models TEXT[] NOT NULL DEFAULT '{}',   -- the relay's own model list, read by the test
    fetched_at     TIMESTAMPTZ,
    price_ratio    NUMERIC(6, 3) NOT NULL DEFAULT 1 CHECK (price_ratio > 0 AND price_ratio <= 100),
    can_pdf        BOOLEAN,                        -- NULL: not tested
    can_batch      BOOLEAN,
    tested_at      TIMESTAMPTZ,
    test_ok        BOOLEAN,
    enabled        BOOLEAN NOT NULL DEFAULT true,
    note           TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by     BIGINT REFERENCES users(id),
    deleted_at     TIMESTAMPTZ                     -- no longer used; its calls keep their names
);

CREATE TABLE ai_relay_keys (
    id            BIGSERIAL PRIMARY KEY,
    relay_id      BIGINT NOT NULL REFERENCES ai_relays(id),
    note          TEXT NOT NULL DEFAULT '',
    secret        BYTEA NOT NULL,                  -- sealed with APP_SECRET, bound to ai_relay_key:<id>
    hint          TEXT NOT NULL DEFAULT '',        -- the last four characters
    rpm           INT CHECK (rpm > 0),             -- requests a minute; NULL: not set
    tpm           INT CHECK (tpm > 0),             -- tokens (in + out) a minute
    daily_usd     NUMERIC(10, 2) CHECK (daily_usd > 0),
    max_inflight  INT CHECK (max_inflight > 0),
    enabled       BOOLEAN NOT NULL DEFAULT true,   -- the administrator's switch
    state         TEXT NOT NULL DEFAULT 'ok' CHECK (state IN ('ok', 'auth', 'quota')), -- turned off by the pool
    state_reason  TEXT NOT NULL DEFAULT '',
    state_at      TIMESTAMPTZ,
    next_check_at TIMESTAMPTZ,                     -- quota: when the worker tries it again
    alerted_at    TIMESTAMPTZ,                     -- the alert webhook, at most once in 6 hours
    cool_until    TIMESTAMPTZ,
    cool_reason   TEXT NOT NULL DEFAULT '',
    learned_rpm   INT,                             -- what the relay's response headers said
    learned_tpm   INT,
    learned_at    TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at    TIMESTAMPTZ
);
CREATE INDEX ai_relay_keys_relay ON ai_relay_keys (relay_id) WHERE deleted_at IS NULL;

-- A model a relay said it does not have (404): left out for an hour.
CREATE TABLE ai_relay_model_off (
    relay_id BIGINT NOT NULL REFERENCES ai_relays(id),
    model    TEXT NOT NULL,
    until    TIMESTAMPTZ NOT NULL,
    reason   TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (relay_id, model)
);

-- What happened to the lines: cooling, probes, turned off and back on, the
-- administrator's changes. Rows are written once and never changed.
CREATE TABLE ai_relay_events (
    id         BIGSERIAL PRIMARY KEY,
    at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    relay_id   BIGINT REFERENCES ai_relays(id),
    key_id     BIGINT REFERENCES ai_relay_keys(id),
    kind       TEXT NOT NULL, -- cool, probe_ok, probe_fail, disabled, recovered, model_off, limit_learned, no_line, busy, admin
    detail     TEXT NOT NULL DEFAULT '',
    model      TEXT NOT NULL DEFAULT '',
    call_id    BIGINT,        -- ai_calls.id of the request it came from
    actor_id   BIGINT,
    actor_name TEXT NOT NULL DEFAULT ''
);
CREATE INDEX ai_relay_events_time ON ai_relay_events (id DESC);
CREATE INDEX ai_relay_events_relay ON ai_relay_events (relay_id, id DESC);
CREATE INDEX ai_relay_events_key ON ai_relay_events (key_id, id DESC);
CREATE INDEX ai_relay_events_kind ON ai_relay_events (kind, at DESC);

-- +goose StatementBegin
CREATE FUNCTION ai_relay_events_frozen() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'ai_relay_events rows are not changed';
END $$;
-- +goose StatementEnd
CREATE TRIGGER ai_relay_events_frozen BEFORE UPDATE OR DELETE ON ai_relay_events FOR EACH ROW EXECUTE FUNCTION ai_relay_events_frozen();

-- Which line each request went to. The names are a copy, so that a relay
-- taken out keeps its calls readable.
ALTER TABLE ai_calls
    ADD COLUMN relay_id     BIGINT,
    ADD COLUMN relay_key_id BIGINT,
    ADD COLUMN relay_name   TEXT NOT NULL DEFAULT '',
    ADD COLUMN key_hint     TEXT NOT NULL DEFAULT '',
    ADD COLUMN route        TEXT NOT NULL DEFAULT '',  -- why this line: sticky, weighted, round_robin, least_used, fastest, only, pinned, probe, soonest, over
    ADD COLUMN call_group   TEXT NOT NULL DEFAULT '',  -- the requests of one call share it
    ADD COLUMN switched     BOOLEAN NOT NULL DEFAULT false, -- the call went on to another line after this one
    ADD COLUMN price_ratio  NUMERIC(6, 3);
CREATE INDEX ai_calls_key ON ai_calls (relay_key_id, created_at DESC) WHERE relay_key_id IS NOT NULL;
CREATE INDEX ai_calls_group ON ai_calls (call_group) WHERE call_group <> '';

-- +goose Down
DROP INDEX ai_calls_group;
DROP INDEX ai_calls_key;
ALTER TABLE ai_calls DROP COLUMN relay_id, DROP COLUMN relay_key_id, DROP COLUMN relay_name, DROP COLUMN key_hint,
    DROP COLUMN route, DROP COLUMN call_group, DROP COLUMN switched, DROP COLUMN price_ratio;
DROP TABLE ai_relay_events;
DROP FUNCTION ai_relay_events_frozen();
DROP TABLE ai_relay_model_off;
DROP TABLE ai_relay_keys;
DROP TABLE ai_relays;
