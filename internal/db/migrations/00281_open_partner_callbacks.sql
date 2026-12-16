-- +goose Up
-- The open API, fifth batch, middle part (docs/OPEN_API_DESIGN.md §7.3,
-- §7.5): what we tell a delivery platform (回调), its stores' catalogs, and
-- a pushed line matched later.

-- What signs the callbacks (Standard Webhooks, as the merchants' webhooks):
-- shown once when made; the one before signs too for 24 hours.
ALTER TABLE open_partners ADD COLUMN callback_secret BYTEA,
    ADD COLUMN callback_last4 TEXT NOT NULL DEFAULT '',
    ADD COLUMN old_callback_secret BYTEA,
    ADD COLUMN old_callback_until TIMESTAMPTZ;

-- A connected shop's catalog changed at catalog_changed_at; the partner was
-- told at catalog_told_at (catalog.changed waits for the changes to settle).
ALTER TABLE branch_platforms ADD COLUMN catalog_changed_at TIMESTAMPTZ,
    ADD COLUMN catalog_told_at TIMESTAMPTZ;

-- How the order came: accepted at once (auto) or waiting for the store
-- (store): only then does the platform hear order.accepted / order.rejected.
ALTER TABLE platform_pushes ADD COLUMN accept_mode TEXT NOT NULL DEFAULT 'auto' CHECK (accept_mode IN ('auto', 'store'));

-- A line on the 未对应商品 matched to an item of ours afterwards (later),
-- by whom and when; its stock taken then (§7.5).
ALTER TABLE platform_push_lines DROP CONSTRAINT platform_push_lines_matched_check;
ALTER TABLE platform_push_lines ADD CONSTRAINT platform_push_lines_matched_check CHECK (matched IN ('code', 'map', 'none', 'later'));
ALTER TABLE platform_push_lines ADD COLUMN matched_at TIMESTAMPTZ,
    ADD COLUMN matched_by BIGINT REFERENCES users(id);
CREATE INDEX platform_push_lines_none ON platform_push_lines (ref) WHERE matched = 'none';

-- 回调 (§7.3): what a partner hears of the stores it pushes for, one row a
-- message; tried 5 s, 15 s, 1 min, 5 min, 15 min, 1 h after, then each hour
-- for 24 hours (an order's news means nothing after a day).
CREATE TABLE partner_callbacks (
    id           BIGSERIAL PRIMARY KEY,
    partner_id   BIGINT NOT NULL REFERENCES open_partners(id) ON DELETE CASCADE,
    branch_id    BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    platform_id  BIGINT NOT NULL REFERENCES delivery_platforms(id),
    shop_ref     TEXT NOT NULL,
    type         TEXT NOT NULL CHECK (type IN ('order.accepted', 'order.rejected', 'order.ready', 'order.cancelled_by_store',
        'catalog.changed', 'item.sold_out', 'item.back_in_stock', 'store.status_changed')),
    -- the order (order.*), the item (item.*)
    object_id    BIGINT,
    data         JSONB NOT NULL DEFAULT '{}',
    status       TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'ok', 'failed')),
    attempts     INT NOT NULL DEFAULT 0,
    next_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    locked_until TIMESTAMPTZ,
    last_code    INT NOT NULL DEFAULT 0,
    last_error   TEXT NOT NULL DEFAULT '',
    last_ms      INT NOT NULL DEFAULT 0,
    last_at      TIMESTAMPTZ,
    done_at      TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX partner_callbacks_due ON partner_callbacks (next_at) WHERE status = 'pending';
CREATE INDEX partner_callbacks_partner ON partner_callbacks (partner_id, created_at DESC);
CREATE INDEX partner_callbacks_created ON partner_callbacks (created_at);

-- +goose StatementBegin
-- partner_tell writes a message to a partner about one of its shops, when
-- the partner is active and has an address and a secret.
CREATE FUNCTION partner_tell(p_partner BIGINT, p_branch BIGINT, p_platform BIGINT, p_shop TEXT, p_type TEXT, p_object BIGINT,
    p_data JSONB) RETURNS void LANGUAGE sql AS $f$
    INSERT INTO partner_callbacks (partner_id, branch_id, platform_id, shop_ref, type, object_id, data)
    SELECT p.id, p_branch, p_platform, p_shop, p_type, p_object, COALESCE(p_data, '{}')
    FROM open_partners p WHERE p.id = p_partner AND p.status = 'active' AND p.callback_url <> '' AND p.callback_secret IS NOT NULL;
$f$;

-- partner_callback tells the partner of every shop the store connected. An
-- item (p_item) a brand with its own menu does not sell is no news to that
-- brand's shops.
CREATE FUNCTION partner_callback(p_branch BIGINT, p_type TEXT, p_object BIGINT, p_item BIGINT, p_data JSONB)
RETURNS void LANGUAGE plpgsql AS $f$
BEGIN
    PERFORM partner_tell(bp.partner_id, bp.branch_id, bp.platform_id, bp.shop_ref, p_type, p_object, p_data)
    FROM branch_platforms bp JOIN brands br ON br.id = bp.brand_id
    WHERE bp.branch_id = p_branch AND bp.partner_id IS NOT NULL
        AND (p_item IS NULL OR NOT br.own_menu
            OR EXISTS (SELECT 1 FROM brand_items bi WHERE bi.brand_id = br.id AND bi.item_id = p_item));
END
$f$;

-- partner_catalog_touch marks the connected shops of a store: their catalog
-- changed. Once a transaction (now() is its start).
CREATE FUNCTION partner_catalog_touch(p_branch BIGINT) RETURNS void LANGUAGE sql AS $f$
    UPDATE branch_platforms SET catalog_changed_at = now()
    WHERE branch_id = p_branch AND partner_id IS NOT NULL AND catalog_changed_at IS DISTINCT FROM now();
$f$;

-- a pushed order: accepted or rejected here (pushed to wait for the store),
-- ready (packed: the platform sends its rider), cancelled by the store (not
-- by the platform, which knows)
CREATE FUNCTION partner_order_callbacks() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE
    pp platform_pushes%ROWTYPE;
    t TEXT;
BEGIN
    IF (NEW.acceptance_status, NEW.packing_status) IS NOT DISTINCT FROM (OLD.acceptance_status, OLD.packing_status) THEN
        RETURN NULL;
    END IF;
    SELECT * INTO pp FROM platform_pushes WHERE order_id = NEW.id;
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    IF NEW.acceptance_status IS DISTINCT FROM OLD.acceptance_status THEN
        IF OLD.acceptance_status = 'pending' AND pp.accept_mode = 'store' AND NEW.acceptance_status = 'accepted' THEN
            t := 'order.accepted';
        ELSIF OLD.acceptance_status = 'pending' AND pp.accept_mode = 'store' AND NEW.acceptance_status IN ('rejected', 'cancelled')
            AND pp.cancelled_at IS NULL THEN
            t := 'order.rejected';
        ELSIF NEW.acceptance_status IN ('cancelled', 'rejected') AND pp.cancelled_at IS NULL THEN
            t := 'order.cancelled_by_store';
        END IF;
    ELSIF NEW.packing_status = 'packed' AND OLD.packing_status IS DISTINCT FROM 'packed' THEN
        t := 'order.ready';
    END IF;
    IF t IS NOT NULL THEN
        -- the partner that pushed it, even when the shop was taken off since
        PERFORM partner_tell(pp.partner_id, pp.branch_id, pp.platform_id, pp.shop_ref, t, NEW.id,
            jsonb_build_object('platform_order_no', pp.platform_order_no));
    END IF;
    RETURN NULL;
END
$f$;

-- an item sold out or back: by hand, or by its stock (stock_sold_out); a
-- catalog change for everything else of the menu
CREATE FUNCTION partner_item_callbacks() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NEW.placeholder THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'UPDATE' AND NEW.sold_out IS DISTINCT FROM OLD.sold_out
        AND NOT EXISTS (SELECT 1 FROM stock_sold_out s WHERE s.branch_id = NEW.branch_id AND s.key = 'i' || NEW.id) THEN
        PERFORM partner_callback(NEW.branch_id, CASE WHEN NEW.sold_out THEN 'item.sold_out' ELSE 'item.back_in_stock' END,
            NEW.id, NEW.id, jsonb_build_object('item_id', NEW.id::text, 'code', NEW.code, 'name', NEW.name));
    END IF;
    PERFORM partner_catalog_touch(NEW.branch_id);
    RETURN NULL;
END
$f$;

CREATE FUNCTION partner_stock_sold_out() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE
    r stock_sold_out%ROWTYPE;
    m menu_items%ROWTYPE;
BEGIN
    IF TG_OP = 'DELETE' THEN
        r := OLD;
    ELSE
        r := NEW;
    END IF;
    IF r.key LIKE 'i%' THEN
        SELECT * INTO m FROM menu_items WHERE id = substr(r.key, 2)::bigint AND branch_id = r.branch_id;
        IF FOUND AND NOT m.sold_out AND NOT m.placeholder THEN
            PERFORM partner_callback(r.branch_id, CASE WHEN TG_OP = 'DELETE' THEN 'item.back_in_stock' ELSE 'item.sold_out' END,
                m.id, m.id, jsonb_build_object('item_id', m.id::text, 'code', m.code, 'name', m.name));
        END IF;
    END IF;
    PERFORM partner_catalog_touch(r.branch_id);
    RETURN NULL;
END
$f$;

-- the store paused, its hours, closed down; a shop's own terms
CREATE FUNCTION partner_store_callbacks() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF (NEW.paused, NEW.open_time, NEW.close_time, NEW.opened_at, NEW.deleted_at)
        IS DISTINCT FROM (OLD.paused, OLD.open_time, OLD.close_time, OLD.opened_at, OLD.deleted_at) THEN
        PERFORM partner_callback(NEW.id, 'store.status_changed', NEW.id, NULL, '{}');
    END IF;
    RETURN NULL;
END
$f$;

CREATE FUNCTION partner_shop_terms() RETURNS trigger LANGUAGE plpgsql AS $f$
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

-- the rest of what a catalog is made of
CREATE FUNCTION partner_catalog_rows() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE
    r RECORD;
    b BIGINT;
BEGIN
    IF TG_OP = 'DELETE' THEN
        r := OLD;
    ELSE
        r := NEW;
    END IF;
    CASE TG_TABLE_NAME
    WHEN 'menu_categories' THEN
        b := r.branch_id;
    WHEN 'option_groups', 'item_platform_prices' THEN
        SELECT branch_id INTO b FROM menu_items WHERE id = r.item_id;
    WHEN 'options' THEN
        SELECT i.branch_id INTO b FROM option_groups g JOIN menu_items i ON i.id = g.item_id WHERE g.id = r.group_id;
    WHEN 'brand_items', 'brand_categories' THEN
        SELECT branch_id INTO b FROM brands WHERE id = r.brand_id;
    END CASE;
    IF b IS NOT NULL THEN
        PERFORM partner_catalog_touch(b);
    END IF;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd

CREATE TRIGGER partner_order_callbacks AFTER UPDATE ON orders FOR EACH ROW WHEN (NEW.platform_id IS NOT NULL)
    EXECUTE FUNCTION partner_order_callbacks();
CREATE TRIGGER partner_item_callbacks AFTER INSERT OR UPDATE ON menu_items FOR EACH ROW EXECUTE FUNCTION partner_item_callbacks();
CREATE TRIGGER partner_stock_sold_out AFTER INSERT OR DELETE ON stock_sold_out FOR EACH ROW EXECUTE FUNCTION partner_stock_sold_out();
CREATE TRIGGER partner_store_callbacks AFTER UPDATE ON branches FOR EACH ROW EXECUTE FUNCTION partner_store_callbacks();
CREATE TRIGGER partner_shop_terms BEFORE UPDATE ON branch_platforms FOR EACH ROW EXECUTE FUNCTION partner_shop_terms();
CREATE TRIGGER partner_catalog_rows AFTER INSERT OR UPDATE OR DELETE ON menu_categories FOR EACH ROW EXECUTE FUNCTION partner_catalog_rows();
CREATE TRIGGER partner_catalog_rows AFTER INSERT OR UPDATE OR DELETE ON option_groups FOR EACH ROW EXECUTE FUNCTION partner_catalog_rows();
CREATE TRIGGER partner_catalog_rows AFTER INSERT OR UPDATE OR DELETE ON options FOR EACH ROW EXECUTE FUNCTION partner_catalog_rows();
CREATE TRIGGER partner_catalog_rows AFTER INSERT OR UPDATE OR DELETE ON item_platform_prices FOR EACH ROW EXECUTE FUNCTION partner_catalog_rows();
CREATE TRIGGER partner_catalog_rows AFTER INSERT OR UPDATE OR DELETE ON brand_items FOR EACH ROW EXECUTE FUNCTION partner_catalog_rows();
CREATE TRIGGER partner_catalog_rows AFTER INSERT OR UPDATE OR DELETE ON brand_categories FOR EACH ROW EXECUTE FUNCTION partner_catalog_rows();

-- +goose Down
DROP TRIGGER partner_catalog_rows ON brand_categories;
DROP TRIGGER partner_catalog_rows ON brand_items;
DROP TRIGGER partner_catalog_rows ON item_platform_prices;
DROP TRIGGER partner_catalog_rows ON options;
DROP TRIGGER partner_catalog_rows ON option_groups;
DROP TRIGGER partner_catalog_rows ON menu_categories;
DROP TRIGGER partner_shop_terms ON branch_platforms;
DROP TRIGGER partner_store_callbacks ON branches;
DROP TRIGGER partner_stock_sold_out ON stock_sold_out;
DROP TRIGGER partner_item_callbacks ON menu_items;
DROP TRIGGER partner_order_callbacks ON orders;
DROP FUNCTION partner_catalog_rows();
DROP FUNCTION partner_shop_terms();
DROP FUNCTION partner_store_callbacks();
DROP FUNCTION partner_stock_sold_out();
DROP FUNCTION partner_item_callbacks();
DROP FUNCTION partner_order_callbacks();
DROP FUNCTION partner_catalog_touch(BIGINT);
DROP FUNCTION partner_callback(BIGINT, TEXT, BIGINT, BIGINT, JSONB);
DROP FUNCTION partner_tell(BIGINT, BIGINT, BIGINT, TEXT, TEXT, BIGINT, JSONB);
DROP TABLE partner_callbacks;
DROP INDEX platform_push_lines_none;
ALTER TABLE platform_push_lines DROP COLUMN matched_by, DROP COLUMN matched_at;
UPDATE platform_push_lines SET matched = 'map' WHERE matched = 'later';
ALTER TABLE platform_push_lines DROP CONSTRAINT platform_push_lines_matched_check;
ALTER TABLE platform_push_lines ADD CONSTRAINT platform_push_lines_matched_check CHECK (matched IN ('code', 'map', 'none'));
ALTER TABLE platform_pushes DROP COLUMN accept_mode;
ALTER TABLE branch_platforms DROP COLUMN catalog_told_at, DROP COLUMN catalog_changed_at;
ALTER TABLE open_partners DROP COLUMN old_callback_until, DROP COLUMN old_callback_secret, DROP COLUMN callback_last4,
    DROP COLUMN callback_secret;
