-- 代码审查 R14 第 6 批（docs/reviews/R14-1184f67.md 第 7.6 节）
-- +goose Up
-- 新币种补五年历史失败过几次：失败少的先来，一个一直取不到的不挡住后面的（B52b-7）
ALTER TABLE fx_currencies ADD COLUMN history_tries INT NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE fx_currencies DROP COLUMN history_tries;
