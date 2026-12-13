-- +goose Up
-- 半成品“该做了” (docs/INVENTORY_FORM_DESIGN.md §10, Q12): a semi-finished
-- item kept in stock is due to be made when its book is below the alert line
-- or will not last till closing at the last 7 days' use. “已经够了” keeps it
-- off the workbench's 库存待办 for the rest of the store's day; the people at
-- work who make batches are told once a store's day ('make').
CREATE TABLE stock_make_enough (
    branch_id      BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    stock_item_id  BIGINT NOT NULL REFERENCES stock_items(id) ON DELETE CASCADE,
    day            DATE NOT NULL,
    user_id        BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, stock_item_id, day)
);
ALTER TABLE stock_alerts DROP CONSTRAINT stock_alerts_kind_check;
ALTER TABLE stock_alerts ADD CONSTRAINT stock_alerts_kind_check
    CHECK (kind IN ('low', 'refill', 'near', 'expired', 'transit', 'make'));

-- +goose Down
DELETE FROM stock_alerts WHERE kind = 'make';
ALTER TABLE stock_alerts DROP CONSTRAINT stock_alerts_kind_check;
ALTER TABLE stock_alerts ADD CONSTRAINT stock_alerts_kind_check
    CHECK (kind IN ('low', 'refill', 'near', 'expired', 'transit'));
DROP TABLE stock_make_enough;
