-- +goose Up
-- 常用备注 for customers (docs/NOTE_MEMORY_DESIGN.md §7, Q10): a customer may
-- turn off keeping what they write; on by default. Turned off, what was kept
-- goes at once and nothing more is kept until they turn it on again.
ALTER TABLE customers ADD COLUMN remember_notes BOOLEAN NOT NULL DEFAULT true;

-- +goose Down
ALTER TABLE customers DROP COLUMN remember_notes;
