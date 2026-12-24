-- +goose Up
-- 拼单发到广场 (docs/MERCHANT_GROUP_ORDER_DESIGN.md §21, GC1–GC12; batch 6):
-- a post carries a 商家拼单 (run_id) or a 顾客拼单 (gorder_id) as its card;
-- a post is of one of them, of a meetup (meetup_id, 00380) or a meetup's
-- photos (shot_of, 00381), at most.
-- The plaza's topic "拼单" lists the posts whose group order still takes
-- people; one writer posts one group order once (GC5); a store's posts of
-- runs have their own room in the plaza's day (GC2).
ALTER TABLE posts ADD COLUMN run_id BIGINT REFERENCES group_runs(id) ON DELETE SET NULL,
    ADD COLUMN gorder_id BIGINT REFERENCES group_carts(id) ON DELETE SET NULL,
    ADD CONSTRAINT posts_one_group_order CHECK (num_nonnulls(run_id, gorder_id, meetup_id, shot_of) <= 1);
CREATE INDEX posts_run ON posts (run_id) WHERE run_id IS NOT NULL;
CREATE INDEX posts_gorder ON posts (gorder_id) WHERE gorder_id IS NOT NULL;

-- +goose Down
DROP INDEX posts_gorder;
DROP INDEX posts_run;
ALTER TABLE posts DROP CONSTRAINT posts_one_group_order, DROP COLUMN gorder_id, DROP COLUMN run_id;
