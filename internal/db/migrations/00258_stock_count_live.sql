-- +goose Up
-- Counting while the store is open (docs/INVENTORY_DESIGN.md §10, 27.18;
-- brian chose Q1–Q7 A on 2026-12-13).
--
-- G1. A waste waiting to be approved (待批报损) is off the shelf and still on
-- the book: a line keeps what wastes waiting held of it when it was written
-- (waiting), and what there should be is book + pending − waiting (KC9).
-- G6. Of what orders not made yet held, how much was being made (making):
-- shown, not counted differently.
-- G3. A line written with no network keeps the moment it was written on the
-- phone (written_at); within a day its book is the book of that moment, a
-- day or more and it is the book of when it came in (late).
ALTER TABLE stock_count_lines ADD COLUMN waiting BIGINT NOT NULL DEFAULT 0 CHECK (waiting >= 0);
ALTER TABLE stock_count_lines ADD COLUMN making BIGINT NOT NULL DEFAULT 0;
ALTER TABLE stock_count_lines ADD COLUMN written_at TIMESTAMPTZ;
ALTER TABLE stock_count_lines ADD COLUMN late BOOLEAN NOT NULL DEFAULT false;

-- G4. A stock item kept in several places is counted in each (a part); the
-- line is what the parts add up to, its book of when the last was written.
CREATE TABLE stock_count_parts (
    doc_id        BIGINT NOT NULL REFERENCES stock_docs(id) ON DELETE CASCADE,
    stock_item_id BIGINT NOT NULL REFERENCES stock_items(id),
    place_id      BIGINT NOT NULL REFERENCES stock_places(id),
    place         TEXT NOT NULL DEFAULT '',
    sort          INT NOT NULL DEFAULT 0,
    qty           BIGINT CHECK (qty >= 0),
    typed         TEXT NOT NULL DEFAULT '' CHECK (length(typed) <= 120),
    counted_at    TIMESTAMPTZ,
    counted_by    BIGINT REFERENCES users(id),
    written_at    TIMESTAMPTZ,
    late          BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (doc_id, stock_item_id, place_id)
);

-- G5. 轮着盘: a sheet counted a part of its items each day, every item once
-- in so many days (the A class every time).
ALTER TABLE count_sheets ADD COLUMN rotate_days INT CHECK (rotate_days BETWEEN 2 AND 60);

-- +goose Down
ALTER TABLE count_sheets DROP COLUMN rotate_days;
DROP TABLE stock_count_parts;
ALTER TABLE stock_count_lines DROP COLUMN late;
ALTER TABLE stock_count_lines DROP COLUMN written_at;
ALTER TABLE stock_count_lines DROP COLUMN making;
ALTER TABLE stock_count_lines DROP COLUMN waiting;
