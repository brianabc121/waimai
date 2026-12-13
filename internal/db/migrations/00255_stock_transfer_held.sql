-- +goose Up
-- A transfer leaves the sending store's book only when the other store takes
-- it in (brian 2026-12-13: "调货单开了后需要确认收货，才可以在入库的门市增加。
-- 对于出库的门市，需要对方确认收货才扣减，但是在库存上可以显示一个待扣减的数量",
-- docs/INVENTORY_DESIGN.md §12, 27.15, KC10). Sent, its lines are held
-- (待扣减) at the sending store: the book does not move, but what is held is
-- not there to sell, make with, count or fill up (可用 = 账面 − 待扣减);
-- taken in, the sending store's book goes down at its average cost of that
-- moment and the hold is let go; called back, the hold is let go and nothing
-- moved. The project is not live yet: transfers already on the way keep the
-- moves they had (no data kept).
ALTER TABLE stock_levels ADD COLUMN held BIGINT NOT NULL DEFAULT 0 CHECK (held >= 0);

-- +goose Down
ALTER TABLE stock_levels DROP COLUMN held;
