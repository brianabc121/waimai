-- 代码审查 R14 第 7 批（docs/reviews/R14-1184f67.md 第 7.7 节）
-- +goose Up
-- 没通过的报名是到时间自动没通过的，还是发起人拒绝的：活动的群后来恢复时，按这个写怎么离开的（B46-3）
ALTER TABLE meetup_people ADD COLUMN by_clock BOOLEAN NOT NULL DEFAULT false;
-- 打不上标签的动态排到别的后面再试，不挡住后面的（B55b-4）
ALTER TABLE posts ADD COLUMN tag_failed_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE posts DROP COLUMN tag_failed_at;
ALTER TABLE meetup_people DROP COLUMN by_clock;
