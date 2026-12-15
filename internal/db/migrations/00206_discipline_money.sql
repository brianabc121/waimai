-- +goose Up
-- 员工申请和奖惩第四批下（docs/STAFF_REQUEST_DESIGN.md §8.3、§8.4，记账见
-- docs/BALANCE_CHECK.md 第 2 节 staff_fine、staff_reward、W35–W36）：罚款单 FK-
-- 和奖金。罚款先给说明期、复核后才生效；经理开的罚款和奖金要店主（或有
-- “员工往来”权限的人）确认；生效时记一张凭证进员工往来，撤销记 staff_reverse。
-- 钱怎么交：交现金 / 月结单从工资扣（奖金随工资发）/ 只记录。平台按国家开关
-- “罚款带金额”，写当地规定提示。

ALTER TABLE staff_actions
    ADD COLUMN amount      BIGINT NOT NULL DEFAULT 0 CHECK (amount >= 0 AND amount <= 10000000000),
    ADD COLUMN currency    TEXT NOT NULL DEFAULT '',
    -- 罚款：cash 交现金、payroll 从工资扣、record 只记录；奖金：cash 钱箱现金、payroll 随工资发
    ADD COLUMN how         TEXT NOT NULL DEFAULT '' CHECK (how IN ('', 'cash', 'payroll', 'record')),
    -- 复核减轻前的金额
    ADD COLUMN from_amount BIGINT CHECK (from_amount IS NULL OR from_amount > 0),
    -- 经理开的罚款和奖金：谁确认的
    ADD COLUMN confirmed_by BIGINT REFERENCES users(id),
    ADD COLUMN confirmed_at TIMESTAMPTZ,
    -- 生效时的凭证（staff_fine / staff_reward），撤销时的 staff_reverse
    ADD COLUMN journal_id      BIGINT REFERENCES wallet_journals(id),
    ADD COLUMN reverse_journal BIGINT REFERENCES wallet_journals(id),
    ADD CONSTRAINT staff_actions_level_kind CHECK (
        (kind = 'warning' AND level IN ('note', 'written', 'final')) OR (kind = 'fine' AND level = 'fine')
        OR (kind = 'reward' AND level IN ('praise', 'bonus'))),
    ADD CONSTRAINT staff_actions_no_money CHECK (level NOT IN ('note', 'written', 'final', 'praise') OR (amount = 0 AND how = '')),
    ADD CONSTRAINT staff_actions_bonus CHECK (level <> 'bonus' OR how IN ('', 'cash', 'payroll')),
    ADD CONSTRAINT staff_actions_money_sent CHECK (status = 'draft' OR level NOT IN ('fine', 'bonus')
        OR (how <> '' AND (how = 'record' OR amount > 0) AND currency <> ''));

-- 付奖金、交罚款也走员工往来的付款和收钱，记下是哪一张
ALTER TABLE staff_money_moves ADD COLUMN action_id BIGINT REFERENCES staff_actions(id);
CREATE INDEX staff_money_moves_action ON staff_money_moves (action_id) WHERE action_id IS NOT NULL;

-- 平台按国家：罚款能不能带金额、开罚款时显示的当地规定提示（空=系统默认文字）
CREATE TABLE discipline_countries (
    country_code TEXT PRIMARY KEY CHECK (country_code ~ '^[A-Z]{2}$'),
    fine_money   BOOLEAN NOT NULL DEFAULT true,
    law_note     TEXT NOT NULL DEFAULT '' CHECK (length(law_note) <= 600),
    updated_by   BIGINT REFERENCES users(id),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ---- 余额账本：奖金和罚款（BALANCE_CHECK.md 第 2 节）----
-- 种类名单是“读出现有的再追加”，不写死整张名单：这个迁移比 00220（供应商往来）晚合并，
-- 在已经跑过 00220 的库上补跑时，写死的名单会把供应商的种类丢掉（审查 5b80f72 M3-1；
-- 已经丢了的库由 00264 补回）。
-- +goose StatementBegin
DO $$
DECLARE
    r RECORD;
    have TEXT[];
BEGIN
    FOR r IN SELECT * FROM (VALUES ('wallet_accounts', 'wallet_accounts_kind_check', ARRAY['store_staff_reward', 'store_staff_fine']),
            ('wallet_journals', 'wallet_journals_kind_check', ARRAY['staff_reward', 'staff_fine']))
            v(tbl, con, more) LOOP
        SELECT array_agg(m[1]) INTO have
            FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
            WHERE c.conname = r.con AND c.conrelid = r.tbl::regclass;
        have := ARRAY(SELECT DISTINCT k FROM unnest(have || r.more) k ORDER BY k);
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', r.tbl, r.con);
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (kind IN (%s))', r.tbl, r.con,
            (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
    END LOOP;
END $$;
-- +goose StatementEnd
INSERT INTO wallet_journal_rules (journal_kind, account_kind, legacy) VALUES
    ('staff_reward', 'staff_due', false), ('staff_reward', 'store_staff_reward', false),
    ('staff_fine', 'staff_due', false), ('staff_fine', 'store_staff_fine', false),
    ('staff_reverse', 'store_staff_reward', false), ('staff_reverse', 'store_staff_fine', false);

-- +goose Down
DELETE FROM wallet_journal_rules WHERE journal_kind IN ('staff_reward', 'staff_fine')
    OR (journal_kind = 'staff_reverse' AND account_kind IN ('store_staff_reward', 'store_staff_fine'));
-- +goose StatementBegin
DO $$
DECLARE
    r RECORD;
    have TEXT[];
BEGIN
    FOR r IN SELECT * FROM (VALUES ('wallet_accounts', 'wallet_accounts_kind_check', ARRAY['store_staff_reward', 'store_staff_fine']),
            ('wallet_journals', 'wallet_journals_kind_check', ARRAY['staff_reward', 'staff_fine']))
            v(tbl, con, more) LOOP
        SELECT array_agg(m[1]) INTO have
            FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
            WHERE c.conname = r.con AND c.conrelid = r.tbl::regclass;
        have := ARRAY(SELECT DISTINCT k FROM unnest(have) k WHERE k <> ALL (r.more) ORDER BY k);
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', r.tbl, r.con);
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (kind IN (%s))', r.tbl, r.con,
            (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
    END LOOP;
END $$;
-- +goose StatementEnd
DROP TABLE discipline_countries;
DROP INDEX staff_money_moves_action;
ALTER TABLE staff_money_moves DROP COLUMN action_id;
ALTER TABLE staff_actions DROP CONSTRAINT staff_actions_money_sent, DROP CONSTRAINT staff_actions_bonus,
    DROP CONSTRAINT staff_actions_no_money, DROP CONSTRAINT staff_actions_level_kind,
    DROP COLUMN reverse_journal, DROP COLUMN journal_id, DROP COLUMN confirmed_at, DROP COLUMN confirmed_by,
    DROP COLUMN from_amount, DROP COLUMN how, DROP COLUMN currency, DROP COLUMN amount;
