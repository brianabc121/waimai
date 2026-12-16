-- +goose Up
-- Changing an order's details after it was placed, batch 2 below ②
-- (docs/ORDER_EDIT_DESIGN.md §10, Q15): an API key with 动钱 moves an order
-- to another delivery area and says yes to a customer's request that moves
-- money; what the customer pays less counts against the key's cap for the
-- day (KF6, rule GZ13). A customer asking the store to change their order
-- is a webhook event.

ALTER TABLE api_money_moves DROP CONSTRAINT api_money_moves_kind_check,
    ADD CONSTRAINT api_money_moves_kind_check CHECK (kind IN ('refund', 'void', 'discount', 'platform_fee',
        'platform_deduction', 'topup', 'topup_revoke', 'stored_cashout', 'address'));

-- order.change_requested: which fields the customer asked to change, never
-- their values, whether the money moves, and until when the store may
-- answer; the order itself goes with the event as the reads show it
-- +goose StatementBegin
CREATE FUNCTION open_change_request_events() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    PERFORM open_event(NEW.branch_id, 'order.change_requested', 'order', NEW.order_id,
        jsonb_build_object('request_id', NEW.id::text,
            'fields', (SELECT jsonb_agg(f->>'field') FROM jsonb_array_elements(NEW.fields) f),
            'moves_money', NEW.total_from IS NOT NULL AND NEW.total_from <> NEW.total_to,
            'expires_at', NEW.expires_at));
    RETURN NULL;
END
$f$;
-- +goose StatementEnd

CREATE TRIGGER open_change_request_events AFTER INSERT ON order_change_requests
    FOR EACH ROW EXECUTE FUNCTION open_change_request_events();

-- +goose Down
DROP TRIGGER open_change_request_events ON order_change_requests;
DROP FUNCTION open_change_request_events();
DELETE FROM api_money_moves WHERE kind = 'address';
ALTER TABLE api_money_moves DROP CONSTRAINT api_money_moves_kind_check,
    ADD CONSTRAINT api_money_moves_kind_check CHECK (kind IN ('refund', 'void', 'discount', 'platform_fee',
        'platform_deduction', 'topup', 'topup_revoke', 'stored_cashout'));
