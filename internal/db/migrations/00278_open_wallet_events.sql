-- +goose Up
-- The open API, batch 4 下 (docs/OPEN_API_DESIGN.md §6.8): wallet.changed,
-- a customer's store balance or stored value at a store changed. One event
-- a voucher and a customer, written when the transaction commits (the
-- voucher's lines are all there by then), with what each of the three
-- changed by; never the phone.

-- +goose StatementBegin
CREATE FUNCTION open_wallet_events() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE r RECORD;
BEGIN
    IF NEW.branch_id IS NULL OR open_listener(NEW.branch_id) IS NULL THEN
        RETURN NULL;
    END IF;
    FOR r IN SELECT w.customer_id,
            COALESCE(sum(p.amount) FILTER (WHERE w.kind = 'store_credit'), 0) AS balance,
            COALESCE(sum(p.amount) FILTER (WHERE w.kind = 'stored_principal'), 0) AS principal,
            COALESCE(sum(p.amount) FILTER (WHERE w.kind = 'stored_bonus'), 0) AS bonus
        FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
        WHERE p.journal_id = NEW.id AND w.customer_id IS NOT NULL
            AND w.kind IN ('store_credit', 'stored_principal', 'stored_bonus')
        GROUP BY w.customer_id ORDER BY w.customer_id
    LOOP
        PERFORM open_event(NEW.branch_id, 'wallet.changed', 'wallet', r.customer_id,
            jsonb_build_object('kind', NEW.kind, 'balance', r.balance, 'stored_principal', r.principal,
                'stored_bonus', r.bonus, 'order_id', NEW.order_id::text, 'topup_id', NEW.topup_id::text));
    END LOOP;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
CREATE CONSTRAINT TRIGGER open_wallet_events AFTER INSERT ON wallet_journals
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION open_wallet_events();

-- +goose Down
DROP TRIGGER open_wallet_events ON wallet_journals;
DROP FUNCTION open_wallet_events();
