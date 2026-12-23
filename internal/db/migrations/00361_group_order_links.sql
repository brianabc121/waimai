-- +goose Up
-- 商家发起拼单和分享加入，第一批：顾客拼单走出群 (docs/MERCHANT_GROUP_ORDER_DESIGN.md
-- §10, FX1–FX10, HD8). A group order of customers can now be started on a
-- store's page as well as in a group: it then belongs to no group (and has no
-- message) until its starter sends it to one. Every group order has a link
-- (/go/<code>) whoever has may open; to add goods they sign in and take a name
-- for this group order, without coming into any group. Its starter may treat
-- everyone (they owe nothing), with the most each may add.

ALTER TABLE group_carts ALTER COLUMN group_id DROP NOT NULL;
ALTER TABLE group_carts ALTER COLUMN msg_id DROP NOT NULL;
ALTER TABLE group_carts
    -- the link: whoever has it may come in while it takes goods (FX3, FX4)
    ADD COLUMN code TEXT,
    ADD COLUMN link_on BOOLEAN NOT NULL DEFAULT true,
    -- 我请客 (FX9): the others owe nothing; cap is the most each of them may
    -- add, at the prices the goods are added at (none: no cap)
    ADD COLUMN treat BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN cap BIGINT CHECK (cap > 0),
    -- where it was started: in a group, or on the store's page
    ADD COLUMN origin TEXT NOT NULL DEFAULT 'group' CHECK (origin IN ('group', 'store')),
    -- the store's name and the starter's words, for one in no group (one in a
    -- group keeps them sealed on its message, like before)
    ADD COLUMN store_name TEXT NOT NULL DEFAULT '' CHECK (char_length(store_name) <= 200),
    ADD COLUMN note TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 60),
    ADD CONSTRAINT group_carts_in_group CHECK ((group_id IS NULL) = (msg_id IS NULL)),
    ADD CONSTRAINT group_carts_cap_treat CHECK (cap IS NULL OR treat);
UPDATE group_carts SET code = substr(md5(random()::text || id::text), 1, 12) WHERE code IS NULL;
ALTER TABLE group_carts ALTER COLUMN code SET NOT NULL;
CREATE UNIQUE INDEX group_carts_code ON group_carts (code);
-- one customer has two open at most that are in no group (FX2)
CREATE INDEX group_carts_open_alone ON group_carts (customer_id) WHERE status = 'open' AND group_id IS NULL;

-- The people of a group order as it knows them beyond who added goods: who
-- came in by its link and the name they took for it (FX5, FX6), a name its
-- starter or a member of its group took for it (via start, group), and who
-- its starter put out (FX7: what they added is gone, and they cannot come in
-- again).
CREATE TABLE group_cart_people (
    cart_id     BIGINT NOT NULL REFERENCES group_carts(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id),
    via         TEXT NOT NULL CHECK (via IN ('start', 'group', 'link')),
    nick        TEXT NOT NULL DEFAULT '' CHECK (char_length(nick) <= 12),
    out_at      TIMESTAMPTZ,
    joined_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (cart_id, customer_id)
);

-- +goose Down
DROP TABLE group_cart_people;
DROP INDEX group_carts_open_alone;
DROP INDEX group_carts_code;
DELETE FROM group_carts WHERE group_id IS NULL;
ALTER TABLE group_carts DROP CONSTRAINT group_carts_cap_treat, DROP CONSTRAINT group_carts_in_group,
    DROP COLUMN note, DROP COLUMN store_name, DROP COLUMN origin, DROP COLUMN cap, DROP COLUMN treat,
    DROP COLUMN link_on, DROP COLUMN code;
ALTER TABLE group_carts ALTER COLUMN msg_id SET NOT NULL;
ALTER TABLE group_carts ALTER COLUMN group_id SET NOT NULL;
