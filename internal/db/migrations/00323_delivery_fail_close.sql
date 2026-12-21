-- +goose Up
-- 送不到的外卖单第二批上（docs/DELIVERY_FAIL_DESIGN.md §4.4、§8，规则 SB3–SB5）:
-- a failed delivery closed for the customer's fault may keep some of what
-- was paid (fail_kept, at most what was paid; the store's fault keeps
-- nothing). What it kept is its takings, on the day it was paid.
ALTER TABLE orders
    ADD COLUMN fail_kept BIGINT NOT NULL DEFAULT 0 CHECK (fail_kept >= 0),
    ADD CONSTRAINT orders_fail_kept_fault CHECK (fail_kept = 0 OR (fail_fault = 'customer' AND acceptance_status = 'cancelled'));

-- 送失败损耗 (SB5): what a failed delivery closed still held of the stock
-- comes back and goes out again as waste, like 退货损耗 (void_waste)
ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_kind_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_kind_check CHECK (kind IN ('receive', 'sale', 'sale_back', 'void_waste', 'adjust',
    'cost_adjust', 'refill', 'count_gain', 'count_loss', 'waste', 'waste_back', 'receive_back', 'supplier_return',
    'make_out', 'make_in', 'transfer_out', 'transfer_in', 'fail_waste'));

-- +goose Down
ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_kind_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_kind_check CHECK (kind IN ('receive', 'sale', 'sale_back', 'void_waste', 'adjust',
    'cost_adjust', 'refill', 'count_gain', 'count_loss', 'waste', 'waste_back', 'receive_back', 'supplier_return',
    'make_out', 'make_in', 'transfer_out', 'transfer_in'));
ALTER TABLE orders DROP CONSTRAINT orders_fail_kept_fault, DROP COLUMN fail_kept;
