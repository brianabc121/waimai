-- +goose Up
-- 跑腿多交的钱要退给跑腿（docs/PRICING_CHECK.md PS12，brian 2026-12-23 选“加
-- 提示，记下退款”）: an outside courier hands the store what is to collect at
-- the door as it leaves with the order (PS5). When the order comes to less
-- afterwards (an address typed at a lower fee on the way, a discount given
-- after it left), the courier handed over more than it takes at the door: the
-- difference is the courier's, to give back once it delivered. The staff
-- record that it went back beside the money given back to customers who paid
-- in advance (P6): payee says whose it was.
ALTER TABLE order_overpaid_refunds
    ADD COLUMN payee TEXT NOT NULL DEFAULT 'customer' CHECK (payee IN ('customer', 'courier'));
-- what an order's courier handed over is looked up by order
CREATE INDEX courier_jobs_order ON courier_jobs (order_id);

-- +goose Down
DROP INDEX courier_jobs_order;
ALTER TABLE order_overpaid_refunds DROP COLUMN payee;
