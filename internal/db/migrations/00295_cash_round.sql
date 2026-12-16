-- +goose Up
-- Cash taken to the smallest unit of the country's money, batch 2 below of
-- docs/CASH_CHANGE_DESIGN.md (§5.2; Q10, Q11; rules LQ4–LQ6, LQ12).
--
-- orders.cash_round: what the cash was rounded by when it was taken, after
-- every discount (the pricing engine's last stage, StageCash): taken off,
-- less than 0 when a country's rule rounded it up. The total is already
-- less it; the money ledger has a row of kind cash_round. Only cash is
-- rounded, once, when it is taken; 0 for every other way of paying.
ALTER TABLE orders ADD COLUMN cash_round BIGINT NOT NULL DEFAULT 0;

-- branches.cash_rounding: the store's own switch (店铺设置 → 现金收款凑整),
-- on unless it turned it off; off, cash is taken to the cent and what the
-- rider cannot give change for is short (P2).
ALTER TABLE branches ADD COLUMN cash_rounding BOOLEAN NOT NULL DEFAULT true;

-- +goose Down
ALTER TABLE branches DROP COLUMN cash_rounding;
ALTER TABLE orders DROP COLUMN cash_round;
