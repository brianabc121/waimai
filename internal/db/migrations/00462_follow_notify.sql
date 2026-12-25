-- +goose Up
-- 关注 第二批下① (docs/FOLLOW_DESIGN.md §12): new followers told in one
-- notice, two who follow each other told once, the new posts of "特别关注"
-- pushed. No one's money is here.

-- when a follow was marked "特别关注" (what its account wrote before is not
-- news), and when one of its posts was last pushed (GS62: one an account a day)
ALTER TABLE customer_follows ADD COLUMN starred_at TIMESTAMPTZ, ADD COLUMN pushed_at TIMESTAMPTZ;
ALTER TABLE customer_favorites ADD COLUMN starred_at TIMESTAMPTZ, ADD COLUMN pushed_at TIMESTAMPTZ;
UPDATE customer_follows SET starred_at = now() WHERE starred;
UPDATE customer_favorites SET starred_at = now() WHERE starred;
-- the follows from before there were notices are not told of now
UPDATE customer_follows SET told_at = created_at WHERE told_at IS NULL;
CREATE INDEX customer_follows_untold ON customer_follows (target_id) WHERE told_at IS NULL;
CREATE INDEX customer_follows_starred ON customer_follows (target_id) WHERE starred;
CREATE INDEX customer_favorites_starred ON customer_favorites (brand_id) WHERE starred;

-- the two switches of "消息设置" (GS65): new followers pushed (off unless
-- switched on, GS60), the new posts of "特别关注" pushed
ALTER TABLE customers ADD COLUMN fans_push BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN star_push BOOLEAN NOT NULL DEFAULT true;
-- when new followers were last pushed: once a day (GS60)
ALTER TABLE community_profiles ADD COLUMN fans_pushed_at TIMESTAMPTZ;

-- two who were told they follow each other: once, whatever they do after (GS64)
CREATE TABLE follow_mutuals (
    low_id  BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    high_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (low_id, high_id),
    CHECK (low_id < high_id)
);
CREATE INDEX follow_mutuals_high ON follow_mutuals (high_id);

-- +goose Down
DROP TABLE follow_mutuals;
ALTER TABLE community_profiles DROP COLUMN fans_pushed_at;
ALTER TABLE customers DROP COLUMN fans_push, DROP COLUMN star_push;
DROP INDEX customer_favorites_starred;
DROP INDEX customer_follows_starred;
DROP INDEX customer_follows_untold;
ALTER TABLE customer_favorites DROP COLUMN starred_at, DROP COLUMN pushed_at;
ALTER TABLE customer_follows DROP COLUMN starred_at, DROP COLUMN pushed_at;
