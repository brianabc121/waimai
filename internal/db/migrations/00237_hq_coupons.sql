-- +goose Up
-- The head office's coupons (连锁券, docs/CHAIN_DESIGN.md §10.2, §24.16, rule
-- LS3 of docs/PRICING_CHECK.md §2.2h). The head office gives coupons to
-- claim (issuer 'hq', merchant_id set, no store of its own): a customer
-- claims one on the page of any store it is for, and it works at every store
-- it is for. A coupon keeps where it works as it was when claimed: every
-- store of the merchant (scope 'all'), or the stores it was for then
-- (scope 'only', scope_branch_ids, the groups resolved), and which brands
-- (each store's main brand, the outlets of some head office brands). The
-- store where it was claimed is its branch_id and brand_id (its page).

ALTER TABLE coupon_batches DROP CONSTRAINT coupon_batches_issuer_check;
ALTER TABLE coupon_batches
    ADD CONSTRAINT coupon_batches_issuer_check CHECK (issuer IN ('store', 'platform', 'hq')),
    ADD COLUMN merchant_id BIGINT REFERENCES merchants(id),
    -- who pays for its coupons (LS4): the head office, or the store they are used at
    ADD COLUMN hq_funded BOOLEAN NOT NULL DEFAULT false,
    -- the store groups it is for (scope 'only'), besides the stores in scope_branch_ids
    ADD COLUMN hq_group_ids BIGINT[] NOT NULL DEFAULT '{}',
    ADD COLUMN main_brand BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN chain_brand_ids BIGINT[] NOT NULL DEFAULT '{}',
    ADD CONSTRAINT coupon_batches_hq CHECK ((issuer = 'hq') = (merchant_id IS NOT NULL)),
    ADD CONSTRAINT coupon_batches_hq_funded CHECK (NOT hq_funded OR issuer = 'hq'),
    ADD CONSTRAINT coupon_batches_hq_claim CHECK (issuer <> 'hq' OR (source = 'claim' AND scope IN ('all', 'only')
        AND (main_brand OR cardinality(chain_brand_ids) > 0)));
CREATE INDEX coupon_batches_merchant ON coupon_batches (merchant_id) WHERE merchant_id IS NOT NULL;

ALTER TABLE customer_coupons
    ADD COLUMN merchant_id BIGINT REFERENCES merchants(id),
    ADD COLUMN hq_funded BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN hq_group_ids BIGINT[] NOT NULL DEFAULT '{}',
    ADD COLUMN main_brand BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN chain_brand_ids BIGINT[] NOT NULL DEFAULT '{}',
    ADD CONSTRAINT customer_coupons_hq CHECK ((issuer = 'hq') = (merchant_id IS NOT NULL)),
    ADD CONSTRAINT customer_coupons_hq_funded CHECK (NOT hq_funded OR issuer = 'hq');

-- +goose Down
ALTER TABLE customer_coupons DROP CONSTRAINT customer_coupons_hq_funded, DROP CONSTRAINT customer_coupons_hq,
    DROP COLUMN chain_brand_ids, DROP COLUMN main_brand, DROP COLUMN hq_group_ids, DROP COLUMN hq_funded, DROP COLUMN merchant_id;
DROP INDEX coupon_batches_merchant;
ALTER TABLE coupon_batches DROP CONSTRAINT coupon_batches_hq_claim, DROP CONSTRAINT coupon_batches_hq_funded,
    DROP CONSTRAINT coupon_batches_hq, DROP COLUMN chain_brand_ids, DROP COLUMN main_brand, DROP COLUMN hq_group_ids,
    DROP COLUMN hq_funded, DROP COLUMN merchant_id, DROP CONSTRAINT coupon_batches_issuer_check,
    ADD CONSTRAINT coupon_batches_issuer_check CHECK (issuer IN ('store', 'platform'));
