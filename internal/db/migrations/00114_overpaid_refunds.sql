-- +goose Up
-- Money given back to a customer who paid in advance more than the order came
-- to in the end: dishes were taken off a staff order marked as paid (codex
-- review 979ad91, N3; docs/PRICING_CHECK.md P6). The money goes back outside
-- the system, the way it was paid; this records that the staff gave it back.
-- It is no refund by dish (order_refunds): the order's amount already left
-- those dishes out.
CREATE TABLE order_overpaid_refunds (
    id          BIGSERIAL PRIMARY KEY,
    order_id    BIGINT NOT NULL REFERENCES orders(id),
    branch_id   BIGINT NOT NULL REFERENCES branches(id),
    amount      BIGINT NOT NULL CHECK (amount > 0),
    pay_type    TEXT NOT NULL CHECK (pay_type IN ('cash', 'card', 'online', 'other')),
    method      TEXT NOT NULL CHECK (length(method) BETWEEN 1 AND 40),
    note        TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    refunded_by BIGINT REFERENCES users(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX order_overpaid_refunds_order ON order_overpaid_refunds (order_id);
CREATE INDEX order_overpaid_refunds_branch_day ON order_overpaid_refunds (branch_id, created_at);
-- like the other records of money: only ever added to
CREATE TRIGGER order_overpaid_refunds_kept BEFORE UPDATE OR DELETE ON order_overpaid_refunds
    FOR EACH ROW EXECUTE FUNCTION wallet_frozen_rows();

-- +goose Down
DROP TABLE order_overpaid_refunds;
