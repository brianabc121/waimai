-- +goose Up
-- 广场推荐第二批下①（docs/PLAZA_RECO_DESIGN.md 第 11 节）：每天最多一条汇总通知
-- （RC74）。哪一天说过了记在这里：一天只说一次，几个后台进程同时跑也只有一个说。
CREATE TABLE post_digest_days (
    day        DATE PRIMARY KEY,
    told       INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE post_digest_days;
