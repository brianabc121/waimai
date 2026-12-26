-- +goose Up
-- 关注礼 (docs/FOLLOW_DESIGN.md GS77, §23.7): a store's coupon for whoever
-- follows it for the first time. It is a batch of coupon_batches like every
-- coupon a store gives (source 'follow', given by issueCoupon, used at
-- checkout like any store coupon): nothing here works out money. One a
-- brand that is not ended; day_quota is the most it gives a day of the
-- store's, total_quota the most in all.

-- the list of sources is added to by other features too: one more on the
-- list as it is, not the list written again
-- +goose StatementBegin
DO $$
DECLARE def TEXT;
BEGIN
    SELECT pg_get_constraintdef(oid) INTO def FROM pg_constraint
        WHERE conname = 'coupon_batches_source_check' AND conrelid = 'coupon_batches'::regclass;
    IF def NOT LIKE '%''follow''%' THEN
        ALTER TABLE coupon_batches DROP CONSTRAINT coupon_batches_source_check;
        EXECUTE 'ALTER TABLE coupon_batches ADD CONSTRAINT coupon_batches_source_check '
            || replace(def, 'ARRAY[', 'ARRAY[''follow''::text, ');
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE coupon_batches
    ADD COLUMN day_quota INT CHECK (day_quota IS NULL OR day_quota > 0),
    ADD CONSTRAINT coupon_batches_follow_only CHECK (source = 'follow' OR day_quota IS NULL);
CREATE UNIQUE INDEX coupon_batches_follow_gift ON coupon_batches (brand_id) WHERE source = 'follow' AND status <> 'ended';

-- who got a brand's gift: once a lifetime, also after letting the store go
-- and following it again, and whatever batch the gift was of. The line is
-- kept for good: it is what "once" is asked of.
CREATE TABLE follow_gift_claims (
    brand_id    BIGINT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    batch_id    BIGINT NOT NULL REFERENCES coupon_batches(id),
    coupon_id   BIGINT NOT NULL REFERENCES customer_coupons(id) ON DELETE CASCADE,
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (brand_id, customer_id)
);
CREATE INDEX follow_gift_claims_batch ON follow_gift_claims (batch_id, at);
CREATE INDEX follow_gift_claims_customer ON follow_gift_claims (customer_id);
CREATE INDEX follow_gift_claims_coupon ON follow_gift_claims (coupon_id);

-- +goose Down
DROP TABLE follow_gift_claims;
DROP INDEX coupon_batches_follow_gift;
ALTER TABLE coupon_batches DROP CONSTRAINT coupon_batches_follow_only, DROP COLUMN day_quota;
-- the gifts given stay usable; their batch becomes a store's claimable one, paused
UPDATE coupon_batches SET source = 'claim', status = CASE WHEN status = 'active' THEN 'paused' ELSE status END WHERE source = 'follow';
UPDATE customer_coupons SET source = 'claim' WHERE source = 'follow';
-- +goose StatementBegin
DO $$
DECLARE def TEXT;
BEGIN
    SELECT pg_get_constraintdef(oid) INTO def FROM pg_constraint
        WHERE conname = 'coupon_batches_source_check' AND conrelid = 'coupon_batches'::regclass;
    ALTER TABLE coupon_batches DROP CONSTRAINT coupon_batches_source_check;
    EXECUTE 'ALTER TABLE coupon_batches ADD CONSTRAINT coupon_batches_source_check '
        || replace(def, '''follow''::text, ', '');
END $$;
-- +goose StatementEnd
