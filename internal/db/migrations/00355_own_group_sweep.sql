-- +goose Up
-- 顾客自己建群 第一批下（二）(docs/USER_GROUP_DESIGN.md ZQ28, 14.5)：一个国家关闭自建群的
-- 那一刻要记下来，已有的群从那时起只读 30 天再解散。粉丝群的开关和它共用一行，
-- updated_at 两边都会动，不能拿来算。
ALTER TABLE group_countries ADD COLUMN own_closed_at TIMESTAMPTZ;
UPDATE group_countries SET own_closed_at = updated_at WHERE own_mode = 'closed';

-- +goose Down
ALTER TABLE group_countries DROP COLUMN own_closed_at;
