-- +goose Up
-- The head office's promotions (总部活动, docs/CHAIN_DESIGN.md §10.1, §24.15,
-- rules LS2 and LS4 of docs/PRICING_CHECK.md §2.2h). The head office writes a
-- promotion once, for some of its stores and brands; every store it is for
-- gets a copy of its own in promotions (hq_promotion_id) with the store's
-- goods and brands in place of the head office's. Quotes, orders and the
-- storefront take the copy as one more of the store's promotions, so the
-- pricing engine and the order snapshots stay as they are.

CREATE TABLE hq_promotions (
    id               BIGSERIAL PRIMARY KEY,
    merchant_id      BIGINT NOT NULL REFERENCES merchants(id),
    -- the stores of this currency get it (amounts are in it)
    currency         TEXT NOT NULL,
    scope            TEXT NOT NULL DEFAULT 'delivery' CHECK (scope IN ('delivery','dine_in','service')),
    name             TEXT NOT NULL,
    name_en          TEXT NOT NULL DEFAULT '',
    kind             TEXT NOT NULL CHECK (kind IN ('amount_off','percent_off','free_delivery','dish_percent','dish_second',
                         'dish_limit_order','dish_limit_day','dish_gift')),
    threshold        BIGINT NOT NULL DEFAULT 0 CHECK (threshold >= 0),
    value            BIGINT NOT NULL DEFAULT 0 CHECK (value >= 0),
    max_discount     BIGINT CHECK (max_discount > 0),
    applies_delivery BOOLEAN NOT NULL DEFAULT true,
    applies_pickup   BOOLEAN NOT NULL DEFAULT true,
    starts_at        TIMESTAMPTZ,
    ends_at          TIMESTAMPTZ,
    daily_start      TEXT NOT NULL DEFAULT '00:00',
    daily_end        TEXT NOT NULL DEFAULT '00:00',
    -- over all the stores together
    total_quota      INT CHECK (total_quota > 0),
    per_phone_limit  INT CHECK (per_phone_limit > 0),
    used_count       INT NOT NULL DEFAULT 0 CHECK (used_count >= 0),
    status           TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','active','paused','ended')),
    -- the stores: every store, or the groups and stores of hq_promotion_scopes
    scope_all        BOOLEAN NOT NULL DEFAULT true,
    -- the brands: each store's main brand, and the outlets of these head office brands
    main_brand       BOOLEAN NOT NULL DEFAULT true,
    chain_brand_ids  BIGINT[] NOT NULL DEFAULT '{}',
    -- the head office goods of an item promotion, and the gift of a gift promotion
    hq_item_ids      BIGINT[] NOT NULL DEFAULT '{}',
    gift_hq_item_id  BIGINT REFERENCES hq_items(id),
    -- who pays for it (LS4): the head office (true) or the store; only the reports read it
    hq_funded        BOOLEAN NOT NULL DEFAULT true,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by       BIGINT REFERENCES users(id),
    CHECK (total_quota IS NULL OR used_count <= total_quota),
    CHECK (main_brand OR cardinality(chain_brand_ids) > 0)
);
CREATE INDEX hq_promotions_merchant ON hq_promotions (merchant_id);

CREATE TABLE hq_promotion_scopes (
    hq_promotion_id BIGINT NOT NULL REFERENCES hq_promotions(id) ON DELETE CASCADE,
    group_id        BIGINT REFERENCES store_groups(id) ON DELETE CASCADE,
    branch_id       BIGINT REFERENCES branches(id) ON DELETE CASCADE,
    CHECK ((group_id IS NULL) <> (branch_id IS NULL))
);
CREATE UNIQUE INDEX hq_promotion_scopes_group ON hq_promotion_scopes (hq_promotion_id, group_id) WHERE group_id IS NOT NULL;
CREATE UNIQUE INDEX hq_promotion_scopes_branch ON hq_promotion_scopes (hq_promotion_id, branch_id) WHERE branch_id IS NOT NULL;

-- A store's copy. Its used_count is the store's own; the quota is counted on
-- the head office row. A copy is never deleted (orders point at it): a store
-- the promotion is no longer for keeps it as ended.
ALTER TABLE promotions
    ADD COLUMN hq_promotion_id BIGINT REFERENCES hq_promotions(id),
    ADD COLUMN hq_funded BOOLEAN NOT NULL DEFAULT false,
    ADD CONSTRAINT promotions_hq_funded CHECK (NOT hq_funded OR hq_promotion_id IS NOT NULL);
CREATE UNIQUE INDEX promotions_hq ON promotions (hq_promotion_id, branch_id) WHERE hq_promotion_id IS NOT NULL;

-- the limit per customer of a head office promotion counts at every store
ALTER TABLE promotion_redemptions ADD COLUMN hq_promotion_id BIGINT REFERENCES hq_promotions(id);
CREATE INDEX promotion_redemptions_hq ON promotion_redemptions (hq_promotion_id, phone)
    WHERE status = 'applied' AND hq_promotion_id IS NOT NULL;

-- Who pays for a discount the store gives (LS4): the head office or the
-- store. It is still the store's discount on the order (funded_by 'store',
-- D3); only the reports split it.
ALTER TABLE order_discounts
    ADD COLUMN hq_funded BOOLEAN NOT NULL DEFAULT false,
    ADD CONSTRAINT order_discounts_hq_funded CHECK (NOT hq_funded OR funded_by = 'store');

-- the stores may run promotions of their own (门店可以自己做活动); off: only
-- the head office's (purchase limits stay theirs)
ALTER TABLE merchants ADD COLUMN local_promos BOOLEAN NOT NULL DEFAULT true;

-- +goose Down
ALTER TABLE merchants DROP COLUMN local_promos;
ALTER TABLE order_discounts DROP CONSTRAINT order_discounts_hq_funded, DROP COLUMN hq_funded;
DROP INDEX promotion_redemptions_hq;
ALTER TABLE promotion_redemptions DROP COLUMN hq_promotion_id;
DROP INDEX promotions_hq;
ALTER TABLE promotions DROP CONSTRAINT promotions_hq_funded, DROP COLUMN hq_funded, DROP COLUMN hq_promotion_id;
DROP TABLE hq_promotion_scopes;
DROP TABLE hq_promotions;
