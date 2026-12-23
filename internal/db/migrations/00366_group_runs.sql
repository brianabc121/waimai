-- +goose Up
-- 商家拼单 (docs/MERCHANT_GROUP_ORDER_DESIGN.md §4–8, §12, §14.1): a store
-- names a place and a time, and each customer places an ordinary scheduled
-- order of their own; at the deadline the store's orders are accepted
-- together, or all refused when too few came. Only the delivery fee and the
-- minimum come from the run (SJ35, SJ36); the engine prices the rest.
CREATE TABLE group_runs (
    id           BIGSERIAL PRIMARY KEY,
    branch_id    BIGINT NOT NULL REFERENCES branches(id),
    brand_id     BIGINT NOT NULL REFERENCES brands(id),
    -- its link, /go/<code>: a group order's codes and these never meet
    code         TEXT NOT NULL,
    -- drop: to one place; pickup: at the store; own: to each one's address
    mode         TEXT NOT NULL CHECK (mode IN ('drop', 'pickup', 'own')),
    -- the place of a drop, as it was set (SJ3): the name customers read,
    -- the line on the map, where food is left when nobody comes
    place_name   TEXT NOT NULL DEFAULT '' CHECK (char_length(place_name) <= 30),
    place_line   TEXT NOT NULL DEFAULT '' CHECK (char_length(place_line) <= 300),
    place_lat    DOUBLE PRECISION,
    place_lng    DOUBLE PRECISION,
    place_shelf  TEXT NOT NULL DEFAULT '' CHECK (char_length(place_shelf) <= 50),
    serve_at     TIMESTAMPTZ NOT NULL,
    closes_at    TIMESTAMPTZ NOT NULL,
    -- the delivery fee of each order of a drop, and the minimum of each order
    -- of a drop or a pickup (SJ5, SJ6, SJ35, SJ36)
    fee          BIGINT NOT NULL DEFAULT 0 CHECK (fee >= 0),
    min_order    BIGINT NOT NULL DEFAULT 0 CHECK (min_order >= 0),
    -- 成团 (SJ7): at least so many orders, or so much of goods in all
    need_orders  INT CHECK (need_orders BETWEEN 2 AND 200),
    need_amount  BIGINT CHECK (need_amount > 0),
    max_orders   INT CHECK (max_orders BETWEEN 1 AND 999),
    note         TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 100),
    on_page      BOOLEAN NOT NULL DEFAULT false,
    wait_minutes INT NOT NULL DEFAULT 15 CHECK (wait_minutes BETWEEN 5 AND 30),
    status       TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed', 'failed', 'cancelled', 'done')),
    end_reason   TEXT NOT NULL DEFAULT '' CHECK (char_length(end_reason) <= 200),
    ended_at     TIMESTAMPTZ,
    created_by   BIGINT REFERENCES users(id),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT group_runs_place CHECK (mode <> 'drop' OR (place_name <> '' AND place_lat IS NOT NULL AND place_lng IS NOT NULL)),
    CONSTRAINT group_runs_times CHECK (closes_at < serve_at),
    CONSTRAINT group_runs_need CHECK (need_orders IS NULL OR need_amount IS NULL)
);
CREATE UNIQUE INDEX group_runs_code ON group_runs (code);
CREATE INDEX group_runs_due ON group_runs (closes_at) WHERE status = 'open';
CREATE INDEX group_runs_branch ON group_runs (branch_id, serve_at DESC);

-- 只卖这几样 (SJ8): the goods a run sells, each at most so many when cap is set
CREATE TABLE group_run_items (
    run_id  BIGINT NOT NULL REFERENCES group_runs(id) ON DELETE CASCADE,
    item_id BIGINT NOT NULL REFERENCES menu_items(id),
    cap     INT CHECK (cap BETWEEN 1 AND 9999),
    sort    INT NOT NULL DEFAULT 0,
    PRIMARY KEY (run_id, item_id)
);

-- an order of a run, and its number in it (取餐号, SJ21): no amount reads them (SJ39)
ALTER TABLE orders ADD COLUMN group_run_id BIGINT REFERENCES group_runs(id),
    ADD COLUMN run_no INT;
ALTER TABLE orders ADD CONSTRAINT orders_run_no CHECK ((group_run_id IS NULL) = (run_no IS NULL));
CREATE UNIQUE INDEX orders_group_run_no ON orders (group_run_id, run_no) WHERE group_run_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS orders_group_run_no;
ALTER TABLE orders DROP CONSTRAINT IF EXISTS orders_run_no;
ALTER TABLE orders DROP COLUMN IF EXISTS run_no, DROP COLUMN IF EXISTS group_run_id;
DROP TABLE IF EXISTS group_run_items;
DROP TABLE IF EXISTS group_runs;
