-- +goose Up
-- 盘点：路线顺序和按位置分人 (docs/INVENTORY_FORM_DESIGN.md §9, Q10, Q11).
-- A count sheet keeps the order one walks the store in: its places first to
-- last and the stock items within them as they stand on the shelves (both
-- by id, what is not named after the rest as before), and who counts each
-- place (none: whoever is free). A count keeps each line's place, and who
-- said 我来盘这里 for a place (or counted there first), so several people
-- count one count at the same time, each a place.

ALTER TABLE count_sheets ADD COLUMN place_order BIGINT[] NOT NULL DEFAULT '{}';
ALTER TABLE count_sheets ADD COLUMN item_order BIGINT[] NOT NULL DEFAULT '{}';

CREATE TABLE count_sheet_places (
    sheet_id  BIGINT NOT NULL REFERENCES count_sheets(id) ON DELETE CASCADE,
    place_id  BIGINT NOT NULL REFERENCES stock_places(id) ON DELETE CASCADE,
    user_id   BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    PRIMARY KEY (sheet_id, place_id)
);

ALTER TABLE stock_count_lines ADD COLUMN place_id BIGINT REFERENCES stock_places(id) ON DELETE SET NULL;

-- who took a place of a count: place 0 is the lines kept nowhere
CREATE TABLE stock_count_claims (
    doc_id      BIGINT NOT NULL REFERENCES stock_docs(id) ON DELETE CASCADE,
    place_id    BIGINT NOT NULL DEFAULT 0,
    user_id     BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    claimed_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (doc_id, place_id)
);

-- a count item of a checklist whose sheet gives places to people: they are
-- told their places at its time
ALTER TABLE checklist_alerts DROP CONSTRAINT checklist_alerts_kind_check,
    ADD CONSTRAINT checklist_alerts_kind_check CHECK (kind IN ('start', 'at', 'before', 'late', 'escalate', 'manual', 'abnormal', 'redo', 'count'));

-- +goose Down
DELETE FROM checklist_alerts WHERE kind = 'count';
ALTER TABLE checklist_alerts DROP CONSTRAINT checklist_alerts_kind_check,
    ADD CONSTRAINT checklist_alerts_kind_check CHECK (kind IN ('start', 'at', 'before', 'late', 'escalate', 'manual', 'abnormal', 'redo'));
DROP TABLE stock_count_claims;
ALTER TABLE stock_count_lines DROP COLUMN place_id;
DROP TABLE count_sheet_places;
ALTER TABLE count_sheets DROP COLUMN item_order;
ALTER TABLE count_sheets DROP COLUMN place_order;
