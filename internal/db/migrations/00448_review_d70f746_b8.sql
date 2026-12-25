-- +goose Up
-- Review d70f746, batch 8 (docs/reviews/R12-d70f746.md §7.8).

-- B44-1 the limit a book was last looked at with: a wider one of the
-- merchant's own that ran out is seen by it, and gives the same three days
-- as a limit the platform lowers (docs/PLATFORM_FEE_DESIGN.md §13.3)
ALTER TABLE fee_book_states ADD COLUMN seen_limit BIGINT;
UPDATE fee_book_states SET seen_limit = fee_limit_of(merchant_id, currency);

-- B44-13 a rate of a merchant's own is told of twice: when it is to begin
-- higher, and before it runs out into a higher one
ALTER TABLE fee_rate_notes ADD COLUMN what TEXT NOT NULL DEFAULT 'start' CHECK (what IN ('start', 'end'));
ALTER TABLE fee_rate_notes DROP CONSTRAINT fee_rate_notes_pkey;
ALTER TABLE fee_rate_notes ADD PRIMARY KEY (rate_id, what);

-- M3-1 a store's markup or rounding on a delivery platform changes its
-- catalog for the platform: 00371 wrote the function anew without the count
-- 00284 gave it, and the platform was not told
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION partner_shop_terms() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NEW.partner_id IS NOT NULL AND (NEW.markup_bp, NEW.round_step) IS DISTINCT FROM (OLD.markup_bp, OLD.round_step) THEN
        NEW.catalog_changed_at := now();
        NEW.catalog_seq := NEW.catalog_seq + 1;
    END IF;
    IF NEW.partner_id IS NOT NULL AND (NEW.enabled, NEW.store_delivery) IS DISTINCT FROM (OLD.enabled, OLD.store_delivery) THEN
        PERFORM partner_tell(NEW.partner_id, NEW.branch_id, NEW.platform_id, NEW.shop_ref, 'store.status_changed', NEW.branch_id, '{}');
    END IF;
    RETURN NEW;
END
$f$;
-- +goose StatementEnd

-- M3-8 the store took its rider off a pushed order it delivers itself: the
-- platform hears that nobody has it, till the next delivery.assigned
ALTER TABLE partner_callbacks DROP CONSTRAINT partner_callbacks_type_check;
ALTER TABLE partner_callbacks ADD CONSTRAINT partner_callbacks_type_check CHECK (type IN ('order.accepted', 'order.rejected',
    'order.ready', 'order.cancelled_by_store', 'catalog.changed', 'item.sold_out', 'item.back_in_stock', 'store.status_changed',
    'delivery.assigned', 'delivery.unassigned', 'delivery.picked_up', 'delivery.delivered', 'delivery.failed'));
-- +goose StatementBegin
CREATE FUNCTION partner_delivery_unassigned() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE
    pp platform_pushes%ROWTYPE;
BEGIN
    IF OLD.status NOT IN ('assigned', 'picked_up', 'arrived') THEN
        RETURN NULL; -- brought back: delivery.failed said so
    END IF;
    SELECT p.* INTO pp FROM platform_pushes p JOIN orders o ON o.id = p.order_id
        WHERE p.order_id = OLD.order_id AND o.platform_pickup = 'store';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    PERFORM partner_tell(pp.partner_id, pp.branch_id, pp.platform_id, pp.shop_ref, 'delivery.unassigned', OLD.order_id,
        jsonb_build_object('platform_order_no', pp.platform_order_no, 'at', now()));
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER partner_delivery_unassigned AFTER DELETE ON delivery_tasks
    FOR EACH ROW EXECUTE FUNCTION partner_delivery_unassigned();

-- M3-9 whether a customer's level is shown is customers.level_shown (00391):
-- this one was never read
ALTER TABLE customer_levels DROP COLUMN badge_on;

-- B28a…B32-11 a meetup's page is told to the search engines that take
-- IndexNow when what it shows changes, not with every sign-up (as posts and
-- listings, 00138)
ALTER TABLE meetups ADD COLUMN seo_at TIMESTAMPTZ NOT NULL DEFAULT now();
UPDATE meetups SET seo_at = updated_at;
CREATE INDEX meetups_seo_at ON meetups (seo_at);
CREATE TRIGGER meetups_seo BEFORE UPDATE ON meetups FOR EACH ROW
    WHEN ((OLD.code, OLD.title, OLD.intro, OLD.lang, OLD.category, OLD.photos, OLD.starts_at, OLD.ends_at, OLD.place_kind, OLD.place_name,
           OLD.place_line, OLD.at_brand_id, OLD.plaza_id, OLD.fee_kind, OLD.fee_text, OLD.audience, OLD.approve, OLD.status, OLD.max_people)
      IS DISTINCT FROM
          (NEW.code, NEW.title, NEW.intro, NEW.lang, NEW.category, NEW.photos, NEW.starts_at, NEW.ends_at, NEW.place_kind, NEW.place_name,
           NEW.place_line, NEW.at_brand_id, NEW.plaza_id, NEW.fee_kind, NEW.fee_text, NEW.audience, NEW.approve, NEW.status, NEW.max_people))
    EXECUTE FUNCTION seo_at_now();

-- +goose Down
DROP TRIGGER meetups_seo ON meetups;
DROP INDEX meetups_seo_at;
ALTER TABLE meetups DROP COLUMN seo_at;
ALTER TABLE customer_levels ADD COLUMN badge_on BOOLEAN NOT NULL DEFAULT true;
DROP TRIGGER partner_delivery_unassigned ON delivery_tasks;
DROP FUNCTION partner_delivery_unassigned();
DELETE FROM partner_callbacks WHERE type = 'delivery.unassigned';
ALTER TABLE partner_callbacks DROP CONSTRAINT partner_callbacks_type_check;
ALTER TABLE partner_callbacks ADD CONSTRAINT partner_callbacks_type_check CHECK (type IN ('order.accepted', 'order.rejected',
    'order.ready', 'order.cancelled_by_store', 'catalog.changed', 'item.sold_out', 'item.back_in_stock', 'store.status_changed',
    'delivery.assigned', 'delivery.picked_up', 'delivery.delivered', 'delivery.failed'));
DELETE FROM fee_rate_notes WHERE what = 'end';
ALTER TABLE fee_rate_notes DROP CONSTRAINT fee_rate_notes_pkey;
ALTER TABLE fee_rate_notes ADD PRIMARY KEY (rate_id);
ALTER TABLE fee_rate_notes DROP COLUMN what;
ALTER TABLE fee_book_states DROP COLUMN seen_limit;
