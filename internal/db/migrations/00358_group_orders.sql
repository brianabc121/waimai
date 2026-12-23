-- +goose Up
-- 顾客自己建群 第二批（二）(docs/USER_GROUP_DESIGN.md 第 11.2、12 节)：群里的拼单。
-- 拼单是群里的一条消息（kind 'gorder'）加一个大家往里加商品的购物车；发起人结算时
-- 它变成发起人的一张普通订单，金额照计价引擎算，一点不变（HD1）。这里多记的只有
-- “这一行是谁加的”（order_items.added_by，不参加任何金额计算，HD2）和每人应给发起人多少。
CREATE TABLE group_carts (
    id           BIGSERIAL PRIMARY KEY,
    group_id     BIGINT NOT NULL REFERENCES chat_groups(id) ON DELETE CASCADE,
    msg_id       BIGINT NOT NULL UNIQUE REFERENCES chat_group_messages(id) ON DELETE CASCADE,
    -- 发起人：结算、付钱给店铺的人
    customer_id  BIGINT NOT NULL REFERENCES customers(id),
    branch_id    BIGINT NOT NULL REFERENCES branches(id),
    brand_id     BIGINT NOT NULL REFERENCES brands(id),
    service_type TEXT NOT NULL CHECK (service_type IN ('delivery', 'pickup')),
    -- 发起时选的收货地址（发起人自己的），结算页先选上它；群友看不到
    address_id   BIGINT REFERENCES customer_addresses(id) ON DELETE SET NULL,
    -- 到这个时间群友不能再加；过 30 分钟发起人还没下单就作废（ZQ29）
    closes_at    TIMESTAMPTZ NOT NULL,
    -- open 在加商品或等发起人结算，ordered 已下单，cancelled 发起人取消，void 过期作废
    status       TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'ordered', 'cancelled', 'void')),
    order_id     BIGINT UNIQUE REFERENCES orders(id),
    ended_at     TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((status = 'ordered') = (order_id IS NOT NULL))
);
-- 一个群同时只能有 1 张没结算的拼单（ZQ29）
CREATE UNIQUE INDEX group_carts_one_open ON group_carts (group_id) WHERE status = 'open';
CREATE INDEX group_carts_due ON group_carts (closes_at) WHERE status = 'open';

-- 往拼单里加过商品的人，按先后（pos 0 是发起人）；下单时记每人应给多少（owed，“原来”），
-- 发起人可以勾“已收到”（只是记一笔，平台不经手这笔钱）
CREATE TABLE group_cart_payers (
    cart_id     BIGINT NOT NULL REFERENCES group_carts(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id),
    pos         INT NOT NULL CHECK (pos >= 0),
    owed        BIGINT CHECK (owed >= 0),
    paid_at     TIMESTAMPTZ,
    joined_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (cart_id, customer_id),
    UNIQUE (cart_id, pos)
);

-- 每人加的商品：商品、选项、数量、备注，和顾客自己的购物车一样
CREATE TABLE group_cart_items (
    id           BIGSERIAL PRIMARY KEY,
    cart_id      BIGINT NOT NULL REFERENCES group_carts(id) ON DELETE CASCADE,
    customer_id  BIGINT NOT NULL REFERENCES customers(id),
    item_id      BIGINT NOT NULL,
    qty          INT NOT NULL CHECK (qty BETWEEN 1 AND 99),
    option_ids   BIGINT[] NOT NULL DEFAULT '{}',
    note         TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 800),
    note_tag_ids BIGINT[] NOT NULL DEFAULT '{}',
    -- 加的时候这一行的样子（名字、选项、单价），只给拼单页显示；下单时不用它，照商品目录现算
    line         JSONB NOT NULL DEFAULT '{}',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX group_cart_items_cart ON group_cart_items (cart_id, customer_id);

-- 订单这边：这张单是哪张拼单下的，每一行是谁加的（空 = 发起人，下单后发起人自己加单的行也是）
ALTER TABLE orders ADD COLUMN group_cart_id BIGINT REFERENCES group_carts(id) ON DELETE SET NULL;
CREATE INDEX orders_group_cart ON orders (group_cart_id) WHERE group_cart_id IS NOT NULL;
ALTER TABLE order_items ADD COLUMN added_by BIGINT REFERENCES customers(id);

-- the list of kinds grows where it stands: other threads add to it too
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'chat_group_messages_kind_check' AND c.conrelid = 'chat_group_messages'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have || ARRAY['gorder']) k ORDER BY k);
    ALTER TABLE chat_group_messages DROP CONSTRAINT chat_group_messages_kind_check;
    EXECUTE format('ALTER TABLE chat_group_messages ADD CONSTRAINT chat_group_messages_kind_check CHECK (kind IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd

-- +goose Down
ALTER TABLE order_items DROP COLUMN added_by;
DROP INDEX orders_group_cart;
ALTER TABLE orders DROP COLUMN group_cart_id;
DROP TABLE group_cart_items;
DROP TABLE group_cart_payers;
DROP TABLE group_carts;
DELETE FROM chat_group_messages WHERE kind = 'gorder';
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'chat_group_messages_kind_check' AND c.conrelid = 'chat_group_messages'::regclass;
    have := ARRAY(SELECT k FROM unnest(have) k WHERE k <> 'gorder' ORDER BY k);
    ALTER TABLE chat_group_messages DROP CONSTRAINT chat_group_messages_kind_check;
    EXECUTE format('ALTER TABLE chat_group_messages ADD CONSTRAINT chat_group_messages_kind_check CHECK (kind IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd
