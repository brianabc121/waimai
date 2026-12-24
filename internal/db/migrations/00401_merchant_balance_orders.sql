-- +goose Up
-- 商家余额：订单一完成就进 (docs/PLATFORM_FEE_DESIGN.md §13.7; rule W70 of
-- docs/BALANCE_CHECK.md). What the platform's coupons took off an order goes
-- into the merchant's balance the moment the order is completed, one journal
-- per order (mb_coupon:o<order id>), not once a month with the statement.
-- The month's statement is still written: a summary to check against, which
-- books nothing.

-- subsidy_booked: what of the order's platform_subsidy is in its merchant's
-- balance, by the order's own journal; NULL before the order is completed
-- (and for an order the platform's coupons took nothing off).
-- subsidy_statement_id: an order from before, whose month's statement went
-- into the balance whole (00400): it stays there by the statement's journal
-- (mb_coupon:<statement id>) and is never booked a second time by itself.
ALTER TABLE orders ADD COLUMN subsidy_booked BIGINT CHECK (subsidy_booked > 0),
    ADD COLUMN subsidy_statement_id BIGINT REFERENCES platform_settlements(id),
    ADD CONSTRAINT orders_subsidy_once CHECK (subsidy_booked IS NULL OR subsidy_statement_id IS NULL);
UPDATE orders o SET subsidy_statement_id = s.id
    FROM platform_settlements s JOIN branches b ON b.id = s.branch_id
    WHERE s.booked_at IS NOT NULL AND o.branch_id = s.branch_id AND o.currency = s.currency
        AND o.platform_subsidy > 0 AND o.order_type <> 'platform'
        AND (o.fulfillment_status IN ('delivered', 'picked_up') OR o.service_status = 'done')
        AND (o.completed_at AT TIME ZONE b.timezone) >= s.month
        AND (o.completed_at AT TIME ZONE b.timezone) < (s.month + interval '1 month');
-- the completed orders whose coupons are not in a balance yet: the ones
-- from before this, which the worker's next round books, and none after
CREATE INDEX orders_subsidy_unbooked ON orders (id)
    WHERE platform_subsidy > 0 AND subsidy_booked IS NULL AND subsidy_statement_id IS NULL AND completed_at IS NOT NULL
        AND order_type <> 'platform';
CREATE INDEX orders_subsidy_statement ON orders (subsidy_statement_id) WHERE subsidy_statement_id IS NOT NULL;
-- no statement waits to be booked any more
DROP INDEX platform_settlements_unbooked;

-- +goose Down
CREATE INDEX platform_settlements_unbooked ON platform_settlements (id) WHERE booked_at IS NULL;
DROP INDEX orders_subsidy_statement;
DROP INDEX orders_subsidy_unbooked;
ALTER TABLE orders DROP CONSTRAINT orders_subsidy_once, DROP COLUMN subsidy_statement_id, DROP COLUMN subsidy_booked;
