-- +goose Up
-- 员工申请第三批上：借钱、报销、付款收钱、员工往来账（docs/STAFF_REQUEST_DESIGN.md
-- 第 7 节、第 16 节；docs/BALANCE_CHECK.md 第 2 节 staff_ 账户和凭证，W28–W32；
-- docs/PRICING_CHECK.md 钱箱“付给员工”“员工交回”）。

-- ---- 申请：借钱（JK-）、报销（BX-），金额 ----
ALTER TABLE staff_requests DROP CONSTRAINT staff_requests_kind_check,
    ADD CONSTRAINT staff_requests_kind_check CHECK (kind IN ('leave', 'punch', 'other', 'swap', 'overtime', 'advance', 'expense'));
-- 借多少、批了多少（报销：批准的收据合计），门店币种的分
ALTER TABLE staff_requests ADD COLUMN amount BIGINT NOT NULL DEFAULT 0 CHECK (amount >= 0),
    ADD COLUMN currency TEXT NOT NULL DEFAULT '';

-- 钱的设置：报销超过多少经理批了还要店主批（NULL：不设）；每人最多同时欠多少（NULL：不限）
ALTER TABLE request_settings ADD COLUMN owner_over BIGINT CHECK (owner_over > 0),
    ADD COLUMN advance_cap BIGINT CHECK (advance_cap > 0);

-- 报销的收据：一张报销单几张，每张照片、金额、日期、商家、分类；批的人逐张批或驳回
CREATE TABLE staff_receipts (
    id          BIGSERIAL PRIMARY KEY,
    request_id  BIGINT NOT NULL REFERENCES staff_requests(id) ON DELETE CASCADE,
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    sort        INT NOT NULL DEFAULT 0,
    -- 照片（必须；先记金额再传照片，没传齐不能批）和指纹（差几位以内算同一张）
    image       BYTEA,
    object      TEXT,
    photo_hash  BIGINT,
    amount      BIGINT NOT NULL CHECK (amount > 0),
    day         DATE NOT NULL,
    vendor      TEXT NOT NULL DEFAULT '' CHECK (length(vendor) <= 60),
    category    TEXT NOT NULL CHECK (category IN ('food', 'supplies', 'transport', 'repair', 'other')),
    -- 批的人：通过 / 驳回（NULL：还没批）和原因
    ok          BOOLEAN,
    note        TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX staff_receipts_request ON staff_receipts (request_id, sort, id);
CREATE INDEX staff_receipts_same ON staff_receipts (branch_id, day, amount);

-- 员工的钱进出：借钱付给他、付给他（报销款）、他交回；钱箱现金 / 转账 / 店主自己付。
-- 每一笔一张凭证（staff_advance / staff_pay / staff_receive）；钱箱现金的进对账和交班点钞。
CREATE TABLE staff_money_moves (
    id            BIGSERIAL PRIMARY KEY,
    branch_id     BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    user_id       BIGINT NOT NULL REFERENCES users(id),
    request_id    BIGINT REFERENCES staff_requests(id),
    kind          TEXT NOT NULL CHECK (kind IN ('advance', 'pay', 'receive')),
    amount        BIGINT NOT NULL CHECK (amount > 0),
    currency      TEXT NOT NULL,
    way           TEXT NOT NULL CHECK (way IN ('cash', 'bank', 'owner')),
    -- 转账的参考号
    ref           TEXT NOT NULL DEFAULT '' CHECK (length(ref) <= 60),
    note          TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    by_user       BIGINT NOT NULL REFERENCES users(id),
    -- 按钮带的 Idempotency-Key（同一个键只记一次）
    idem_key      TEXT NOT NULL UNIQUE,
    journal_id    BIGINT NOT NULL REFERENCES wallet_journals(id),
    -- 员工点“我收到了”/“没收到”（付给他的才有）
    received_at   TIMESTAMPTZ,
    disputed_at   TIMESTAMPTZ,
    -- 没收到，付款的人撤销了这笔（凭证 staff_reverse 冲回；钱箱现金在撤销那一刻回到钱箱）
    cancelled_at  TIMESTAMPTZ,
    cancel_journal BIGINT REFERENCES wallet_journals(id),
    cancelled_by  BIGINT REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT staff_money_moves_cancel CHECK ((cancelled_at IS NULL) = (cancel_journal IS NULL)),
    CONSTRAINT staff_money_moves_answer CHECK (received_at IS NULL OR disputed_at IS NULL),
    CONSTRAINT staff_money_moves_to_them CHECK (kind <> 'receive' OR (received_at IS NULL AND disputed_at IS NULL))
);
CREATE INDEX staff_money_moves_user ON staff_money_moves (branch_id, user_id, created_at);
CREATE INDEX staff_money_moves_day ON staff_money_moves (branch_id, created_at) WHERE way = 'cash';
CREATE INDEX staff_money_moves_request ON staff_money_moves (request_id) WHERE request_id IS NOT NULL;

-- 报销批准的那张凭证（staff_expense）
ALTER TABLE staff_requests ADD COLUMN journal_id BIGINT REFERENCES wallet_journals(id);

-- ---- 余额账本：员工往来（BALANCE_CHECK.md 第 2 节）----
-- staff_due 属于员工 × 门店 × 币种：正 = 店里欠员工，负 = 员工欠店里
ALTER TABLE wallet_accounts ADD COLUMN staff_user_id BIGINT REFERENCES users(id);
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_kind_check,
    ADD CONSTRAINT wallet_accounts_kind_check CHECK (kind IN ('store_credit', 'store_refund', 'store_sales',
        'stored_principal', 'stored_bonus', 'store_topup', 'store_bonus', 'store_stored_sales',
        'store_cashout', 'store_clawback', 'store_bonus_void',
        'platform_balance', 'platform_bonus', 'platform_issued',
        'pack_principal', 'store_pack_in', 'store_pack_sales', 'store_pack_discount', 'store_pack_cashout', 'store_pack_clawback',
        'store_pack_forfeit', 'store_claim',
        'staff_due', 'store_staff_cash', 'store_staff_bank', 'store_staff_cost'));
ALTER TABLE wallet_accounts ADD CONSTRAINT wallet_accounts_staff CHECK ((kind = 'staff_due') = (staff_user_id IS NOT NULL));
DROP INDEX wallet_accounts_key;
CREATE UNIQUE INDEX wallet_accounts_key ON wallet_accounts (kind, COALESCE(branch_id, 0), COALESCE(customer_id, 0),
    COALESCE(staff_user_id, 0), currency);

-- an account keeps its owner: the staff member too
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_balance_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.balance <> OLD.balance OR NEW.posting_seq <> OLD.posting_seq OR NEW.last_hash IS DISTINCT FROM OLD.last_hash)
        AND pg_trigger_depth() < 2 THEN
        RAISE EXCEPTION 'a wallet balance only changes by a posting';
    END IF;
    IF NEW.kind <> OLD.kind OR NEW.branch_id IS DISTINCT FROM OLD.branch_id OR NEW.currency <> OLD.currency
        OR NEW.customer_id IS DISTINCT FROM OLD.customer_id OR NEW.staff_user_id IS DISTINCT FROM OLD.staff_user_id THEN
        RAISE EXCEPTION 'a wallet account keeps its owner and currency';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

ALTER TABLE wallet_journals DROP CONSTRAINT wallet_journals_kind_check,
    ADD CONSTRAINT wallet_journals_kind_check CHECK (kind IN ('refund', 'spend', 'return', 'revoke',
        'topup', 'topup_revoke', 'stored_spend', 'stored_return', 'stored_refund', 'stored_cashout',
        'reclass', 'platform_adjust', 'pack_buy', 'pack_use', 'pack_return', 'pack_cashout',
        'pack_forfeit', 'pack_unforfeit', 'claim_credit', 'claim_revoke',
        'staff_advance', 'staff_expense', 'staff_pay', 'staff_receive', 'staff_reverse'));

INSERT INTO wallet_journal_rules (journal_kind, account_kind, legacy) VALUES
    ('staff_advance', 'staff_due', false), ('staff_advance', 'store_staff_cash', false), ('staff_advance', 'store_staff_bank', false),
    ('staff_expense', 'staff_due', false), ('staff_expense', 'store_staff_cost', false),
    ('staff_pay', 'staff_due', false), ('staff_pay', 'store_staff_cash', false), ('staff_pay', 'store_staff_bank', false),
    ('staff_receive', 'staff_due', false), ('staff_receive', 'store_staff_cash', false), ('staff_receive', 'store_staff_bank', false),
    ('staff_reverse', 'staff_due', false), ('staff_reverse', 'store_staff_cash', false), ('staff_reverse', 'store_staff_bank', false),
    ('staff_reverse', 'store_staff_cost', false);

-- +goose Down
DELETE FROM wallet_journal_rules WHERE journal_kind IN ('staff_advance', 'staff_expense', 'staff_pay', 'staff_receive', 'staff_reverse');
ALTER TABLE staff_requests DROP COLUMN journal_id;
DROP TABLE staff_money_moves;
DROP TABLE staff_receipts;
ALTER TABLE wallet_journals DROP CONSTRAINT wallet_journals_kind_check,
    ADD CONSTRAINT wallet_journals_kind_check CHECK (kind IN ('refund', 'spend', 'return', 'revoke',
        'topup', 'topup_revoke', 'stored_spend', 'stored_return', 'stored_refund', 'stored_cashout',
        'reclass', 'platform_adjust', 'pack_buy', 'pack_use', 'pack_return', 'pack_cashout',
        'pack_forfeit', 'pack_unforfeit', 'claim_credit', 'claim_revoke'));
DROP INDEX wallet_accounts_key;
CREATE UNIQUE INDEX wallet_accounts_key ON wallet_accounts (kind, COALESCE(branch_id, 0), COALESCE(customer_id, 0), currency);
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_staff;
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_kind_check,
    ADD CONSTRAINT wallet_accounts_kind_check CHECK (kind IN ('store_credit', 'store_refund', 'store_sales',
        'stored_principal', 'stored_bonus', 'store_topup', 'store_bonus', 'store_stored_sales',
        'store_cashout', 'store_clawback', 'store_bonus_void',
        'platform_balance', 'platform_bonus', 'platform_issued',
        'pack_principal', 'store_pack_in', 'store_pack_sales', 'store_pack_discount', 'store_pack_cashout', 'store_pack_clawback',
        'store_pack_forfeit', 'store_claim'));
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION wallet_balance_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.balance <> OLD.balance OR NEW.posting_seq <> OLD.posting_seq OR NEW.last_hash IS DISTINCT FROM OLD.last_hash)
        AND pg_trigger_depth() < 2 THEN
        RAISE EXCEPTION 'a wallet balance only changes by a posting';
    END IF;
    IF NEW.kind <> OLD.kind OR NEW.branch_id IS DISTINCT FROM OLD.branch_id OR NEW.currency <> OLD.currency
        OR NEW.customer_id IS DISTINCT FROM OLD.customer_id THEN
        RAISE EXCEPTION 'a wallet account keeps its owner and currency';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
ALTER TABLE wallet_accounts DROP COLUMN staff_user_id;
ALTER TABLE request_settings DROP COLUMN advance_cap, DROP COLUMN owner_over;
ALTER TABLE staff_requests DROP COLUMN currency, DROP COLUMN amount;
DELETE FROM staff_request_steps WHERE request_id IN (SELECT id FROM staff_requests WHERE kind IN ('advance', 'expense'));
DELETE FROM staff_requests WHERE kind IN ('advance', 'expense');
ALTER TABLE staff_requests DROP CONSTRAINT staff_requests_kind_check,
    ADD CONSTRAINT staff_requests_kind_check CHECK (kind IN ('leave', 'punch', 'other', 'swap', 'overtime'));
