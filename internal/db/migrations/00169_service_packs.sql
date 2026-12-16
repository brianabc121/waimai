-- +goose Up
-- 服务行业第三批：回头客和工资（docs/SERVICE_DESIGN.md 第 5.12、12 节，
-- docs/BOOKING_DESIGN.md 第 11、12 节）：小费（G8）、业绩提成（BK5）、
-- “该来了”提醒、次卡和课包（BK6，余额账本见 docs/BALANCE_CHECK.md）。

-- ---- G8 小费：不进订单金额、不计税、不进提成，记给服务人员 ----
CREATE TABLE order_tips (
    id             BIGSERIAL PRIMARY KEY,
    order_id       BIGINT NOT NULL REFERENCES orders(id),
    branch_id      BIGINT NOT NULL REFERENCES branches(id),
    staff_id       BIGINT REFERENCES service_staff(id) ON DELETE SET NULL,
    staff_name     TEXT NOT NULL DEFAULT '' CHECK (length(staff_name) <= 30),
    amount         BIGINT NOT NULL CHECK (amount > 0 AND amount <= 100000000),
    currency       TEXT NOT NULL,
    pay_type       TEXT NOT NULL CHECK (pay_type IN ('cash', 'card', 'online')),
    pay_method     TEXT NOT NULL DEFAULT '' CHECK (length(pay_method) <= 40),
    pay_channel_id BIGINT REFERENCES pay_channels(id),
    created_by     BIGINT REFERENCES users(id),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- the store gave it back (a separate step: an order's refund keeps its tips)
    refunded_at    TIMESTAMPTZ,
    refunded_by    BIGINT REFERENCES users(id),
    refund_note    TEXT NOT NULL DEFAULT '' CHECK (length(refund_note) <= 200)
);
CREATE INDEX order_tips_order ON order_tips (order_id);
CREATE INDEX order_tips_branch ON order_tips (branch_id, created_at);
CREATE INDEX order_tips_staff ON order_tips (staff_id, created_at) WHERE staff_id IS NOT NULL;

-- ---- BK5 业绩提成：按服务分类设“指定 / 不指定”（按摩叫“点钟 / 轮钟”）两个比例 ----
CREATE TABLE commission_rules (
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    category_id BIGINT NOT NULL REFERENCES menu_categories(id) ON DELETE CASCADE,
    chosen_bp   INT NOT NULL CHECK (chosen_bp BETWEEN 0 AND 10000),
    any_bp      INT NOT NULL CHECK (any_bp BETWEEN 0 AND 10000),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, category_id)
);

-- 卖商品、卖次卡和储值的比例，加钟按不指定算（默认按指定 / 点钟算）
CREATE TABLE commission_settings (
    branch_id  BIGINT PRIMARY KEY REFERENCES branches(id) ON DELETE CASCADE,
    goods_bp   INT NOT NULL DEFAULT 0 CHECK (goods_bp BETWEEN 0 AND 10000),
    sales_bp   INT NOT NULL DEFAULT 0 CHECK (sales_bp BETWEEN 0 AND 10000),
    extend_any BOOLEAN NOT NULL DEFAULT false,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ---- “该来了”：距上次服务 N 周发一条，每次服务只发一次 ----
CREATE TABLE comeback_sent (
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    order_id    BIGINT NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    sent_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, customer_id, order_id)
);

-- ---- BK6 次卡和课包 ----
-- 平台按国家开不开次卡、冷静期几天（没用过的卡冷静期内全额退）；上限和储值合起来算（stored_countries.cap）。
ALTER TABLE stored_countries ADD COLUMN packs_enabled BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN cooling_days INT NOT NULL DEFAULT 0 CHECK (cooling_days BETWEEN 0 AND 30);
UPDATE stored_countries SET packs_enabled = enabled;

-- 店里建的卡：“剪发 10 次 ₱2,500”。item_ids 是能抵的服务（几个里任选一个）。
CREATE TABLE pack_plans (
    id          BIGSERIAL PRIMARY KEY,
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    name        TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 40),
    name_en     TEXT NOT NULL DEFAULT '' CHECK (length(name_en) <= 60),
    item_ids    BIGINT[] NOT NULL CHECK (cardinality(item_ids) BETWEEN 1 AND 20),
    uses        INT NOT NULL CHECK (uses BETWEEN 1 AND 200),
    price       BIGINT NOT NULL CHECK (price > 0 AND price <= 100000000),
    -- 卡上写的单次原价（默认这个服务的基础价），只用来显示和算“相当于几折”
    unit_value  BIGINT NOT NULL CHECK (unit_value > 0 AND unit_value <= 100000000),
    -- 有效天数；NULL 不过期（默认，Q14）
    valid_days  INT CHECK (valid_days BETWEEN 1 AND 3650),
    status      TEXT NOT NULL DEFAULT 'on' CHECK (status IN ('on', 'off')),
    sort        INT NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX pack_plans_branch ON pack_plans (branch_id, sort, id);

-- 顾客的卡。剩余本金按卡记在这里；余额账本里一位顾客在一家店只有一个
-- pack_principal 账户，等于他在这家店所有卡的剩余本金之和（W21）。
CREATE TABLE customer_packs (
    id             BIGSERIAL PRIMARY KEY,
    branch_id      BIGINT NOT NULL REFERENCES branches(id),
    plan_id        BIGINT REFERENCES pack_plans(id) ON DELETE SET NULL,
    customer_id    BIGINT NOT NULL REFERENCES customers(id),
    currency       TEXT NOT NULL,
    name           TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 40),
    name_en        TEXT NOT NULL DEFAULT '',
    item_ids       BIGINT[] NOT NULL CHECK (cardinality(item_ids) >= 1),
    uses           INT NOT NULL CHECK (uses > 0),
    uses_left      INT NOT NULL CHECK (uses_left >= 0 AND uses_left <= uses),
    price          BIGINT NOT NULL CHECK (price > 0),
    unit_value     BIGINT NOT NULL CHECK (unit_value > 0),
    principal_left BIGINT NOT NULL CHECK (principal_left >= 0 AND principal_left <= price),
    status         TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'active', 'used_up', 'refunded', 'cancelled')),
    expires_at     TIMESTAMPTZ,
    -- 卖卡：店员发起，顾客收到验证码念给店员，店员确认收款
    pending_until  TIMESTAMPTZ,
    pay_type       TEXT NOT NULL DEFAULT '' CHECK (pay_type IN ('', 'cash', 'card', 'online')),
    pay_method     TEXT NOT NULL DEFAULT '' CHECK (length(pay_method) <= 40),
    pay_channel_id BIGINT REFERENCES pay_channels(id),
    sold_by        BIGINT REFERENCES users(id),
    approved_by    BIGINT REFERENCES users(id),
    paid_at        TIMESTAMPTZ,
    buy_journal_id BIGINT REFERENCES wallet_journals(id),
    -- 退卡：customer 顾客原因（实付 − 已用各次的抵扣）、store 门店原因（剩余本金全退）、
    -- cooling 冷静期内没用过（全退）
    refund_reason  TEXT NOT NULL DEFAULT '' CHECK (refund_reason IN ('', 'customer', 'store', 'cooling')),
    refund_paid    BIGINT NOT NULL DEFAULT 0 CHECK (refund_paid >= 0),
    refund_kept    BIGINT NOT NULL DEFAULT 0 CHECK (refund_kept >= 0),
    refund_pay_type TEXT NOT NULL DEFAULT '' CHECK (refund_pay_type IN ('', 'cash', 'transfer', 'online', 'other')),
    refund_method  TEXT NOT NULL DEFAULT '' CHECK (length(refund_method) <= 40),
    refund_note    TEXT NOT NULL DEFAULT '' CHECK (length(refund_note) <= 200),
    refunded_by    BIGINT REFERENCES users(id),
    refund_approved_by BIGINT REFERENCES users(id),
    refunded_at    TIMESTAMPTZ,
    refund_journal_id BIGINT REFERENCES wallet_journals(id),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT customer_packs_paid CHECK ((status IN ('pending', 'cancelled')) = (paid_at IS NULL)),
    CONSTRAINT customer_packs_refunded CHECK ((status = 'refunded') = (refunded_at IS NOT NULL)),
    CONSTRAINT customer_packs_refund_empties CHECK (status <> 'refunded' OR principal_left = 0)
);
CREATE INDEX customer_packs_customer ON customer_packs (customer_id, branch_id, status);
CREATE INDEX customer_packs_branch ON customer_packs (branch_id, created_at DESC);

-- 每用一次一行：value 是抵扣金额（这一行的基础价部分），principal 是其中的本金，
-- discount 是次卡优惠（value = principal + discount）。退款时整次退回（returned_at）。
CREATE TABLE pack_uses (
    id                BIGSERIAL PRIMARY KEY,
    pack_id           BIGINT NOT NULL REFERENCES customer_packs(id),
    order_id          BIGINT NOT NULL REFERENCES orders(id),
    order_item_id     BIGINT NOT NULL REFERENCES order_items(id),
    value             BIGINT NOT NULL CHECK (value > 0),
    principal         BIGINT NOT NULL CHECK (principal >= 0),
    discount          BIGINT NOT NULL CHECK (discount >= 0),
    journal_id        BIGINT REFERENCES wallet_journals(id),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    returned_at       TIMESTAMPTZ,
    refund_id         BIGINT REFERENCES order_refunds(id),
    return_journal_id BIGINT REFERENCES wallet_journals(id),
    CONSTRAINT pack_uses_adds_up CHECK (value = principal + discount),
    CONSTRAINT pack_uses_returned CHECK ((returned_at IS NULL) = (return_journal_id IS NULL))
);
CREATE INDEX pack_uses_pack ON pack_uses (pack_id, created_at);
CREATE INDEX pack_uses_order ON pack_uses (order_id);
CREATE UNIQUE INDEX pack_uses_line ON pack_uses (order_item_id) WHERE returned_at IS NULL;

-- 订单上次卡付的部分：和储值一样是付款方式，不改订单金额；不算进 credit_paid
-- （次卡退回的是次数，不是钱）。pack_paid = pack_principal_paid + pack_discount_paid。
ALTER TABLE orders ADD COLUMN pack_paid BIGINT NOT NULL DEFAULT 0 CHECK (pack_paid >= 0),
    ADD COLUMN pack_principal_paid BIGINT NOT NULL DEFAULT 0 CHECK (pack_principal_paid >= 0),
    ADD COLUMN pack_discount_paid BIGINT NOT NULL DEFAULT 0 CHECK (pack_discount_paid >= 0),
    ADD CONSTRAINT orders_pack_parts CHECK (pack_paid = pack_principal_paid + pack_discount_paid);

-- 退款里退回次卡的部分（整次退回到卡上）：不在 amount 里，amount 只是退的钱。
ALTER TABLE order_refunds ADD COLUMN pack_part BIGINT NOT NULL DEFAULT 0 CHECK (pack_part >= 0),
    DROP CONSTRAINT order_refunds_amount_check,
    ADD CONSTRAINT order_refunds_amount_check CHECK (amount >= 0 AND (amount > 0 OR pack_part > 0));

-- 卖卡时顾客的验证码
ALTER TABLE wallet_verifications ADD COLUMN pack_id BIGINT REFERENCES customer_packs(id),
    DROP CONSTRAINT wallet_verifications_purpose_check,
    ADD CONSTRAINT wallet_verifications_purpose_check CHECK (purpose IN ('spend', 'refund', 'topup', 'pack')),
    DROP CONSTRAINT wallet_verifications_subject,
    ADD CONSTRAINT wallet_verifications_subject CHECK (num_nonnulls(order_id, topup_id, pack_id) = 1);

-- 余额账本：顾客的次卡本金，门店一侧卖卡收的钱、用卡付的单、次卡优惠、退卡退的钱、退卡扣回的优惠
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_kind_check,
    ADD CONSTRAINT wallet_accounts_kind_check CHECK (kind IN ('store_credit', 'store_refund', 'store_sales',
        'stored_principal', 'stored_bonus', 'store_topup', 'store_bonus', 'store_stored_sales',
        'store_cashout', 'store_clawback', 'store_bonus_void',
        'platform_balance', 'platform_bonus', 'platform_issued',
        'pack_principal', 'store_pack_in', 'store_pack_sales', 'store_pack_discount', 'store_pack_cashout', 'store_pack_clawback'));
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_customer,
    ADD CONSTRAINT wallet_accounts_customer CHECK ((kind IN ('store_credit', 'stored_principal', 'stored_bonus',
        'platform_balance', 'platform_bonus', 'pack_principal')) = (customer_id IS NOT NULL));
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_not_negative,
    ADD CONSTRAINT wallet_accounts_not_negative CHECK (kind NOT IN ('store_credit', 'stored_principal', 'stored_bonus',
        'platform_balance', 'platform_bonus', 'pack_principal') OR balance >= 0);

ALTER TABLE wallet_journals DROP CONSTRAINT wallet_journals_kind_check,
    ADD CONSTRAINT wallet_journals_kind_check CHECK (kind IN ('refund', 'spend', 'return', 'revoke',
        'topup', 'topup_revoke', 'stored_spend', 'stored_return', 'stored_refund', 'stored_cashout',
        'reclass', 'platform_adjust', 'pack_buy', 'pack_use', 'pack_return', 'pack_cashout'));

INSERT INTO wallet_journal_rules (journal_kind, account_kind, legacy) VALUES
    ('pack_buy', 'pack_principal', false), ('pack_buy', 'store_pack_in', false),
    ('pack_use', 'pack_principal', false), ('pack_use', 'store_pack_discount', false), ('pack_use', 'store_pack_sales', false),
    ('pack_return', 'pack_principal', false), ('pack_return', 'store_pack_discount', false), ('pack_return', 'store_pack_sales', false),
    ('pack_cashout', 'pack_principal', false), ('pack_cashout', 'store_pack_cashout', false), ('pack_cashout', 'store_pack_clawback', false);

-- 一次卖卡超过这个金额要经理（和充值一样）
ALTER TABLE branches ADD COLUMN pack_approve_over BIGINT NOT NULL DEFAULT 500000 CHECK (pack_approve_over >= 0);

-- +goose Down
-- The books only move forward (as 00239): once a pack was sold, its
-- postings and its refunds of uses stay, and this cannot be undone
-- (review 5b80f72 M2-7). With none, the columns and kinds go.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM customer_packs) OR EXISTS (SELECT 1 FROM wallet_journals WHERE kind IN ('pack_buy', 'pack_use', 'pack_return', 'pack_cashout'))
        OR EXISTS (SELECT 1 FROM order_refunds WHERE amount <= 0) THEN
        RAISE EXCEPTION '00169 cannot be undone: packs were sold; restore the backup taken before upgrading';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE branches DROP COLUMN pack_approve_over;
DELETE FROM wallet_journal_rules WHERE journal_kind IN ('pack_buy', 'pack_use', 'pack_return', 'pack_cashout');
ALTER TABLE wallet_journals DROP CONSTRAINT wallet_journals_kind_check,
    ADD CONSTRAINT wallet_journals_kind_check CHECK (kind IN ('refund', 'spend', 'return', 'revoke',
        'topup', 'topup_revoke', 'stored_spend', 'stored_return', 'stored_refund', 'stored_cashout',
        'reclass', 'platform_adjust'));
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_not_negative,
    ADD CONSTRAINT wallet_accounts_not_negative CHECK (kind NOT IN ('store_credit', 'stored_principal', 'stored_bonus',
        'platform_balance', 'platform_bonus') OR balance >= 0);
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_customer,
    ADD CONSTRAINT wallet_accounts_customer CHECK ((kind IN ('store_credit', 'stored_principal', 'stored_bonus',
        'platform_balance', 'platform_bonus')) = (customer_id IS NOT NULL));
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_kind_check,
    ADD CONSTRAINT wallet_accounts_kind_check CHECK (kind IN ('store_credit', 'store_refund', 'store_sales',
        'stored_principal', 'stored_bonus', 'store_topup', 'store_bonus', 'store_stored_sales',
        'store_cashout', 'store_clawback', 'store_bonus_void',
        'platform_balance', 'platform_bonus', 'platform_issued'));
ALTER TABLE wallet_verifications DROP CONSTRAINT wallet_verifications_subject,
    ADD CONSTRAINT wallet_verifications_subject CHECK ((order_id IS NULL) <> (topup_id IS NULL)),
    DROP CONSTRAINT wallet_verifications_purpose_check,
    ADD CONSTRAINT wallet_verifications_purpose_check CHECK (purpose IN ('spend', 'refund', 'topup')),
    DROP COLUMN pack_id;
ALTER TABLE order_refunds DROP CONSTRAINT order_refunds_amount_check,
    ADD CONSTRAINT order_refunds_amount_check CHECK (amount > 0), DROP COLUMN pack_part;
ALTER TABLE orders DROP CONSTRAINT orders_pack_parts, DROP COLUMN pack_discount_paid, DROP COLUMN pack_principal_paid,
    DROP COLUMN pack_paid;
DROP TABLE pack_uses;
DROP TABLE customer_packs;
DROP TABLE pack_plans;
ALTER TABLE stored_countries DROP COLUMN cooling_days, DROP COLUMN packs_enabled;
DROP TABLE comeback_sent;
DROP TABLE commission_settings;
DROP TABLE commission_rules;
DROP TABLE order_tips;
