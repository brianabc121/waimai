-- +goose Up
-- 商家端普通版和进阶功能第三批①（docs/MERCHANT_FEATURES_DESIGN.md 第 8 节、GJ9、第 21.9 节）：
-- 系统建议。每家店每天最多算一次（店主进后台时），一次一条，只建议不自动打开；
-- “不用了”这一项 30 天不再提。branch_feature_tips 是今天算出来的那一条，
-- branch_feature_tip_log 记建议过、点“看看”、点“不用了”，平台看用得怎么样也读它。
CREATE TABLE branch_feature_tips (
    branch_id bigint PRIMARY KEY REFERENCES branches(id) ON DELETE CASCADE,
    -- day: the store's day it was worked out for (its own time zone)
    day date NOT NULL,
    -- feature: what is suggested; NULL when nothing is, or after 不用了
    feature text CHECK (feature ~ '^[a-z_]{2,20}$'),
    -- why: which of its reasons it says (deliveries: 每天约 42 张外卖单; riders:
    -- 一天 5 个骑手出门), nums the numbers of that reason
    why text NOT NULL DEFAULT '' CHECK (why ~ '^[a-z_0-9]{0,20}$'),
    nums int[] NOT NULL DEFAULT '{}',
    -- page_seen: told once on its page besides 进阶功能 (全部订单、员工、商品)
    page_seen boolean NOT NULL DEFAULT false,
    worked_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE branch_feature_tip_log (
    id bigserial PRIMARY KEY,
    branch_id bigint NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    feature text NOT NULL,
    act text NOT NULL CHECK (act IN ('tip', 'look', 'no')),
    by_user bigint REFERENCES users(id) ON DELETE SET NULL,
    at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX branch_feature_tip_log_branch ON branch_feature_tip_log (branch_id, feature, at DESC);
CREATE INDEX branch_feature_tip_log_at ON branch_feature_tip_log (at);

-- +goose Down
DROP TABLE branch_feature_tip_log;
DROP TABLE branch_feature_tips;
