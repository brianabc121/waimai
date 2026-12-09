-- +goose Up
-- Inventory, first batch, second part (docs/INVENTORY_DESIGN.md §5.4, §6.4,
-- §7.3, §8, §21.3): what each takeout order takes besides its items (a bag,
-- a set of cutlery); how much of each stock item a store uses a day (the
-- last 28 days), for "够用几天" alerts; the reminders sent, once each; and
-- what was sold out by its stock when the store was last looked at, to tell
-- the people when it changes (and to switch it off on Grab too).

-- 每张外卖单另扣的东西: [{"stock_item_id": 1, "qty": 1000}], qty in
-- thousandths of the base unit; taken once per delivery or pickup order
ALTER TABLE inventory_settings ADD COLUMN takeout_extras JSONB NOT NULL DEFAULT '[]';
-- the store's day the daily use was last worked out (stock_daily)
ALTER TABLE inventory_settings ADD COLUMN daily_on DATE;

-- the average use a day over the last 28 days (sales and waste), in
-- thousandths; worked out each day by stock_daily. A setting of the book,
-- not the book: written directly (stock_levels_guard lets it).
ALTER TABLE stock_levels ADD COLUMN daily_use BIGINT CHECK (daily_use >= 0);

-- what was done once a store's day: a stock item's low reminder; an item
-- limited each day filled back up (refill)
CREATE TABLE stock_alerts (
    branch_id      BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    kind           TEXT NOT NULL CHECK (kind IN ('low', 'refill')),
    -- the stock item
    ref            TEXT NOT NULL,
    day            DATE NOT NULL,
    sent_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, kind, ref, day)
);

-- what was sold out by its stock when stock_alerts last looked: key is
-- 'i<item id>' or 'o<option id>'; why names the stock items short
CREATE TABLE stock_sold_out (
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    key        TEXT NOT NULL,
    why        TEXT NOT NULL DEFAULT '',
    since      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, key)
);

-- +goose Down
DROP TABLE stock_sold_out;
DROP TABLE stock_alerts;
ALTER TABLE stock_levels DROP COLUMN daily_use;
ALTER TABLE inventory_settings DROP COLUMN daily_on;
ALTER TABLE inventory_settings DROP COLUMN takeout_extras;
