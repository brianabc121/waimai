-- +goose Up
-- 员工库存权限拆开 (docs/INVENTORY_FORM_DESIGN.md §12, Q15): the one tick
-- 能收货、盘点、报损 becomes a tick for each thing a workbench person may do
-- with the stock: 查库存 (see how much is left), 收货, 报损, 盘点, 做了一批,
-- 申请退货; 收货时从钱箱付 stays the limit beside them, and needs 收货. Not
-- launched: the old tick goes, nothing is carried over.

ALTER TABLE user_branch_roles DROP COLUMN stock_daily;
ALTER TABLE user_branch_roles ADD COLUMN stock_acts TEXT[] NOT NULL DEFAULT '{}'
    CONSTRAINT user_branch_roles_stock_acts CHECK (stock_acts <@ ARRAY['view', 'receive', 'waste', 'count', 'make', 'return']::TEXT[]);
UPDATE user_branch_roles SET stock_pay_limit = NULL;
ALTER TABLE user_branch_roles ADD CONSTRAINT user_branch_roles_stock_pay
    CHECK (stock_pay_limit IS NULL OR 'receive' = ANY (stock_acts));

-- +goose Down
ALTER TABLE user_branch_roles DROP CONSTRAINT user_branch_roles_stock_pay;
ALTER TABLE user_branch_roles DROP COLUMN stock_acts;
ALTER TABLE user_branch_roles ADD COLUMN stock_daily BOOLEAN NOT NULL DEFAULT false;
