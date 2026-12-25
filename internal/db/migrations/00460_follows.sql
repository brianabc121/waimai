-- +goose Up
-- 关注 (docs/FOLLOW_DESIGN.md §17.1, first batch): a customer follows another
-- customer, one way and without being let (GS1); following a store is the
-- row customer_favorites always was ("收藏" = 关注店铺, GS3). No one's money
-- is here.

-- who follows whom among customers. starred: "特别关注" (GS12); source: where
-- the button was (GS14); told_at: when the followed was last told (GS10)
CREATE TABLE customer_follows (
    follower_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    target_id   BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    starred     BOOLEAN NOT NULL DEFAULT false,
    source      TEXT NOT NULL DEFAULT '',
    told_at     TIMESTAMPTZ,
    PRIMARY KEY (follower_id, target_id),
    CHECK (follower_id <> target_id)
);
CREATE INDEX customer_follows_target ON customer_follows (target_id, created_at DESC);

-- 收藏 = 关注店铺: the same two marks
ALTER TABLE customer_favorites ADD COLUMN starred BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN source TEXT NOT NULL DEFAULT '';
COMMENT ON TABLE customer_favorites IS '收藏 = 关注店铺 (docs/FOLLOW_DESIGN.md GS3)';
CREATE INDEX customer_favorites_brand ON customer_favorites (brand_id, created_at DESC);

-- every follow and unfollow, of a person or a store: the day's and the
-- hour's limits (GS9), following the same one again and again (GS10), the
-- store's trend. Kept 90 days.
CREATE TABLE follow_log (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    customer_id     BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    target_customer BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    target_brand    BIGINT REFERENCES brands(id) ON DELETE CASCADE,
    followed        BOOLEAN NOT NULL,
    source          TEXT NOT NULL DEFAULT '',
    at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (num_nonnulls(target_customer, target_brand) = 1)
);
CREATE INDEX follow_log_who ON follow_log (customer_id, at DESC);
CREATE INDEX follow_log_brand ON follow_log (target_brand, at DESC) WHERE target_brand IS NOT NULL;
CREATE INDEX follow_log_at ON follow_log (at);

-- the numbers on a page are counted once and kept (GS20): counted again
-- whole when a follow of the account changes, compared each night. The four
-- switches of the privacy page (GS66) and when the two lists were last
-- opened (GS22, GS35).
ALTER TABLE community_profiles
    ADD COLUMN followers      INT NOT NULL DEFAULT 0 CHECK (followers >= 0),
    ADD COLUMN following      INT NOT NULL DEFAULT 0 CHECK (following >= 0),
    ADD COLUMN follow_ok      BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN lists_public   BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN suggest_ok     BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN fans_notify    BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN follow_seen_at TIMESTAMPTZ,
    ADD COLUMN fans_seen_at   TIMESTAMPTZ;
-- a store's: of the brand; a head office brand's page adds its outlets' up
ALTER TABLE brands ADD COLUMN followers INT NOT NULL DEFAULT 0 CHECK (followers >= 0);

-- the limits and the mix, the platform's to change (GS80)
ALTER TABLE community_settings ADD COLUMN follow_rules JSONB NOT NULL DEFAULT '{}';

-- the page "关注" reads a person's posts by when they went out
CREATE INDEX posts_customer_time ON posts (customer_id, publish_at DESC) WHERE status = 'published' AND customer_id IS NOT NULL;

-- the stores kept so far are followed: count them
UPDATE brands br SET followers = n.n FROM (SELECT brand_id, count(*) AS n FROM customer_favorites GROUP BY 1) n WHERE n.brand_id = br.id;
UPDATE community_profiles cp SET following = n.n FROM (SELECT customer_id, count(*) AS n FROM customer_favorites GROUP BY 1) n
    WHERE n.customer_id = cp.customer_id;

-- +goose Down
DROP INDEX posts_customer_time;
ALTER TABLE community_settings DROP COLUMN follow_rules;
ALTER TABLE brands DROP COLUMN followers;
ALTER TABLE community_profiles DROP COLUMN followers, DROP COLUMN following, DROP COLUMN follow_ok, DROP COLUMN lists_public,
    DROP COLUMN suggest_ok, DROP COLUMN fans_notify, DROP COLUMN follow_seen_at, DROP COLUMN fans_seen_at;
DROP TABLE follow_log;
DROP INDEX customer_favorites_brand;
COMMENT ON TABLE customer_favorites IS NULL;
ALTER TABLE customer_favorites DROP COLUMN starred, DROP COLUMN source;
DROP TABLE customer_follows;
