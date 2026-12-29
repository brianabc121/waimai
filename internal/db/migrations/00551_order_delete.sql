-- +goose Up
-- 删除订单（docs/ORDER_ACTIONS_DESIGN.md）：只是从店里的订单列表收起来，订单、流水、账本、
-- 库存一行不删，能恢复。只有已经取消或拒单的单能收（没有营业额），检查约束保证这一条。
ALTER TABLE orders
    ADD COLUMN deleted_at TIMESTAMPTZ,
    ADD COLUMN deleted_by BIGINT REFERENCES users(id),
    ADD CONSTRAINT orders_deleted_closed CHECK (deleted_at IS NULL OR acceptance_status IN ('cancelled', 'rejected')),
    ADD CONSTRAINT orders_deleted_by CHECK (deleted_by IS NULL OR deleted_at IS NOT NULL);
CREATE INDEX orders_deleted ON orders (branch_id, deleted_at DESC) WHERE deleted_at IS NOT NULL;

-- +goose Down
DROP INDEX orders_deleted;
ALTER TABLE orders DROP CONSTRAINT orders_deleted_by, DROP CONSTRAINT orders_deleted_closed,
    DROP COLUMN deleted_by, DROP COLUMN deleted_at;
