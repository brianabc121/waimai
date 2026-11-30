-- +goose Up
-- Customer groups, third batch (docs/CUSTOMER_GROUP_DESIGN.md §10.5, §9.6,
-- §12.5, §16): pre-order relays, the receipt's group code, and where a
-- joining gift was given from, for the platform's look at gifts taken by
-- many new accounts at once.

-- a relay is a perk: the title is its question, the goods its options; the
-- orders are the customers' own scheduled orders (orders.relay_id)
ALTER TABLE group_perks DROP CONSTRAINT group_perks_kind_check;
ALTER TABLE group_perks ADD CONSTRAINT group_perks_kind_check CHECK (kind IN ('coupon', 'rush', 'poll', 'relay'));
ALTER TABLE group_perks DROP CONSTRAINT group_perks_check;
ALTER TABLE group_perks ADD CONSTRAINT group_perks_check CHECK ((kind IN ('poll', 'relay')) = (batch_id IS NULL));
ALTER TABLE group_perks DROP CONSTRAINT group_perks_check1;
ALTER TABLE group_perks ADD CONSTRAINT group_perks_check1 CHECK (kind NOT IN ('poll', 'relay') OR ends_at IS NOT NULL);
ALTER TABLE group_perks
    ADD COLUMN service  TEXT NOT NULL DEFAULT '' CHECK (service IN ('', 'delivery', 'pickup')),
    ADD COLUMN serve_at TIMESTAMPTZ,
    ADD COLUMN cap      INT CHECK (cap BETWEEN 1 AND 999),
    ADD CONSTRAINT group_perks_relay CHECK ((kind = 'relay') = (serve_at IS NOT NULL AND service <> ''));

ALTER TABLE orders ADD COLUMN relay_id BIGINT REFERENCES group_perks(id) ON DELETE SET NULL;
CREATE INDEX orders_relay ON orders (relay_id) WHERE relay_id IS NOT NULL;

-- the store prints its brand's group code under the receipt (§16)
ALTER TABLE brands ADD COLUMN group_receipt_qr BOOLEAN NOT NULL DEFAULT false;

-- where a joining gift was taken from: the network (an IPv4 /24, an IPv6 /48)
-- and the browser's own random mark, nothing else (§12.5)
ALTER TABLE chat_group_gifts
    ADD COLUMN net    TEXT NOT NULL DEFAULT '' CHECK (length(net) <= 64),
    ADD COLUMN device TEXT NOT NULL DEFAULT '' CHECK (length(device) <= 64);
CREATE INDEX chat_group_gifts_at ON chat_group_gifts (at);

-- +goose Down
DROP INDEX chat_group_gifts_at;
ALTER TABLE chat_group_gifts DROP COLUMN net, DROP COLUMN device;
ALTER TABLE brands DROP COLUMN group_receipt_qr;
DROP INDEX orders_relay;
ALTER TABLE orders DROP COLUMN relay_id;
DELETE FROM chat_group_messages WHERE perk_id IN (SELECT id FROM group_perks WHERE kind = 'relay');
DELETE FROM group_perks WHERE kind = 'relay';
ALTER TABLE group_perks DROP CONSTRAINT group_perks_relay, DROP COLUMN service, DROP COLUMN serve_at, DROP COLUMN cap;
ALTER TABLE group_perks DROP CONSTRAINT group_perks_check1;
ALTER TABLE group_perks ADD CONSTRAINT group_perks_check1 CHECK (kind <> 'poll' OR ends_at IS NOT NULL);
ALTER TABLE group_perks DROP CONSTRAINT group_perks_check;
ALTER TABLE group_perks ADD CONSTRAINT group_perks_check CHECK ((kind = 'poll') = (batch_id IS NULL));
ALTER TABLE group_perks DROP CONSTRAINT group_perks_kind_check;
ALTER TABLE group_perks ADD CONSTRAINT group_perks_kind_check CHECK (kind IN ('coupon', 'rush', 'poll'));
