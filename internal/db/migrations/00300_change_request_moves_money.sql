-- +goose Up
-- order.change_requested says the request moves money when it changes the
-- delivery fee, as saying yes to it does (feeMove.money(), GZ8, GZ13): an
-- order delivered free moves to an area of another fee at the same amount
-- to pay, and a key without 动钱 is refused 409 ZONE_CHANGE (review 4985cb9
-- A2-1). A request keeps fee_from and fee_to only when the fee changes.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION open_change_request_events() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    PERFORM open_event(NEW.branch_id, 'order.change_requested', 'order', NEW.order_id,
        jsonb_build_object('request_id', NEW.id::text,
            'fields', (SELECT jsonb_agg(f->>'field') FROM jsonb_array_elements(NEW.fields) f),
            'moves_money', NEW.fee_from IS NOT NULL AND NEW.fee_from <> NEW.fee_to,
            'expires_at', NEW.expires_at));
    RETURN NULL;
END
$f$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION open_change_request_events() RETURNS trigger LANGUAGE plpgsql AS $f$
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
