-- +goose Up
-- The discount at checkout after the rider set off, batch 1 of
-- docs/CASH_CHANGE_DESIGN.md (§4, §10, LQ1–LQ3): the store changes a
-- delivery's discount on its way, until it is delivered. The change is
-- written down with the order's other changes, for the rider to see
-- ("金额已改") and say they saw it: what is left to take at the door before
-- and after (fields, field "amount"), the amount to pay before and after,
-- and why (reason "discount", the reason given in reason_note).

ALTER TABLE order_changes DROP CONSTRAINT order_changes_reason_check,
    ADD CONSTRAINT order_changes_reason_check CHECK (reason IN ('message', 'call', 'typo', 'other', 'customer', 'discount')),
    -- the amount to pay may move without the fee now (a discount); a fee
    -- that moves still moves it
    DROP CONSTRAINT order_changes_money_whole,
    ADD CONSTRAINT order_changes_money_whole CHECK ((fee_from IS NULL) = (fee_to IS NULL)
        AND (total_from IS NULL) = (total_to IS NULL) AND (fee_from IS NULL OR total_from IS NOT NULL)
        AND (fee_from IS NULL OR (fee_from >= 0 AND fee_to >= 0))
        AND (total_from IS NULL OR (total_from >= 0 AND total_to >= 0))),
    -- a change of the discount is the staff's or a key's, says why, moves
    -- the amount to pay and never the fee; only it moves the amount alone
    ADD CONSTRAINT order_changes_discount_money CHECK ((reason = 'discount') = (fee_from IS NULL AND total_from IS NOT NULL)),
    ADD CONSTRAINT order_changes_discount_why CHECK (reason <> 'discount'
        OR (actor_type IN ('staff', 'key') AND reason_note <> '' AND fields @> '[{"field": "amount"}]'
            AND jsonb_array_length(fields) = 1));

-- order.amount_changed (§9): what the order came to before; the order itself
-- goes with the event as the reads show it. The other changes stay
-- order.details_changed.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION open_order_change_events() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NEW.reason = 'discount' THEN
        PERFORM open_event(NEW.branch_id, 'order.amount_changed', 'order', NEW.order_id,
            jsonb_build_object('total', NEW.total_from));
    ELSE
        PERFORM open_event(NEW.branch_id, 'order.details_changed', 'order', NEW.order_id,
            jsonb_build_object('fields', (SELECT jsonb_agg(f->>'field') FROM jsonb_array_elements(NEW.fields) f)));
    END IF;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION open_order_change_events() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    PERFORM open_event(NEW.branch_id, 'order.details_changed', 'order', NEW.order_id,
        jsonb_build_object('fields', (SELECT jsonb_agg(f->>'field') FROM jsonb_array_elements(NEW.fields) f)));
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
DELETE FROM order_changes WHERE reason = 'discount';
ALTER TABLE order_changes DROP CONSTRAINT order_changes_discount_why, DROP CONSTRAINT order_changes_discount_money,
    DROP CONSTRAINT order_changes_money_whole,
    ADD CONSTRAINT order_changes_money_whole CHECK ((fee_from IS NULL) = (fee_to IS NULL)
        AND (fee_from IS NULL) = (total_from IS NULL) AND (fee_from IS NULL) = (total_to IS NULL)
        AND (fee_from IS NULL OR (fee_from >= 0 AND fee_to >= 0 AND total_from >= 0 AND total_to >= 0))),
    DROP CONSTRAINT order_changes_reason_check,
    ADD CONSTRAINT order_changes_reason_check CHECK (reason IN ('message', 'call', 'typo', 'other', 'customer'));
