-- +goose Up
-- The open API, batch 4 (docs/OPEN_API_DESIGN.md §6.6, rule KF6): the money
-- a key moves, counted against its daily cap, and the refund event.

-- One row for each time a key moved money: written in the same transaction
-- as the refund, the void, the discount or the charge it counts, so that a
-- move over the cap is refused whole and a move undone by a failure is not
-- counted. day is the store's day of the move; the cap is the key's
-- money_caps for the store's currency.
CREATE TABLE api_money_moves (
    id          BIGSERIAL PRIMARY KEY,
    key_id      BIGINT NOT NULL REFERENCES api_keys(id),
    branch_id   BIGINT NOT NULL REFERENCES branches(id),
    currency    TEXT NOT NULL,
    day         DATE NOT NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('refund', 'void', 'discount', 'platform_fee', 'platform_deduction',
        'topup', 'topup_revoke', 'stored_cashout')),
    amount      BIGINT NOT NULL CHECK (amount >= 0),
    order_id    BIGINT REFERENCES orders(id),
    -- the refund, the void, the charge or the top-up
    ref_id      BIGINT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX api_money_moves_day_idx ON api_money_moves (key_id, currency, day);

-- order.refunded: money given back on an order (by dish, to a balance, or
-- what a platform took back), with how it went back.
-- +goose StatementBegin
CREATE FUNCTION open_refund_events() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    PERFORM open_event(NEW.branch_id, 'order.refunded', 'order', NEW.order_id,
        jsonb_build_object('refund_id', NEW.id::text, 'amount', NEW.amount, 'pay_type', NEW.pay_type,
            'to_credit', NEW.to_credit));
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER open_refund_events AFTER INSERT ON order_refunds FOR EACH ROW EXECUTE FUNCTION open_refund_events();

-- +goose Down
DROP TRIGGER open_refund_events ON order_refunds;
DROP FUNCTION open_refund_events();
DROP TABLE api_money_moves;
