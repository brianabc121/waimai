-- +goose Up
-- 员工申请和奖惩第四批下②（docs/STAFF_REQUEST_DESIGN.md §8.2、§8.4、§8.5）：
-- 奖惩页顶上的“建议”（本月迟到几次建议警告；顾客点名五星、上个月清单全准时、
-- 上个月全勤建议表扬），经理点了才开，不会自动发；光荣榜（店里打开、员工自己
-- 同意才上，只显示表扬不显示金额）。员工档案只读现有的表，不加表。不动钱。

ALTER TABLE staff_actions
    -- 从哪条建议开的（late:12:2026-12、review:12:345、checklist:12:2026-11、
    -- attendance:12:2026-11），开过的建议不再出现
    ADD COLUMN hint   TEXT NOT NULL DEFAULT '' CHECK (length(hint) <= 60),
    -- 员工同意上光荣榜（只有表扬和奖金）
    ADD COLUMN public BOOLEAN NOT NULL DEFAULT false,
    ADD CONSTRAINT staff_actions_public_reward CHECK (NOT public OR kind = 'reward');
CREATE INDEX staff_actions_hint ON staff_actions (branch_id, hint) WHERE hint <> '';

ALTER TABLE discipline_settings
    -- 一个月迟到几次出建议（0 = 不提示）
    ADD COLUMN late_hint   INT NOT NULL DEFAULT 3 CHECK (late_hint BETWEEN 0 AND 31),
    -- 光荣榜，默认关
    ADD COLUMN honor_board BOOLEAN NOT NULL DEFAULT false;

-- 经理点了“不用了”的建议
CREATE TABLE discipline_hint_drops (
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    key        TEXT NOT NULL CHECK (length(key) BETWEEN 1 AND 60),
    dropped_by BIGINT NOT NULL REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, key)
);

-- +goose Down
DROP TABLE discipline_hint_drops;
ALTER TABLE discipline_settings DROP COLUMN late_hint, DROP COLUMN honor_board;
DROP INDEX staff_actions_hint;
ALTER TABLE staff_actions DROP CONSTRAINT staff_actions_public_reward, DROP COLUMN hint, DROP COLUMN public;
