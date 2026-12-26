-- 平台客服由程序接着回 (docs/OPS_API_DESIGN.md §9.1, YY49, YY50): a key with
-- "support" answers the platform's support conversations; a person of the
-- platform takes one over when the customer asks for someone (转人工), the
-- program hands it over or an administrator answers, and the key only
-- reads it then. Its address hears of new messages (support.message).
-- No money, no balance.

-- +goose Up
ALTER TABLE support_threads ADD COLUMN api_human_at TIMESTAMPTZ,
    ADD COLUMN api_human_why TEXT NOT NULL DEFAULT '' CHECK (api_human_why IN ('', 'asked', 'script', 'admin'));

ALTER TABLE ops_callbacks DROP CONSTRAINT ops_callbacks_type_check;
ALTER TABLE ops_callbacks ADD CONSTRAINT ops_callbacks_type_check
    CHECK (type IN ('ops.job.finished', 'ops.content.decided', 'ops.chat.message', 'support.message'));

-- +goose Down
DELETE FROM ops_callbacks WHERE type = 'support.message';
ALTER TABLE ops_callbacks DROP CONSTRAINT ops_callbacks_type_check;
ALTER TABLE ops_callbacks ADD CONSTRAINT ops_callbacks_type_check
    CHECK (type IN ('ops.job.finished', 'ops.content.decided', 'ops.chat.message'));
ALTER TABLE support_threads DROP COLUMN api_human_why, DROP COLUMN api_human_at;
