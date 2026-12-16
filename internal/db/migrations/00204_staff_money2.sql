-- +goose Up
-- 员工申请第三批下：采购、付给供应商、月结单、离职结清、到期提醒
-- （docs/STAFF_REQUEST_DESIGN.md 第 7.3、7.6、7.7 节、第 16 节；docs/BALANCE_CHECK.md
-- 第 2 节 staff_payroll、W28–W34；docs/PRICING_CHECK.md P7 付给供应商）。

-- ---- 申请：采购（CG-）、离职（LZ-）----
ALTER TABLE staff_requests DROP CONSTRAINT staff_requests_kind_check,
    ADD CONSTRAINT staff_requests_kind_check CHECK (kind IN ('leave', 'punch', 'other', 'swap', 'overtime', 'advance', 'expense',
        'purchase', 'resign'));
-- 采购：批准以后买（settle 空）→ 交了收据超预算等批的人看（check）→ 结清（done）；spent 是实际花的
-- （收据合计，批的人看过的是通过的那些）。离职：到了那天停用（done_at），unsettled 是那时的往来余额。
-- money_reminded_at：借钱快到还款日、报销和采购批了 3 天没付，各提醒一次。
ALTER TABLE staff_requests ADD COLUMN spent BIGINT CHECK (spent >= 0),
    ADD COLUMN settle TEXT CHECK (settle IN ('check', 'done')),
    ADD COLUMN done_at TIMESTAMPTZ,
    ADD COLUMN unsettled BIGINT,
    ADD COLUMN money_reminded_at TIMESTAMPTZ,
    ADD CONSTRAINT staff_requests_settle CHECK (settle IS NULL OR kind = 'purchase'),
    ADD CONSTRAINT staff_requests_done CHECK (kind <> 'purchase' OR (settle IS NOT DISTINCT FROM 'done') = (done_at IS NOT NULL)),
    ADD CONSTRAINT staff_requests_unsettled CHECK (unsettled IS NULL OR (kind = 'resign' AND done_at IS NOT NULL));
CREATE INDEX staff_requests_resign ON staff_requests (branch_id, user_id) WHERE kind = 'resign' AND status = 'approved';

-- 采购交了收据或说到货了（settle），结清了（settled）；离职那天停用了（left）
ALTER TABLE staff_request_steps DROP CONSTRAINT staff_request_steps_action_check;
ALTER TABLE staff_request_steps ADD CONSTRAINT staff_request_steps_action_check
    CHECK (action IN ('submit', 'resubmit', 'filed', 'approve', 'reject', 'return', 'forward', 'comment', 'withdraw',
        'revoke_ask', 'revoke', 'revoke_no', 'file', 'peer_yes', 'peer_no', 'auto', 'expire', 'taken', 'settle', 'settled', 'left'));

-- 采购实际花的超过预算百分之几要批的人再看一眼（默认 10）
ALTER TABLE request_settings ADD COLUMN purchase_over INT NOT NULL DEFAULT 10 CHECK (purchase_over BETWEEN 0 AND 100);

-- 付给员工的钱 3 天没点“收到了”，提醒一次
ALTER TABLE staff_money_moves ADD COLUMN reminded_at TIMESTAMPTZ;

-- 店里直接付给供应商（采购“店里直接付”）：不经过员工，不进余额账本；钱箱现金的进对账和交班点钞
CREATE TABLE staff_supplier_pays (
    id            BIGSERIAL PRIMARY KEY,
    branch_id     BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    request_id    BIGINT NOT NULL REFERENCES staff_requests(id),
    amount        BIGINT NOT NULL CHECK (amount > 0),
    currency      TEXT NOT NULL,
    way           TEXT NOT NULL CHECK (way IN ('cash', 'bank', 'owner')),
    vendor        TEXT NOT NULL DEFAULT '' CHECK (length(vendor) <= 60),
    ref           TEXT NOT NULL DEFAULT '' CHECK (length(ref) <= 60),
    note          TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    by_user       BIGINT NOT NULL REFERENCES users(id),
    idem_key      TEXT NOT NULL UNIQUE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- 记错了撤销：钱箱现金在撤销那一刻回到钱箱
    cancelled_at  TIMESTAMPTZ,
    cancelled_by  BIGINT REFERENCES users(id),
    CONSTRAINT staff_supplier_pays_cancel CHECK ((cancelled_at IS NULL) = (cancelled_by IS NULL))
);
CREATE INDEX staff_supplier_pays_request ON staff_supplier_pays (request_id);
CREATE INDEX staff_supplier_pays_day ON staff_supplier_pays (branch_id, created_at) WHERE way = 'cash';

-- 月结单“已结”：店主线下发完工资，逐人记从工资扣了多少（deduct）或随工资发了多少（with_pay），
-- 一张 staff_payroll 凭证；撤销记 staff_reverse。同一个月同一人只有一条没撤销的。
CREATE TABLE staff_payroll_lines (
    id           BIGSERIAL PRIMARY KEY,
    branch_id    BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    month        DATE NOT NULL CHECK (extract(day FROM month) = 1),
    user_id      BIGINT NOT NULL REFERENCES users(id),
    currency     TEXT NOT NULL,
    deduct       BIGINT NOT NULL DEFAULT 0 CHECK (deduct >= 0),
    with_pay     BIGINT NOT NULL DEFAULT 0 CHECK (with_pay >= 0),
    CONSTRAINT staff_payroll_lines_one CHECK (deduct = 0 OR with_pay = 0),
    note         TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    journal_id   BIGINT REFERENCES wallet_journals(id),
    CONSTRAINT staff_payroll_lines_journal CHECK ((journal_id IS NULL) = (deduct = 0 AND with_pay = 0)),
    by_user      BIGINT NOT NULL REFERENCES users(id),
    idem_key     TEXT NOT NULL UNIQUE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    undone_at    TIMESTAMPTZ,
    undo_journal BIGINT REFERENCES wallet_journals(id),
    undone_by    BIGINT REFERENCES users(id),
    CONSTRAINT staff_payroll_lines_undo CHECK ((undone_at IS NULL) = (undone_by IS NULL)
        AND (undo_journal IS NULL OR undone_at IS NOT NULL) AND (undone_at IS NULL OR (undo_journal IS NULL) = (journal_id IS NULL)))
);
CREATE UNIQUE INDEX staff_payroll_lines_one_month ON staff_payroll_lines (branch_id, month, user_id) WHERE undone_at IS NULL;

-- ---- 余额账本：工资里结的（BALANCE_CHECK.md 第 2 节）----
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_kind_check,
    ADD CONSTRAINT wallet_accounts_kind_check CHECK (kind IN ('store_credit', 'store_refund', 'store_sales',
        'stored_principal', 'stored_bonus', 'store_topup', 'store_bonus', 'store_stored_sales',
        'store_cashout', 'store_clawback', 'store_bonus_void',
        'platform_balance', 'platform_bonus', 'platform_issued',
        'pack_principal', 'store_pack_in', 'store_pack_sales', 'store_pack_discount', 'store_pack_cashout', 'store_pack_clawback',
        'store_pack_forfeit', 'store_claim',
        'staff_due', 'store_staff_cash', 'store_staff_bank', 'store_staff_cost', 'store_staff_payroll'));
ALTER TABLE wallet_journals DROP CONSTRAINT wallet_journals_kind_check,
    ADD CONSTRAINT wallet_journals_kind_check CHECK (kind IN ('refund', 'spend', 'return', 'revoke',
        'topup', 'topup_revoke', 'stored_spend', 'stored_return', 'stored_refund', 'stored_cashout',
        'reclass', 'platform_adjust', 'pack_buy', 'pack_use', 'pack_return', 'pack_cashout',
        'pack_forfeit', 'pack_unforfeit', 'claim_credit', 'claim_revoke',
        'staff_advance', 'staff_expense', 'staff_pay', 'staff_receive', 'staff_reverse', 'staff_payroll'));
INSERT INTO wallet_journal_rules (journal_kind, account_kind, legacy) VALUES
    ('staff_payroll', 'staff_due', false), ('staff_payroll', 'store_staff_payroll', false),
    ('staff_reverse', 'store_staff_payroll', false);

-- +goose Down
-- The money of a purchase or a leaving is in the staff money moves and the
-- books, which only move forward: once there is any, this cannot be undone
-- (review 5b80f72 M3-7).
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM staff_money_moves m JOIN staff_requests r ON r.id = m.request_id WHERE r.kind IN ('purchase', 'resign'))
        OR EXISTS (SELECT 1 FROM wallet_journals WHERE kind = 'staff_payroll') THEN
        RAISE EXCEPTION '00204 cannot be undone: purchases or pay were paid; restore the backup taken before upgrading';
    END IF;
END $$;
-- +goose StatementEnd
DELETE FROM wallet_journal_rules WHERE journal_kind = 'staff_payroll'
    OR (journal_kind = 'staff_reverse' AND account_kind = 'store_staff_payroll');
DROP TABLE staff_payroll_lines;
DROP TABLE staff_supplier_pays;
ALTER TABLE wallet_journals DROP CONSTRAINT wallet_journals_kind_check,
    ADD CONSTRAINT wallet_journals_kind_check CHECK (kind IN ('refund', 'spend', 'return', 'revoke',
        'topup', 'topup_revoke', 'stored_spend', 'stored_return', 'stored_refund', 'stored_cashout',
        'reclass', 'platform_adjust', 'pack_buy', 'pack_use', 'pack_return', 'pack_cashout',
        'pack_forfeit', 'pack_unforfeit', 'claim_credit', 'claim_revoke',
        'staff_advance', 'staff_expense', 'staff_pay', 'staff_receive', 'staff_reverse'));
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_kind_check,
    ADD CONSTRAINT wallet_accounts_kind_check CHECK (kind IN ('store_credit', 'store_refund', 'store_sales',
        'stored_principal', 'stored_bonus', 'store_topup', 'store_bonus', 'store_stored_sales',
        'store_cashout', 'store_clawback', 'store_bonus_void',
        'platform_balance', 'platform_bonus', 'platform_issued',
        'pack_principal', 'store_pack_in', 'store_pack_sales', 'store_pack_discount', 'store_pack_cashout', 'store_pack_clawback',
        'store_pack_forfeit', 'store_claim',
        'staff_due', 'store_staff_cash', 'store_staff_bank', 'store_staff_cost'));
ALTER TABLE staff_money_moves DROP COLUMN reminded_at;
ALTER TABLE request_settings DROP COLUMN purchase_over;
DROP INDEX staff_requests_resign;
DELETE FROM staff_request_steps WHERE action IN ('settle', 'settled', 'left');
ALTER TABLE staff_request_steps DROP CONSTRAINT staff_request_steps_action_check;
ALTER TABLE staff_request_steps ADD CONSTRAINT staff_request_steps_action_check
    CHECK (action IN ('submit', 'resubmit', 'filed', 'approve', 'reject', 'return', 'forward', 'comment', 'withdraw',
        'revoke_ask', 'revoke', 'revoke_no', 'file', 'peer_yes', 'peer_no', 'auto', 'expire', 'taken'));
ALTER TABLE staff_requests DROP CONSTRAINT staff_requests_unsettled, DROP CONSTRAINT staff_requests_done,
    DROP CONSTRAINT staff_requests_settle, DROP COLUMN money_reminded_at, DROP COLUMN unsettled, DROP COLUMN done_at,
    DROP COLUMN settle, DROP COLUMN spent;
DELETE FROM staff_receipts WHERE request_id IN (SELECT id FROM staff_requests WHERE kind IN ('purchase', 'resign'));
DELETE FROM staff_request_steps WHERE request_id IN (SELECT id FROM staff_requests WHERE kind IN ('purchase', 'resign'));
DELETE FROM staff_requests WHERE kind IN ('purchase', 'resign');
ALTER TABLE staff_requests DROP CONSTRAINT staff_requests_kind_check,
    ADD CONSTRAINT staff_requests_kind_check CHECK (kind IN ('leave', 'punch', 'other', 'swap', 'overtime', 'advance', 'expense'));
