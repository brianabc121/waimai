-- +goose Up
-- Review 5b80f72, batch 1 (money): three guards of the database that had a gap.

-- M2-1. A refund keeps its amounts, the part given back to a card of uses
-- too: pack_part came with 00169, after the guard was last written (00151),
-- and was the one amount of a refund that could still be changed.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION order_refunds_kept() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.amount <> OLD.amount OR NEW.cash_part <> OLD.cash_part OR NEW.principal_part <> OLD.principal_part
        OR NEW.bonus_part <> OLD.bonus_part OR NEW.pack_part IS DISTINCT FROM OLD.pack_part
        OR NEW.order_id <> OLD.order_id OR NEW.branch_id <> OLD.branch_id
        OR NEW.lines::text <> OLD.lines::text THEN
        RAISE EXCEPTION 'a refund keeps its amounts';
    END IF;
    IF NEW.to_credit + NEW.revoked_credit <> OLD.to_credit + OLD.revoked_credit OR NEW.revoked_credit < OLD.revoked_credit THEN
        RAISE EXCEPTION 'a refund into a balance only changes by a revoke, which is kept';
    END IF;
    IF NEW.created_at <> OLD.created_at OR NEW.refunded_by IS DISTINCT FROM OLD.refunded_by
        OR NEW.approved_by IS DISTINCT FROM OLD.approved_by OR NEW.reason <> OLD.reason
        OR NEW.reason_kind <> OLD.reason_kind OR NEW.consent <> OLD.consent
        OR NEW.aftersale_id IS DISTINCT FROM OLD.aftersale_id THEN
        RAISE EXCEPTION 'a refund keeps who made it, when and why';
    END IF;
    IF NEW.revoked_credit = OLD.revoked_credit AND (NEW.pay_type <> OLD.pay_type OR NEW.method <> OLD.method
        OR NEW.revoked_at IS DISTINCT FROM OLD.revoked_at OR NEW.revoked_by IS DISTINCT FROM OLD.revoked_by) THEN
        RAISE EXCEPTION 'how a refund was paid changes only by a revoke';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- M2-2. A parcel order is asked for days before it is quoted and paid, at 0
-- or the door fee alone: placed in the shift it was asked in, it changed the
-- sales of a shift closed and handed over when the quote came. Like a
-- service order (K7) it is in the sales of the shift it is paid in (SH4);
-- one not paid yet (not quoted, or paid when the boxes come) is in none.
-- The other kinds do not move when they are paid: the trigger on the
-- payment is for parcel orders alone (it fires after orders_paid_at, by name).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION orders_work_shift() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.kind = 'parcel' THEN
        IF NEW.payment_status <> 'paid' THEN
            NEW.shift_day := NULL;
            NEW.shift_def_id := NULL;
        ELSIF TG_OP = 'INSERT' OR OLD.payment_status <> 'paid' THEN
            SELECT s.shift_day, s.def_id INTO NEW.shift_day, NEW.shift_def_id
                FROM work_shift_at(NEW.branch_id, COALESCE(NEW.paid_at, now())) s;
        END IF;
        RETURN NEW;
    END IF;
    IF NEW.kind = 'service' THEN
        IF NEW.service_status = 'done' THEN
            SELECT s.shift_day, s.def_id INTO NEW.shift_day, NEW.shift_def_id
                FROM work_shift_at(NEW.branch_id, COALESCE(NEW.paid_at, now())) s;
        ELSE
            NEW.shift_day := NULL;
            NEW.shift_def_id := NULL;
        END IF;
        RETURN NEW;
    END IF;
    SELECT s.shift_day, s.def_id INTO NEW.shift_day, NEW.shift_def_id
        FROM work_shift_at(NEW.branch_id, COALESCE(NEW.created_at, now())) s;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER orders_work_shift_paid BEFORE UPDATE OF payment_status ON orders
    FOR EACH ROW WHEN (NEW.kind = 'parcel') EXECUTE FUNCTION orders_work_shift();
UPDATE orders o SET shift_day = (work_shift_at(o.branch_id, o.paid_at)).shift_day,
        shift_def_id = (work_shift_at(o.branch_id, o.paid_at)).def_id
    WHERE o.kind = 'parcel' AND o.paid_at IS NOT NULL;
UPDATE orders SET shift_day = NULL, shift_def_id = NULL WHERE kind = 'parcel' AND paid_at IS NULL AND shift_day IS NOT NULL;

-- M3-3. A CHECK passes when it comes to NULL: a head office row with one of
-- its numbers missing was held to nothing. The three say so now.
ALTER TABLE brand_items DROP CONSTRAINT brand_items_hq_price;
ALTER TABLE brand_items ADD CONSTRAINT brand_items_hq_price CHECK (COALESCE(
    NOT hq AND hq_price IS NULL AND pct_bp IS NULL AND round_to IS NULL
    OR hq AND hq_price IS NULL AND price IS NULL AND pct_bp IS NULL AND round_to IS NULL
    OR hq AND hq_price >= 0 AND pct_bp IS NOT NULL AND round_to >= 1 AND price IS NOT NULL AND price = CASE
        WHEN hq_price * (10000 + pct_bp) <= 0 THEN 0
        ELSE (hq_price * (10000 + pct_bp) + 10000 * round_to - 1) / (10000 * round_to) * round_to END, false));
ALTER TABLE menu_item_option_overrides DROP CONSTRAINT menu_item_option_overrides_hq;
ALTER TABLE menu_item_option_overrides ADD CONSTRAINT menu_item_option_overrides_hq CHECK (COALESCE(
    hq_price IS NULL AND local_price IS NULL
    OR hq_price >= 0 AND (local_price IS NULL OR local_price >= 0) AND price = COALESCE(local_price, hq_price), false));
ALTER TABLE stored_campaigns DROP CONSTRAINT stored_campaigns_owner;
ALTER TABLE stored_campaigns ADD CONSTRAINT stored_campaigns_owner CHECK (COALESCE((branch_id IS NULL) = (merchant_id IS NOT NULL)
    AND (merchant_id IS NULL OR (length(currency) = 3 AND brand_ids = '{}')), false));

-- +goose Down
ALTER TABLE stored_campaigns DROP CONSTRAINT stored_campaigns_owner;
ALTER TABLE stored_campaigns ADD CONSTRAINT stored_campaigns_owner CHECK ((branch_id IS NULL) = (merchant_id IS NOT NULL)
    AND (merchant_id IS NULL OR (length(currency) = 3 AND brand_ids = '{}')));
ALTER TABLE menu_item_option_overrides DROP CONSTRAINT menu_item_option_overrides_hq;
ALTER TABLE menu_item_option_overrides ADD CONSTRAINT menu_item_option_overrides_hq CHECK (
    hq_price IS NULL AND local_price IS NULL
    OR hq_price >= 0 AND (local_price IS NULL OR local_price >= 0) AND price = COALESCE(local_price, hq_price));
ALTER TABLE brand_items DROP CONSTRAINT brand_items_hq_price;
ALTER TABLE brand_items ADD CONSTRAINT brand_items_hq_price CHECK (
    NOT hq AND hq_price IS NULL AND pct_bp IS NULL AND round_to IS NULL
    OR hq AND hq_price IS NULL AND price IS NULL AND pct_bp IS NULL AND round_to IS NULL
    OR hq AND hq_price >= 0 AND pct_bp IS NOT NULL AND round_to >= 1 AND price IS NOT NULL AND price = CASE
        WHEN hq_price * (10000 + pct_bp) <= 0 THEN 0
        ELSE (hq_price * (10000 + pct_bp) + 10000 * round_to - 1) / (10000 * round_to) * round_to END);
DROP TRIGGER orders_work_shift_paid ON orders;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION orders_work_shift() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.kind = 'service' THEN
        IF NEW.service_status = 'done' THEN
            SELECT s.shift_day, s.def_id INTO NEW.shift_day, NEW.shift_def_id
                FROM work_shift_at(NEW.branch_id, COALESCE(NEW.paid_at, now())) s;
        ELSE
            NEW.shift_day := NULL;
            NEW.shift_def_id := NULL;
        END IF;
        RETURN NEW;
    END IF;
    SELECT s.shift_day, s.def_id INTO NEW.shift_day, NEW.shift_def_id
        FROM work_shift_at(NEW.branch_id, COALESCE(NEW.created_at, now())) s;
    RETURN NEW;
END $$;
-- +goose StatementEnd
UPDATE orders o SET shift_day = (work_shift_at(o.branch_id, o.created_at)).shift_day,
        shift_def_id = (work_shift_at(o.branch_id, o.created_at)).def_id
    WHERE o.kind = 'parcel';
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION order_refunds_kept() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.amount <> OLD.amount OR NEW.cash_part <> OLD.cash_part OR NEW.principal_part <> OLD.principal_part
        OR NEW.bonus_part <> OLD.bonus_part OR NEW.order_id <> OLD.order_id OR NEW.branch_id <> OLD.branch_id
        OR NEW.lines::text <> OLD.lines::text THEN
        RAISE EXCEPTION 'a refund keeps its amounts';
    END IF;
    IF NEW.to_credit + NEW.revoked_credit <> OLD.to_credit + OLD.revoked_credit OR NEW.revoked_credit < OLD.revoked_credit THEN
        RAISE EXCEPTION 'a refund into a balance only changes by a revoke, which is kept';
    END IF;
    IF NEW.created_at <> OLD.created_at OR NEW.refunded_by IS DISTINCT FROM OLD.refunded_by
        OR NEW.approved_by IS DISTINCT FROM OLD.approved_by OR NEW.reason <> OLD.reason
        OR NEW.reason_kind <> OLD.reason_kind OR NEW.consent <> OLD.consent
        OR NEW.aftersale_id IS DISTINCT FROM OLD.aftersale_id THEN
        RAISE EXCEPTION 'a refund keeps who made it, when and why';
    END IF;
    IF NEW.revoked_credit = OLD.revoked_credit AND (NEW.pay_type <> OLD.pay_type OR NEW.method <> OLD.method
        OR NEW.revoked_at IS DISTINCT FROM OLD.revoked_at OR NEW.revoked_by IS DISTINCT FROM OLD.revoked_by) THEN
        RAISE EXCEPTION 'how a refund was paid changes only by a revoke';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
