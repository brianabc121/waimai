-- +goose Up
-- The money pages of a store (docs/PERFORMANCE_DESIGN.md P10): the rows of
-- the days asked for, not everything the store ever took.

-- cash handed in on a day
CREATE INDEX cash_collections_reconciled ON cash_collections (branch_id, reconciled_at) WHERE reconciled_at IS NOT NULL;
-- welcome-back coupons given on a day
CREATE INDEX customer_coupons_repurchase_day ON customer_coupons (branch_id, issued_at) WHERE source = 'repurchase';
-- orders paid in advance that may have taken in too much (app.owedBackSQL has the same words)
CREATE INDEX orders_overpaid ON orders (branch_id) WHERE payment_method = 'prepaid' AND amount_received IS NOT NULL
    AND amount_received + credit_paid > (CASE WHEN acceptance_status IN ('cancelled', 'rejected') THEN fail_kept ELSE total END);

-- +goose Down
DROP INDEX orders_overpaid;
DROP INDEX customer_coupons_repurchase_day;
DROP INDEX cash_collections_reconciled;
