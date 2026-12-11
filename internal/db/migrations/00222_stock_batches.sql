-- +goose Up
-- Inventory, fourth batch, second part (docs/INVENTORY_DESIGN.md §13, Q17):
-- shelf life. A stock item may be kept by its expiry (管保质期): goods
-- coming in carry an expiry date (written, or the day they came + so many
-- days), and the store's book of it is held in batches. Whatever goes out
-- (sold, written off, used to make, counted short) takes the batch that
-- expires first (先到期先出; a write-off of an expired batch takes that
-- batch); whatever comes back without a date fills the earliest batch that
-- has room, the rest a batch of no date. A batch's goods left add up to the
-- book while it is not below zero (KC2). The cost stays the average cost,
-- not by batch (Q10). Near the expiry (N days before, 3 by default) the
-- store is told; past it, told to write it off (reason 过期).

ALTER TABLE stock_items ADD COLUMN expiry BOOLEAN NOT NULL DEFAULT false;
-- how many days it keeps from the day it came in or was made (NULL: the
-- date is written each time; 0: the same day)
ALTER TABLE stock_items ADD COLUMN shelf_days INT CHECK (shelf_days BETWEEN 0 AND 3650);
-- told this many days before it expires
ALTER TABLE stock_items ADD COLUMN near_days INT NOT NULL DEFAULT 3 CHECK (near_days BETWEEN 0 AND 60);

CREATE TABLE stock_batches (
    id             BIGSERIAL PRIMARY KEY,
    branch_id      BIGINT NOT NULL REFERENCES branches(id),
    stock_item_id  BIGINT NOT NULL REFERENCES stock_items(id),
    -- NULL: not known (the book when expiry was turned on, a count gain, goods
    -- back with no room in their batch)
    expires_on     DATE,
    qty_in         BIGINT NOT NULL CHECK (qty_in > 0),
    left_qty       BIGINT NOT NULL CHECK (left_qty >= 0 AND left_qty <= qty_in),
    -- the receipt, the batch made or the opening it came with
    doc_id         BIGINT REFERENCES stock_docs(id),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX stock_batches_level ON stock_batches (branch_id, stock_item_id, expires_on NULLS FIRST, id);
CREATE INDEX stock_batches_left ON stock_batches (branch_id, expires_on) WHERE left_qty > 0;

-- a receipt line's expiry; a write-off line of an expired batch
ALTER TABLE stock_doc_lines ADD COLUMN expires_on DATE;
ALTER TABLE stock_doc_lines ADD COLUMN batch_id BIGINT REFERENCES stock_batches(id);

-- near (临期) and expired (过期) told once a day a batch
ALTER TABLE stock_alerts DROP CONSTRAINT stock_alerts_kind_check;
ALTER TABLE stock_alerts ADD CONSTRAINT stock_alerts_kind_check CHECK (kind IN ('low', 'refill', 'near', 'expired'));

-- +goose Down
DELETE FROM stock_alerts WHERE kind IN ('near', 'expired');
ALTER TABLE stock_alerts DROP CONSTRAINT stock_alerts_kind_check;
ALTER TABLE stock_alerts ADD CONSTRAINT stock_alerts_kind_check CHECK (kind IN ('low', 'refill'));
ALTER TABLE stock_doc_lines DROP COLUMN batch_id;
ALTER TABLE stock_doc_lines DROP COLUMN expires_on;
DROP TABLE stock_batches;
ALTER TABLE stock_items DROP COLUMN near_days;
ALTER TABLE stock_items DROP COLUMN shelf_days;
ALTER TABLE stock_items DROP COLUMN expiry;
