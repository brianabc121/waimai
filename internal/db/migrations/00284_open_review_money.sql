-- +goose Up
-- Review a8647ba of the open API, first batch: money and balances
-- (docs/OPEN_API_DESIGN.md §14.1 “审查 a8647ba 第 1 批”).

-- E-1: an aggregator pushes for several platforms, and two of them may give
-- the same number: a number is the partner's on one platform (KF2).
ALTER TABLE platform_pushes DROP CONSTRAINT platform_pushes_partner_id_platform_order_no_key;
ALTER TABLE platform_pushes ADD CONSTRAINT platform_pushes_partner_platform_no_key UNIQUE (partner_id, platform_id, platform_order_no);

-- E-3: staff had typed the platform's order in before it was pushed: the
-- push hangs on that order, nothing new is made (its lines and amounts are
-- the staff's, KF1, KF4 and KF5 do not look at it).
ALTER TABLE platform_pushes ADD COLUMN typed_first BOOLEAN NOT NULL DEFAULT false;

-- E2-5: the platform's number of an adjustment, kept as long as the order:
-- the same number again, however late, is the same deduction (KF5).
CREATE TABLE platform_adjust_refs (
    order_id   BIGINT NOT NULL REFERENCES platform_pushes(order_id),
    ref        TEXT NOT NULL,
    partner_id BIGINT NOT NULL REFERENCES open_partners(id),
    amount     BIGINT NOT NULL CHECK (amount > 0),
    refund_id  BIGINT NOT NULL REFERENCES order_refunds(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (order_id, ref)
);

-- F-2: a catalog change is counted, not timed. catalog_changed_at is the
-- start of a transaction, which may be before the partner was last told
-- while the change was not committed yet; a count goes up on commit order.
ALTER TABLE branch_platforms ADD COLUMN catalog_seq BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN catalog_told_seq BIGINT NOT NULL DEFAULT 0;
UPDATE branch_platforms SET catalog_seq = 1
WHERE catalog_changed_at IS NOT NULL AND (catalog_told_at IS NULL OR catalog_told_at < catalog_changed_at);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION partner_catalog_touch(p_branch BIGINT) RETURNS void LANGUAGE sql AS $f$
    UPDATE branch_platforms SET catalog_changed_at = now(), catalog_seq = catalog_seq + 1
    WHERE branch_id = p_branch AND partner_id IS NOT NULL AND catalog_changed_at IS DISTINCT FROM now();
$f$;

CREATE OR REPLACE FUNCTION partner_shop_terms() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NEW.partner_id IS NOT NULL AND (NEW.markup_bp, NEW.round_step) IS DISTINCT FROM (OLD.markup_bp, OLD.round_step) THEN
        NEW.catalog_changed_at := now();
        NEW.catalog_seq := NEW.catalog_seq + 1;
    END IF;
    IF NEW.partner_id IS NOT NULL AND NEW.enabled IS DISTINCT FROM OLD.enabled THEN
        PERFORM partner_tell(NEW.partner_id, NEW.branch_id, NEW.platform_id, NEW.shop_ref, 'store.status_changed', NEW.branch_id, '{}');
    END IF;
    RETURN NEW;
END
$f$;

-- F-1: the platform's markup is the price of every connected shop that has
-- none of its own: changed, their catalogs changed.
CREATE FUNCTION partner_platform_markup() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NEW.markup_bp IS DISTINCT FROM OLD.markup_bp THEN
        UPDATE branch_platforms SET catalog_changed_at = now(), catalog_seq = catalog_seq + 1
        WHERE platform_id = NEW.id AND partner_id IS NOT NULL AND markup_bp IS NULL;
    END IF;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd

CREATE TRIGGER partner_platform_markup AFTER UPDATE ON delivery_platforms FOR EACH ROW EXECUTE FUNCTION partner_platform_markup();

-- +goose Down
DROP TRIGGER partner_platform_markup ON delivery_platforms;
DROP FUNCTION partner_platform_markup();
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION partner_shop_terms() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NEW.partner_id IS NOT NULL AND (NEW.markup_bp, NEW.round_step) IS DISTINCT FROM (OLD.markup_bp, OLD.round_step) THEN
        NEW.catalog_changed_at := now();
    END IF;
    IF NEW.partner_id IS NOT NULL AND NEW.enabled IS DISTINCT FROM OLD.enabled THEN
        PERFORM partner_tell(NEW.partner_id, NEW.branch_id, NEW.platform_id, NEW.shop_ref, 'store.status_changed', NEW.branch_id, '{}');
    END IF;
    RETURN NEW;
END
$f$;

CREATE OR REPLACE FUNCTION partner_catalog_touch(p_branch BIGINT) RETURNS void LANGUAGE sql AS $f$
    UPDATE branch_platforms SET catalog_changed_at = now()
    WHERE branch_id = p_branch AND partner_id IS NOT NULL AND catalog_changed_at IS DISTINCT FROM now();
$f$;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM platform_pushes GROUP BY partner_id, platform_order_no HAVING count(*) > 1) THEN
        RAISE EXCEPTION 'a partner has the same number on two platforms: the old key cannot hold them';
    END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE branch_platforms DROP COLUMN catalog_told_seq, DROP COLUMN catalog_seq;
DROP TABLE platform_adjust_refs;
ALTER TABLE platform_pushes DROP COLUMN typed_first;
ALTER TABLE platform_pushes DROP CONSTRAINT platform_pushes_partner_platform_no_key;
ALTER TABLE platform_pushes ADD CONSTRAINT platform_pushes_partner_id_platform_order_no_key UNIQUE (partner_id, platform_order_no);
