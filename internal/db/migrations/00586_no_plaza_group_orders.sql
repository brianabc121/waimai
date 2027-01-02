-- +goose Up
-- 广场不再有拼单（brian 2027-01-02，推翻 docs/MERCHANT_GROUP_ORDER_DESIGN.md
-- 第 21 节，见 21.2 节）：商家拼单、顾客拼单都不能再发到广场，广场没有“拼单”
-- 这一栏。以前发的拼单帖收起来（和作者自己删一样，过 90 天清掉），帖子上指着
-- 拼单的两列去掉。拼单本身和它的单不动。
UPDATE moderation_cases c SET status = 'closed', closed_at = now(), note = '拼单不再发到广场'
    FROM posts p WHERE c.target_kind = 'post' AND c.target_id = p.id AND c.status = 'open'
        AND (p.run_id IS NOT NULL OR p.gorder_id IS NOT NULL) AND p.status NOT IN ('deleted', 'removed');
UPDATE posts SET status = 'deleted', gone_at = now(), pinned_at = NULL
    WHERE (run_id IS NOT NULL OR gorder_id IS NOT NULL) AND status NOT IN ('deleted', 'removed');
ALTER TABLE posts DROP CONSTRAINT posts_one_group_order;
ALTER TABLE posts DROP COLUMN run_id, DROP COLUMN gorder_id,
    ADD CONSTRAINT posts_one_thing CHECK (num_nonnulls(meetup_id, shot_of, yp_id) <= 1);

-- +goose Down
ALTER TABLE posts DROP CONSTRAINT posts_one_thing,
    ADD COLUMN run_id BIGINT REFERENCES group_runs(id) ON DELETE SET NULL,
    ADD COLUMN gorder_id BIGINT REFERENCES group_carts(id) ON DELETE SET NULL;
ALTER TABLE posts ADD CONSTRAINT posts_one_group_order CHECK (num_nonnulls(run_id, gorder_id, meetup_id, shot_of, yp_id) <= 1);
CREATE INDEX posts_run ON posts (run_id) WHERE run_id IS NOT NULL;
CREATE INDEX posts_gorder ON posts (gorder_id) WHERE gorder_id IS NOT NULL;
