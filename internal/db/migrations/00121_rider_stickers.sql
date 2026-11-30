-- Stickers in the conversation of a customer and the rider of an order
-- (docs/STICKER_DESIGN.md §5, Q9): both send stickers, neither sends GIFs.
-- A message of kind 'sticker' carries the sticker's number in body. A
-- rider's own "frequently used" and favourites are kept under rider_id;
-- what riders send is counted on its own side.
-- Q18: the platform may have a model suggest a new sticker's name, tags and
-- category when it is uploaded; off until the platform turns it on.

-- +goose Up
ALTER TABLE rider_messages DROP CONSTRAINT rider_messages_kind_check;
ALTER TABLE rider_messages ADD CONSTRAINT rider_messages_kind_check
    CHECK (kind IN ('text','quick','image','voice','video','call','event','location','sticker'));

ALTER TABLE sticker_uses ADD COLUMN rider_id BIGINT REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE sticker_uses DROP CONSTRAINT sticker_uses_check;
ALTER TABLE sticker_uses ADD CONSTRAINT sticker_uses_check CHECK (num_nonnulls(customer_id, branch_id, admin_id, rider_id) = 1);
DROP INDEX sticker_uses_who;
CREATE UNIQUE INDEX sticker_uses_who ON sticker_uses (COALESCE(customer_id, 0), COALESCE(branch_id, 0), COALESCE(admin_id, 0), COALESCE(rider_id, 0), sticker_id);

ALTER TABLE sticker_favs ADD COLUMN rider_id BIGINT REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE sticker_favs DROP CONSTRAINT sticker_favs_check;
ALTER TABLE sticker_favs ADD CONSTRAINT sticker_favs_check CHECK (num_nonnulls(customer_id, branch_id, admin_id, rider_id) = 1);
DROP INDEX sticker_favs_who;
CREATE UNIQUE INDEX sticker_favs_who ON sticker_favs (COALESCE(customer_id, 0), COALESCE(branch_id, 0), COALESCE(admin_id, 0), COALESCE(rider_id, 0), sticker_id);

ALTER TABLE sticker_daily DROP CONSTRAINT sticker_daily_side_check;
ALTER TABLE sticker_daily ADD CONSTRAINT sticker_daily_side_check CHECK (side IN ('customer', 'store', 'platform', 'rider'));

ALTER TABLE sticker_settings ADD COLUMN ai_suggest BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE sticker_settings DROP COLUMN ai_suggest;

DELETE FROM sticker_daily WHERE side = 'rider';
ALTER TABLE sticker_daily DROP CONSTRAINT sticker_daily_side_check;
ALTER TABLE sticker_daily ADD CONSTRAINT sticker_daily_side_check CHECK (side IN ('customer', 'store', 'platform'));

DELETE FROM sticker_favs WHERE rider_id IS NOT NULL;
DROP INDEX sticker_favs_who;
ALTER TABLE sticker_favs DROP CONSTRAINT sticker_favs_check;
ALTER TABLE sticker_favs DROP COLUMN rider_id;
ALTER TABLE sticker_favs ADD CONSTRAINT sticker_favs_check CHECK (num_nonnulls(customer_id, branch_id, admin_id) = 1);
CREATE UNIQUE INDEX sticker_favs_who ON sticker_favs (COALESCE(customer_id, 0), COALESCE(branch_id, 0), COALESCE(admin_id, 0), sticker_id);

DELETE FROM sticker_uses WHERE rider_id IS NOT NULL;
DROP INDEX sticker_uses_who;
ALTER TABLE sticker_uses DROP CONSTRAINT sticker_uses_check;
ALTER TABLE sticker_uses DROP COLUMN rider_id;
ALTER TABLE sticker_uses ADD CONSTRAINT sticker_uses_check CHECK (num_nonnulls(customer_id, branch_id, admin_id) = 1);
CREATE UNIQUE INDEX sticker_uses_who ON sticker_uses (COALESCE(customer_id, 0), COALESCE(branch_id, 0), COALESCE(admin_id, 0), sticker_id);

DELETE FROM rider_messages WHERE kind = 'sticker';
ALTER TABLE rider_messages DROP CONSTRAINT rider_messages_kind_check;
ALTER TABLE rider_messages ADD CONSTRAINT rider_messages_kind_check
    CHECK (kind IN ('text','quick','image','voice','video','call','event','location'));
