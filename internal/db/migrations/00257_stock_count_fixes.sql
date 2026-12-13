-- +goose Up
-- Counts (docs/INVENTORY_DESIGN.md §10, 27.17; brian chose A on 2026-12-13).
--
-- 1. Two counts open at once both counting the same stock item: the one
-- taken second moved the book a second time for the same shortage (KC9).
-- A count taken bumps count_seq of every book it changed (count_doc: by
-- which count); a line keeps the count_seq of the book it was written
-- against. A line whose book was counted again since (another count taken
-- after it was written) changes nothing when its count is taken:
-- overtaken_by says which count took it first.
ALTER TABLE stock_levels ADD COLUMN count_seq BIGINT NOT NULL DEFAULT 0;
ALTER TABLE stock_levels ADD COLUMN count_doc BIGINT REFERENCES stock_docs(id);
ALTER TABLE stock_count_lines ADD COLUMN count_seq BIGINT;
ALTER TABLE stock_count_lines ADD COLUMN overtaken_by BIGINT REFERENCES stock_docs(id);

-- 3. A count is dropped a day after it was last touched (begun, a line
-- written, or asked again), no longer a day after it was begun: recount_at
-- is when it was last asked again (复盘).
ALTER TABLE stock_docs ADD COLUMN recount_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE stock_docs DROP COLUMN recount_at;
ALTER TABLE stock_count_lines DROP COLUMN overtaken_by;
ALTER TABLE stock_count_lines DROP COLUMN count_seq;
ALTER TABLE stock_levels DROP COLUMN count_doc;
ALTER TABLE stock_levels DROP COLUMN count_seq;
