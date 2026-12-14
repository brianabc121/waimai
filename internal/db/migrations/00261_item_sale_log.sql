-- +goose Up
-- 上下架记录 (docs/BULK_OFFSALE_DESIGN.md §12, brian 2026-12-14): every change
-- of a store's good on sale / off sale, sold out / back, deleted / back, and a
-- good made, kept 3 days and at most 5000 a store (the cleanup trims it; the
-- list never shows more). Written by a trigger, so no way of changing a good
-- is missed; who and from where the transaction says with set_config
-- (waimai.sale_by, a users.id; waimai.sale_via), empty when nothing says.
-- The fees an order carries are not goods on the list.
CREATE TABLE item_sale_log (
    id        BIGSERIAL PRIMARY KEY,
    branch_id BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    item_id   BIGINT NOT NULL REFERENCES menu_items(id) ON DELETE CASCADE,
    at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    change    TEXT NOT NULL CHECK (change IN ('new_on', 'new_off', 'on', 'off', 'sold_out', 'in_stock', 'delete', 'restore')),
    by_user   BIGINT REFERENCES users(id) ON DELETE SET NULL,
    via       TEXT NOT NULL DEFAULT ''
);
CREATE INDEX item_sale_log_branch ON item_sale_log (branch_id, id DESC);
CREATE INDEX item_sale_log_at ON item_sale_log (at);
CREATE INDEX item_sale_log_item ON item_sale_log (item_id);

-- +goose StatementBegin
CREATE FUNCTION log_item_sale() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    who BIGINT := NULLIF(current_setting('waimai.sale_by', true), '')::bigint;
    how TEXT := COALESCE(current_setting('waimai.sale_via', true), '');
BEGIN
    IF NEW.kind = 'fee' THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'INSERT' THEN
        IF NOT NEW.archived THEN
            INSERT INTO item_sale_log (branch_id, item_id, change, by_user, via)
            VALUES (NEW.branch_id, NEW.id, CASE WHEN NEW.published THEN 'new_on' ELSE 'new_off' END, who, how);
        END IF;
        RETURN NULL;
    END IF;
    -- deleted or brought back: that one line says it
    IF NEW.archived IS DISTINCT FROM OLD.archived THEN
        INSERT INTO item_sale_log (branch_id, item_id, change, by_user, via)
        VALUES (NEW.branch_id, NEW.id, CASE WHEN NEW.archived THEN 'delete' ELSE 'restore' END, who, how);
        RETURN NULL;
    END IF;
    IF NEW.archived THEN
        RETURN NULL;
    END IF;
    IF NEW.published IS DISTINCT FROM OLD.published THEN
        INSERT INTO item_sale_log (branch_id, item_id, change, by_user, via)
        VALUES (NEW.branch_id, NEW.id, CASE WHEN NEW.published THEN 'on' ELSE 'off' END, who, how);
    END IF;
    IF NEW.sold_out IS DISTINCT FROM OLD.sold_out THEN
        INSERT INTO item_sale_log (branch_id, item_id, change, by_user, via)
        VALUES (NEW.branch_id, NEW.id, CASE WHEN NEW.sold_out THEN 'sold_out' ELSE 'in_stock' END, who, how);
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd

CREATE TRIGGER menu_items_sale_log AFTER INSERT OR UPDATE OF published, sold_out, archived ON menu_items
    FOR EACH ROW EXECUTE FUNCTION log_item_sale();

-- +goose Down
DROP TRIGGER menu_items_sale_log ON menu_items;
DROP FUNCTION log_item_sale();
DROP TABLE item_sale_log;
