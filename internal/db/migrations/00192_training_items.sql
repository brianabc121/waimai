-- +goose Up
-- Training manuals, the second batch (docs/TRAINING_DESIGN.md §7): manuals on
-- goods. A manual may be on several goods and a good has at most three
-- manuals (Q6); staff open them from the task card and the kitchen screen.
-- The steps' ingredient tables, "right / wrong" pictures and parts of a video
-- live in the manuals' JSON (00191), so nothing else changes.

-- the merchant's shelf for the manuals of goods (§5.5: "商品手册" gathers
-- the manuals made from goods); one at most
ALTER TABLE training_categories ADD COLUMN items BOOLEAN NOT NULL DEFAULT false;
CREATE UNIQUE INDEX training_categories_items ON training_categories (merchant_id) WHERE items;
UPDATE training_categories c SET items = true
    WHERE name IN ('商品手册', '商品手冊', 'Goods')
        AND id = (SELECT min(id) FROM training_categories x WHERE x.merchant_id = c.merchant_id AND x.name IN ('商品手册', '商品手冊', 'Goods'));

-- the manuals on a good, in the order the store put them
CREATE TABLE training_item_links (
    manual_id  BIGINT NOT NULL REFERENCES training_manuals(id) ON DELETE CASCADE,
    item_id    BIGINT NOT NULL REFERENCES menu_items(id) ON DELETE CASCADE,
    sort       INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (manual_id, item_id)
);
CREATE INDEX training_item_links_item ON training_item_links (item_id);

-- a good has at most three manuals (Q6)
-- +goose StatementBegin
CREATE FUNCTION training_item_links_max() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (SELECT count(*) FROM training_item_links WHERE item_id = NEW.item_id) > 3 THEN
        RAISE EXCEPTION 'a good has at most three training manuals (item %)', NEW.item_id USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER training_item_links_max AFTER INSERT OR UPDATE ON training_item_links
    FOR EACH ROW EXECUTE FUNCTION training_item_links_max();

-- +goose Down
DROP TABLE training_item_links;
DROP FUNCTION training_item_links_max();
DROP INDEX training_categories_items;
ALTER TABLE training_categories DROP COLUMN items;
