-- +goose Up
-- The platform's 订单查询 page (docs/ORDER_NO_DESIGN.md §6.3, Q10): an order
-- is shown with the customer's phone cut; seeing it whole is a look the
-- platform says why for and keeps on the "查看记录" page, as opening a
-- conversation is (docs/SECURITY_DESIGN.md SEC-8). target_id is the order.
ALTER TABLE admin_view_logs DROP CONSTRAINT admin_view_logs_kind_check;
ALTER TABLE admin_view_logs ADD CONSTRAINT admin_view_logs_kind_check
    CHECK (kind IN ('store_chat', 'rider_chat', 'group', 'assist_case', 'support', 'order'));

-- +goose Down
DELETE FROM admin_view_logs WHERE kind = 'order';
ALTER TABLE admin_view_logs DROP CONSTRAINT admin_view_logs_kind_check;
ALTER TABLE admin_view_logs ADD CONSTRAINT admin_view_logs_kind_check
    CHECK (kind IN ('store_chat', 'rider_chat', 'group', 'assist_case', 'support'));
