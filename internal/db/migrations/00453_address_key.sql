-- +goose Up
-- docs/PERFORMANCE_DESIGN.md P18: what the pages would otherwise work out
-- again for each row at each opening.

-- what a delivery's address is compared by (addr_key, migration 00051): the
-- customer addresses, the ranking and the map group by it. Worked out once,
-- when the address is written.
ALTER TABLE orders ADD COLUMN address_key TEXT GENERATED ALWAYS AS (addr_key(address_line)) STORED;

-- the stickers the stores sent in 30 days (商家会员): the few of them, not
-- every message there is
CREATE INDEX chat_messages_store_stickers ON chat_messages (sent_at) WHERE kind = 'sticker' AND sender = 'store';
CREATE INDEX support_messages_store_stickers ON support_messages (sent_at) WHERE kind = 'sticker' AND sender = 'store';

-- a merchant's stores: the platform's lists count them for each merchant
CREATE INDEX branches_merchant ON branches (merchant_id);

-- +goose Down
DROP INDEX branches_merchant;
DROP INDEX support_messages_store_stickers;
DROP INDEX chat_messages_store_stickers;
ALTER TABLE orders DROP COLUMN address_key;
