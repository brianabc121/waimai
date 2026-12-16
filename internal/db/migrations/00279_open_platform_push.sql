-- +goose Up
-- The open API, fifth batch, first part (docs/OPEN_API_DESIGN.md §5.3, §5.4,
-- §7): delivery platforms and aggregators push orders into stores that agreed
-- to it. A partner signs in with its client id and secret for a token of an
-- hour; a store hands it a one-time binding code; each pushed order is priced
-- at the platform's own unit prices (rule KF1) and checked against what the
-- platform says the customer paid (KF3).

-- 接入方 (§5.3): made by the platform's administrators.
CREATE TABLE open_partners (
    id               BIGSERIAL PRIMARY KEY,
    name             TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60),
    contact          TEXT NOT NULL DEFAULT '' CHECK (char_length(contact) <= 200),
    -- the delivery platforms it pushes for (an aggregator: several)
    platform_ids     BIGINT[] NOT NULL CHECK (cardinality(platform_ids) BETWEEN 1 AND 20),
    mode             TEXT NOT NULL DEFAULT 'live' CHECK (mode IN ('live', 'test')),
    client_id        TEXT NOT NULL UNIQUE,
    -- HMAC of the secret with the server's secret; the secret is shown once
    secret_hash      BYTEA NOT NULL UNIQUE,
    secret_last4     TEXT NOT NULL,
    -- the secret before 换一把新的 works until old_until (24 hours)
    old_secret_hash  BYTEA,
    old_secret_last4 TEXT NOT NULL DEFAULT '',
    old_until        TIMESTAMPTZ,
    -- auto: a pushed order is accepted at once (the store took it on the
    -- platform's tablet); store: staff accept or reject it here (§7.8, Q10)
    accept_mode      TEXT NOT NULL DEFAULT 'auto' CHECK (accept_mode IN ('auto', 'store')),
    -- addresses or ranges (CIDR) it may call from; none = anywhere
    allowed_ips      TEXT[] NOT NULL DEFAULT '{}',
    -- where the callbacks go (fifth batch, second part)
    callback_url     TEXT NOT NULL DEFAULT '',
    -- paused: refused for a while; disabled: for good
    status           TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'paused', 'disabled')),
    status_reason    TEXT NOT NULL DEFAULT '',
    status_at        TIMESTAMPTZ,
    status_by        BIGINT REFERENCES users(id),
    created_by       BIGINT NOT NULL REFERENCES users(id),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at     TIMESTAMPTZ,
    last_used_ip     TEXT NOT NULL DEFAULT ''
);

-- The tokens of an hour (OAuth 2 client credentials, Q6); only their HMAC.
CREATE TABLE open_partner_tokens (
    hash        BYTEA PRIMARY KEY,
    partner_id  BIGINT NOT NULL REFERENCES open_partners(id) ON DELETE CASCADE,
    expires_at  TIMESTAMPTZ NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    ip          TEXT NOT NULL DEFAULT ''
);
CREATE INDEX open_partner_tokens_partner_idx ON open_partner_tokens (partner_id);

-- 绑定码 (§5.4, Q7): the store's owner makes one for a brand's shop on a
-- platform; 30 minutes, used once. Only its HMAC is kept.
CREATE TABLE open_binding_codes (
    id          BIGSERIAL PRIMARY KEY,
    code_hash   BYTEA NOT NULL UNIQUE,
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    brand_id    BIGINT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    platform_id BIGINT NOT NULL REFERENCES delivery_platforms(id),
    created_by  BIGINT NOT NULL REFERENCES users(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at  TIMESTAMPTZ NOT NULL,
    used_at     TIMESTAMPTZ,
    used_by     BIGINT REFERENCES open_partners(id)
);
CREATE INDEX open_binding_codes_branch_idx ON open_binding_codes (branch_id, created_at DESC);

-- A brand's shop on a platform, connected through a partner with a code:
-- shop_ref is the platform's number of the shop (GF-4412). One number of a
-- platform is one shop here.
ALTER TABLE branch_platforms ADD COLUMN partner_id BIGINT REFERENCES open_partners(id),
    ADD COLUMN bound_at TIMESTAMPTZ;
CREATE UNIQUE INDEX branch_platforms_bound_ref ON branch_platforms (platform_id, shop_ref) WHERE partner_id IS NOT NULL;

-- 未对应商品 (§7.5, Q9): each store's hidden item that a pushed line we
-- could not match hangs on; never sold, never on a menu.
ALTER TABLE menu_items ADD COLUMN placeholder BOOLEAN NOT NULL DEFAULT false;
CREATE UNIQUE INDEX menu_items_placeholder ON menu_items (branch_id) WHERE placeholder;

-- A line priced at the platform's pushed price (KF1) says so.
ALTER TABLE order_items ADD COLUMN price_source TEXT NOT NULL DEFAULT '' CHECK (price_source IN ('', 'platform_push'));

-- 平台商品对应: a platform's item number that matched one of ours before.
CREATE TABLE platform_item_maps (
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    brand_id    BIGINT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    platform_id BIGINT NOT NULL REFERENCES delivery_platforms(id),
    ref         TEXT NOT NULL CHECK (char_length(ref) BETWEEN 1 AND 80),
    item_id     BIGINT NOT NULL REFERENCES menu_items(id) ON DELETE CASCADE,
    created_by  BIGINT REFERENCES users(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, brand_id, platform_id, ref)
);

-- One row a pushed order (KF2): a partner's number of an order is one order,
-- for ever. platform_paid is what the platform said the customer paid,
-- our_total what we worked out when it came (KF3). body is what was pushed,
-- sealed, kept 30 days (§9.3).
CREATE TABLE platform_pushes (
    order_id          BIGINT PRIMARY KEY REFERENCES orders(id),
    partner_id        BIGINT NOT NULL REFERENCES open_partners(id),
    branch_id         BIGINT NOT NULL REFERENCES branches(id),
    platform_id       BIGINT NOT NULL REFERENCES delivery_platforms(id),
    platform_order_no TEXT NOT NULL,
    shop_ref          TEXT NOT NULL,
    platform_paid     BIGINT NOT NULL CHECK (platform_paid >= 0),
    our_total         BIGINT NOT NULL,
    amount_check      TEXT NOT NULL CHECK (amount_check IN ('ok', 'mismatch')),
    unmatched_lines   INT NOT NULL DEFAULT 0,
    commission_given  BIGINT,
    body              BYTEA,
    -- the platform's rider (§7.2 ④) and the time of the newest update
    rider_status      TEXT NOT NULL DEFAULT '' CHECK (rider_status IN ('', 'assigned', 'arrived', 'picked_up', 'delivered', 'failed')),
    rider_name        TEXT NOT NULL DEFAULT '',
    rider_at          TIMESTAMPTZ,
    cancelled_at      TIMESTAMPTZ,
    cancel_reason     TEXT NOT NULL DEFAULT '',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (partner_id, platform_order_no),
    CHECK ((amount_check = 'mismatch') = (our_total <> platform_paid))
);
CREATE INDEX platform_pushes_branch_idx ON platform_pushes (branch_id, created_at DESC);
CREATE INDEX platform_pushes_partner_idx ON platform_pushes (partner_id, created_at DESC);

-- The lines as pushed, by our line: the platform's unit price stays beside
-- the line it priced (KF1), how it was matched (KF4).
CREATE TABLE platform_push_lines (
    order_item_id BIGINT PRIMARY KEY REFERENCES order_items(id),
    order_id      BIGINT NOT NULL REFERENCES platform_pushes(order_id),
    seq           INT NOT NULL,
    ref           TEXT NOT NULL DEFAULT '',
    code          TEXT NOT NULL DEFAULT '',
    name          TEXT NOT NULL,
    qty           INT NOT NULL CHECK (qty > 0),
    unit_price    BIGINT NOT NULL CHECK (unit_price >= 0),
    matched       TEXT NOT NULL CHECK (matched IN ('code', 'map', 'none')),
    UNIQUE (order_id, seq)
);

-- The platform's numbers of a partner's limits (§8.2): push a second and
-- each store's a minute, its other calls, the catalog a store's a minute.
ALTER TABLE api_limit_rules DROP CONSTRAINT api_limit_rules_layer_check;
ALTER TABLE api_limit_rules ADD CONSTRAINT api_limit_rules_layer_check CHECK (layer IN ('read', 'write', 'heavy', 'quarter',
    'concurrent', 'merchant', 'merchant_heavy', 'merchant_daily', 'push', 'push_store', 'calls', 'catalog'));

-- +goose StatementBegin
-- order.amount_mismatch (KF3): the order is taken as it is, the merchant hears
CREATE FUNCTION open_push_events() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NEW.amount_check = 'mismatch' THEN
        PERFORM open_event(NEW.branch_id, 'order.amount_mismatch', 'order', NEW.order_id,
            jsonb_build_object('platform_paid', NEW.platform_paid, 'our_total', NEW.our_total));
    END IF;
    RETURN NULL;
END
$f$;

-- the hidden 未对应商品 is no news
CREATE OR REPLACE FUNCTION open_item_events() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NEW.placeholder THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'INSERT' THEN
        PERFORM open_event(NEW.branch_id, 'item.updated', 'item', NEW.id, '{}');
    ELSIF NEW.sold_out AND NOT OLD.sold_out THEN
        PERFORM open_event(NEW.branch_id, 'item.sold_out', 'item', NEW.id, '{}');
    ELSIF OLD.sold_out AND NOT NEW.sold_out THEN
        PERFORM open_event(NEW.branch_id, 'item.back_in_stock', 'item', NEW.id, '{}');
    ELSIF (NEW.name, NEW.price, NEW.published, NEW.archived, NEW.category_id, NEW.description, NEW.image_url, NEW.local_price, NEW.hq_off)
        IS DISTINCT FROM (OLD.name, OLD.price, OLD.published, OLD.archived, OLD.category_id, OLD.description, OLD.image_url, OLD.local_price, OLD.hq_off) THEN
        PERFORM open_event(NEW.branch_id, 'item.updated', 'item', NEW.id,
            jsonb_build_object('name', OLD.name, 'price', OLD.price, 'published', OLD.published, 'archived', OLD.archived));
    END IF;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER open_push_events AFTER INSERT ON platform_pushes FOR EACH ROW EXECUTE FUNCTION open_push_events();

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION open_item_events() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF TG_OP = 'INSERT' THEN
        PERFORM open_event(NEW.branch_id, 'item.updated', 'item', NEW.id, '{}');
    ELSIF NEW.sold_out AND NOT OLD.sold_out THEN
        PERFORM open_event(NEW.branch_id, 'item.sold_out', 'item', NEW.id, '{}');
    ELSIF OLD.sold_out AND NOT NEW.sold_out THEN
        PERFORM open_event(NEW.branch_id, 'item.back_in_stock', 'item', NEW.id, '{}');
    ELSIF (NEW.name, NEW.price, NEW.published, NEW.archived, NEW.category_id, NEW.description, NEW.image_url, NEW.local_price, NEW.hq_off)
        IS DISTINCT FROM (OLD.name, OLD.price, OLD.published, OLD.archived, OLD.category_id, OLD.description, OLD.image_url, OLD.local_price, OLD.hq_off) THEN
        PERFORM open_event(NEW.branch_id, 'item.updated', 'item', NEW.id,
            jsonb_build_object('name', OLD.name, 'price', OLD.price, 'published', OLD.published, 'archived', OLD.archived));
    END IF;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
DROP TRIGGER open_push_events ON platform_pushes;
DROP FUNCTION open_push_events();
DELETE FROM api_limit_rules WHERE layer IN ('push', 'push_store', 'calls', 'catalog');
ALTER TABLE api_limit_rules DROP CONSTRAINT api_limit_rules_layer_check;
ALTER TABLE api_limit_rules ADD CONSTRAINT api_limit_rules_layer_check CHECK (layer IN ('read', 'write', 'heavy', 'quarter',
    'concurrent', 'merchant', 'merchant_heavy', 'merchant_daily'));
DROP TABLE platform_push_lines;
DROP TABLE platform_pushes;
DROP TABLE platform_item_maps;
ALTER TABLE order_items DROP COLUMN price_source;
DROP INDEX menu_items_placeholder;
ALTER TABLE menu_items DROP COLUMN placeholder;
DROP INDEX branch_platforms_bound_ref;
ALTER TABLE branch_platforms DROP COLUMN bound_at, DROP COLUMN partner_id;
DROP TABLE open_binding_codes;
DROP TABLE open_partner_tokens;
DROP TABLE open_partners;
