-- +goose Up
-- Every request sent to a language model, through the token relay or to
-- Anthropic itself (docs/AI_USAGE_DESIGN.md): who it was for, what it was
-- for, and how many tokens it took. A resend and a failure are rows of their
-- own. Rows are written once and never changed.
CREATE TABLE ai_calls (
    id                 BIGSERIAL PRIMARY KEY,
    started_at         TIMESTAMPTZ NOT NULL,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(), -- when the answer (or the failure) came
    feature            TEXT NOT NULL,          -- menu_image_read, vision_test, relay_test, translate_menu, ...
    merchant_id        BIGINT REFERENCES merchants(id), -- NULL: the platform's own use
    branch_id          BIGINT REFERENCES branches(id),
    brand_id           BIGINT,
    actor_kind         TEXT NOT NULL DEFAULT 'system' CHECK (actor_kind IN ('staff', 'admin', 'system')),
    actor_id           BIGINT,
    actor_name         TEXT NOT NULL DEFAULT '',
    ref_kind           TEXT NOT NULL DEFAULT '', -- menu_import, ...
    ref_id             BIGINT,
    ref_item_id        BIGINT,
    detail             TEXT NOT NULL DEFAULT '',
    step               TEXT NOT NULL DEFAULT '',
    try                INT NOT NULL DEFAULT 0,   -- the caller's own try at the work
    attempt            INT NOT NULL DEFAULT 1,   -- the request within one call: resends and plainer requests
    source             TEXT NOT NULL,            -- relay, anthropic, stub, backfill
    protocol           TEXT NOT NULL DEFAULT '', -- anthropic, openai
    endpoint           TEXT NOT NULL DEFAULT '', -- the service's host
    model              TEXT NOT NULL,            -- asked for
    served_model       TEXT NOT NULL DEFAULT '', -- the one that answered, as the service says
    response_id        TEXT NOT NULL DEFAULT '', -- msg_..., chatcmpl-...
    request_id         TEXT NOT NULL DEFAULT '', -- from the response headers
    input_tokens       BIGINT NOT NULL DEFAULT 0, -- without the cache
    output_tokens      BIGINT NOT NULL DEFAULT 0,
    cache_read_tokens  BIGINT NOT NULL DEFAULT 0,
    cache_write_tokens BIGINT NOT NULL DEFAULT 0,
    usage_known        BOOLEAN NOT NULL DEFAULT true, -- false: the service did not say
    cost_usd           NUMERIC(14, 6),           -- estimate at list prices; NULL for a model without one
    millis             INT NOT NULL DEFAULT 0,
    status             TEXT NOT NULL CHECK (status IN ('ok', 'failed')),
    stop_reason        TEXT NOT NULL DEFAULT '', -- end, max_tokens, refusal
    http_status        INT NOT NULL DEFAULT 0,
    error_code         TEXT NOT NULL DEFAULT '',
    error              TEXT NOT NULL DEFAULT '',
    degraded           TEXT NOT NULL DEFAULT ''  -- what this request left out after the service turned it down
);
CREATE INDEX ai_calls_time ON ai_calls (created_at DESC);
CREATE INDEX ai_calls_merchant ON ai_calls (merchant_id, created_at DESC);
CREATE INDEX ai_calls_branch ON ai_calls (branch_id, created_at DESC);
CREATE INDEX ai_calls_ref ON ai_calls (ref_kind, ref_id) WHERE ref_id IS NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION ai_calls_frozen() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'ai_calls rows are not changed';
END $$;
-- +goose StatementEnd
CREATE TRIGGER ai_calls_frozen BEFORE UPDATE ON ai_calls FOR EACH ROW EXECUTE FUNCTION ai_calls_frozen();

-- Pictures read before there was this table: one row per picture, with the
-- tokens the picture took (a picture's resends were not kept apart then).
INSERT INTO ai_calls (started_at, created_at, feature, merchant_id, branch_id, actor_kind, actor_id, actor_name,
        ref_kind, ref_id, ref_item_id, detail, try, source, protocol, endpoint, model, input_tokens, output_tokens,
        cost_usd, status, error_code)
SELECT COALESCE(g.started_at, g.created_at), COALESCE(g.finished_at, g.created_at), 'menu_image_read', b.merchant_id, g.branch_id,
    CASE WHEN m.uploader = 'platform' THEN 'admin' WHEN m.uploaded_by IS NOT NULL THEN 'staff' ELSE 'system' END,
    m.uploaded_by, m.uploader, 'menu_import', g.import_id, g.id, g.filename, g.attempts,
    CASE WHEN g.model = 'stub' THEN 'stub' ELSE 'backfill' END,
    CASE WHEN g.model = 'stub' THEN '' ELSE 'anthropic' END,
    CASE WHEN g.model = 'stub' THEN '' ELSE 'api.anthropic.com' END,
    g.model, g.input_tokens, g.output_tokens,
    CASE g.model WHEN 'claude-opus-5-5' THEN (g.input_tokens * 4 + g.output_tokens * 20) / 1e6
                 WHEN 'claude-sonnet-5-5' THEN (g.input_tokens * 2 + g.output_tokens * 10) / 1e6
                 WHEN 'claude-haiku-5-5' THEN (g.input_tokens * 0.10 + g.output_tokens * 0.50) / 1e6 END,
    CASE WHEN g.status = 'failed' THEN 'failed' ELSE 'ok' END, g.error
FROM menu_import_images g
JOIN menu_imports m ON m.id = g.import_id
JOIN branches b ON b.id = g.branch_id
WHERE NOT g.cached AND g.model <> '' AND (g.input_tokens > 0 OR g.output_tokens > 0)
ORDER BY g.id;

-- +goose Down
DROP TABLE ai_calls;
DROP FUNCTION ai_calls_frozen();
