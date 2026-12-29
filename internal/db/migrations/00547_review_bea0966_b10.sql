-- +goose Up

-- 代码审查 R13（docs/reviews/R13-bea0966.md）第 10 批：订单、库存、其他页面和后台。

-- 做不出小图的图片：过一阵再试，一次比一次久。原来一批一直失败的每轮都排在前面，
-- 后面的图片轮不到（B38…B36-9）。
CREATE TABLE image_small_failures (
    token    TEXT PRIMARY KEY,
    attempts INT NOT NULL DEFAULT 1,
    next_at  TIMESTAMPTZ NOT NULL
);

-- 对象存储没配好的那段时间，存在里面的图片被记成“没有小图”，配好以后也不补
-- （B38…B36-2）：删掉这些记录，后台重新做。
DELETE FROM image_smalls WHERE length(token) = 32 AND object IS NULL;

-- 从房屋频道来开中介店的，来源记“房屋”，原来都记成“其他”（F02+F03+F04-10）。
ALTER TABLE merchants DROP CONSTRAINT merchants_signup_from_check,
    ADD CONSTRAINT merchants_signup_from_check CHECK (signup_from IN ('', 'site', 'login', 'me', 'jobs', 'homes', 'other'));

-- 个人推广的点击表补上商家那张表有的两个索引（M3-12）：忘掉谁点过、退回点击的账本检查。
CREATE INDEX tgc_clicks_to_forget ON tgc_clicks (created_at) WHERE forgot_at IS NULL;
CREATE INDEX tgc_clicks_back_journal ON tgc_clicks (back_journal_id) WHERE back_journal_id IS NOT NULL;

-- 黄页条目的帖子只属于这个条目（posts.yp_id）：真正删条目时一起删。原来是把 yp_id 清空，
-- 平台的帖子不许没有条目（posts_platform_yp），这样的条目删不掉（M3-18）。
ALTER TABLE posts DROP CONSTRAINT posts_yp_id_fkey,
    ADD CONSTRAINT posts_yp_id_fkey FOREIGN KEY (yp_id) REFERENCES yp_entries(id) ON DELETE CASCADE;

-- +goose Down
ALTER TABLE posts DROP CONSTRAINT posts_yp_id_fkey,
    ADD CONSTRAINT posts_yp_id_fkey FOREIGN KEY (yp_id) REFERENCES yp_entries(id) ON DELETE SET NULL;
DROP INDEX tgc_clicks_back_journal;
DROP INDEX tgc_clicks_to_forget;
UPDATE merchants SET signup_from = 'other' WHERE signup_from = 'homes';
ALTER TABLE merchants DROP CONSTRAINT merchants_signup_from_check,
    ADD CONSTRAINT merchants_signup_from_check CHECK (signup_from IN ('', 'site', 'login', 'me', 'jobs', 'other'));
DROP TABLE image_small_failures;
