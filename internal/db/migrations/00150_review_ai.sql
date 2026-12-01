-- +goose Up
-- Code review 58fcf7d H6: a batch's answers are put to use and billed once.
-- When reading a batch stops halfway (the database was busy, one answer
-- failed to save), the next look starts after what was already done:
-- billed_ids are the answers whose usage was recorded, read_ids the ones
-- their reader took.
ALTER TABLE ai_batches
    ADD COLUMN billed_ids TEXT[] NOT NULL DEFAULT '{}',
    ADD COLUMN read_ids   TEXT[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE ai_batches DROP COLUMN billed_ids, DROP COLUMN read_ids;
