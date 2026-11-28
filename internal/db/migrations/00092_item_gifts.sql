-- +goose Up
-- Item marketing: buy an item, get another free (买赠). Set up like the other
-- item promotions (dates, daily hours, scope, brands, promotion_items = the
-- items bought):
--   dish_gift   each one bought of a chosen item comes with value of gift_item_id
-- A gift takes no money off: it is its own order line at a price of 0, marked
-- is_gift, tied to the line that earned it (internal/app/gifts.go). The
-- pricing engine sees a line of 0 and nothing else.
ALTER TABLE promotions ADD COLUMN gift_item_id BIGINT REFERENCES menu_items(id);
ALTER TABLE promotions DROP CONSTRAINT promotions_kind_check;
ALTER TABLE promotions ADD CONSTRAINT promotions_kind_check
    CHECK (kind IN ('amount_off','percent_off','free_delivery','dish_percent','dish_second','dish_limit_order','dish_limit_day','dish_gift'));
ALTER TABLE promotions DROP CONSTRAINT promotions_dish_value;
ALTER TABLE promotions ADD CONSTRAINT promotions_dish_value
    CHECK ((kind NOT IN ('dish_percent','dish_second') OR (value > 0 AND value <= 10000))
       AND (kind NOT IN ('dish_limit_order','dish_limit_day') OR (value > 0 AND value <= 99))
       AND (kind <> 'dish_gift' OR (value > 0 AND value <= 9 AND gift_item_id IS NOT NULL)));

-- A gift line: free, with the promotion it came from, the line that earned it,
-- how many it gives per one bought and what one of it sells for (for showing).
ALTER TABLE order_items ADD COLUMN is_gift BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE order_items ADD COLUMN gift_promo_id BIGINT;
ALTER TABLE order_items ADD COLUMN gift_for BIGINT REFERENCES order_items(id);
ALTER TABLE order_items ADD COLUMN gift_per INT NOT NULL DEFAULT 0;
ALTER TABLE order_items ADD COLUMN gift_value BIGINT NOT NULL DEFAULT 0;
ALTER TABLE order_items ADD CONSTRAINT order_items_gift_free
    CHECK (NOT is_gift OR (unit_price = 0 AND line_total = 0 AND gift_per > 0));
CREATE INDEX order_items_gift_for ON order_items (gift_for) WHERE gift_for IS NOT NULL;

-- +goose Down
DROP INDEX order_items_gift_for;
ALTER TABLE order_items DROP CONSTRAINT order_items_gift_free;
ALTER TABLE order_items DROP COLUMN gift_value, DROP COLUMN gift_per, DROP COLUMN gift_for, DROP COLUMN gift_promo_id, DROP COLUMN is_gift;
DELETE FROM promotions WHERE kind = 'dish_gift';
ALTER TABLE promotions DROP CONSTRAINT promotions_dish_value;
ALTER TABLE promotions ADD CONSTRAINT promotions_dish_value
    CHECK ((kind NOT IN ('dish_percent','dish_second') OR (value > 0 AND value <= 10000))
       AND (kind NOT IN ('dish_limit_order','dish_limit_day') OR (value > 0 AND value <= 99)));
ALTER TABLE promotions DROP CONSTRAINT promotions_kind_check;
ALTER TABLE promotions ADD CONSTRAINT promotions_kind_check
    CHECK (kind IN ('amount_off','percent_off','free_delivery','dish_percent','dish_second','dish_limit_order','dish_limit_day'));
ALTER TABLE promotions DROP COLUMN gift_item_id;
