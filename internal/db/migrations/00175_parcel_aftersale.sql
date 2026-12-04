-- +goose Up
-- 快递集运第三批：售后和风控（docs/PARCEL_DESIGN.md §4.9、§5.7、§6.3、§9、第 18 节）
-- 问题件让顾客选（照发、退回卖家、弃件），超过 7 天按门店设置处理；
-- 到最长保管天数前 7 天、2 天提醒，到期弃件；退回卖家是一张小集运单
-- （kind = 'return'，一行“退回卖家”费用，付了才退）；理赔和赔进余额
-- （账户 store_claim、凭证 claim_credit / claim_revoke，W26、W27）；
-- 收件人证件加密存、签收 90 天后删；平台集运监控。

-- ---- 包裹：问题件让顾客选，到期提醒，退回卖家 ----
ALTER TABLE parcels DROP CONSTRAINT parcels_status_check,
    ADD CONSTRAINT parcels_status_check CHECK (status IN ('forecast', 'stored', 'problem', 'packing', 'returning', 'shipped',
        'returned', 'disposed'));
ALTER TABLE parcels DROP CONSTRAINT parcels_check2,
    ADD CONSTRAINT parcels_check2 CHECK (status NOT IN ('packing', 'shipped', 'returning')
        OR (shipment_id IS NOT NULL AND member_id IS NOT NULL));
ALTER TABLE parcels
    -- 标成问题件的时间：顾客 7 天内选，第 5 天再提醒一次
    ADD COLUMN problem_at TIMESTAMPTZ,
    ADD COLUMN problem_reminded BOOLEAN NOT NULL DEFAULT false,
    -- 最长保管天数：到期前 7 天提醒过记 7，2 天提醒过记 2
    ADD COLUMN expiry_reminded SMALLINT NOT NULL DEFAULT 0 CHECK (expiry_reminded IN (0, 7, 2)),
    -- 退回、弃件：谁定的（顾客、店里、到期自动）、什么时候
    ADD COLUMN ended_at TIMESTAMPTZ,
    ADD COLUMN ended_by TEXT NOT NULL DEFAULT '' CHECK (ended_by IN ('', 'customer', 'store', 'auto'));
UPDATE parcels SET problem_at = updated_at WHERE status = 'problem';
UPDATE parcels SET ended_at = updated_at, ended_by = 'store' WHERE status IN ('returned', 'disposed');
ALTER TABLE parcels ADD CONSTRAINT parcels_ended CHECK ((status IN ('returned', 'disposed')) = (ended_at IS NOT NULL));

-- 门店设置里加：问题件超过 7 天没选怎么办（dispose 弃件 / ship 照发，违禁的只能弃件）、
-- 退回卖家费（每个包裹）、理赔期限（签收后几天）。都在 branches.parcel_settings。

-- ---- 集运单：退回卖家是另一种（没有线路），收件人证件 ----
ALTER TABLE parcel_shipments ADD COLUMN kind TEXT NOT NULL DEFAULT 'ship' CHECK (kind IN ('ship', 'return')),
    ALTER COLUMN line_id DROP NOT NULL,
    ADD CONSTRAINT parcel_shipments_line CHECK ((kind = 'return') = (line_id IS NULL)),
    -- 退给谁：{name, phone, address}；寄回的快递和单号
    ADD COLUMN return_to JSONB,
    ADD COLUMN return_courier TEXT NOT NULL DEFAULT '' CHECK (length(return_courier) <= 30),
    ADD COLUMN return_tracking TEXT NOT NULL DEFAULT '' CHECK (length(return_tracking) <= 40),
    ADD CONSTRAINT parcel_shipments_return CHECK ((kind = 'return') = (return_to IS NOT NULL)),
    -- 收件人证件（线路要的时候）：AES-GCM 加密的 {name, id_no}，签收 90 天后删
    ADD COLUMN id_sealed BYTEA,
    ADD COLUMN id_deleted_at TIMESTAMPTZ;
ALTER TABLE parcel_shipments DROP CONSTRAINT parcel_shipments_check,
    ADD CONSTRAINT parcel_shipments_check CHECK (kind = 'return' OR status IN ('requested', 'cancelled') OR line_snap IS NOT NULL);
ALTER TABLE parcel_shipments DROP CONSTRAINT parcel_shipments_status_check,
    ADD CONSTRAINT parcel_shipments_status_check CHECK (status IN ('requested', 'quoted', 'ready', 'departed', 'arrived', 'returned',
        'cancelled'));

-- 退回卖家费是一种系统行（JY6：单价 × 包裹数）
ALTER TABLE order_items DROP CONSTRAINT order_items_fee_kind_check,
    ADD CONSTRAINT order_items_fee_kind_check CHECK (fee_kind IN ('', 'freight', 'over', 'fixed', 'extra', 'storage', 'insurance',
        'return'));

-- ---- 理赔（§5.7，JY12）----
CREATE TABLE parcel_claims (
    id           BIGSERIAL PRIMARY KEY,
    branch_id    BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    order_id     BIGINT NOT NULL REFERENCES parcel_shipments(order_id),
    customer_id  BIGINT REFERENCES customers(id),
    kind         TEXT NOT NULL CHECK (kind IN ('lost', 'damaged', 'missing')),
    -- 出问题的包裹（丢件是整票）
    parcel_ids   BIGINT[] NOT NULL,
    note         TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 500),
    -- 顾客想要的（可以不填）、系统建议的和怎么算的（JY12）
    asked        BIGINT NOT NULL DEFAULT 0 CHECK (asked BETWEEN 0 AND 100000000000),
    suggested    BIGINT NOT NULL CHECK (suggested >= 0),
    suggest_calc JSONB NOT NULL,
    currency     TEXT NOT NULL,
    status       TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'paid', 'refused', 'withdrawn')),
    -- 赔了多少、怎么赔：存进余额（凭证 claim_credit）或线下（现金、转账、其他，只记录）
    amount       BIGINT NOT NULL DEFAULT 0 CHECK (amount >= 0),
    method       TEXT NOT NULL DEFAULT '' CHECK (method IN ('', 'balance', 'offline')),
    offline_way  TEXT NOT NULL DEFAULT '' CHECK (offline_way IN ('', 'cash', 'transfer', 'other')),
    -- 改了建议金额、拒赔的原因；给顾客看
    reason       TEXT NOT NULL DEFAULT '' CHECK (length(reason) <= 300),
    journal_id   BIGINT REFERENCES wallet_journals(id),
    -- 赔进余额又撤回的（顾客要现金，店里线下给了）
    revoked      BIGINT NOT NULL DEFAULT 0,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    decided_at   TIMESTAMPTZ,
    decided_by   BIGINT REFERENCES users(id) ON DELETE SET NULL,
    CONSTRAINT parcel_claims_paid CHECK ((status = 'paid') = (method <> '') AND (status = 'paid' OR amount = 0)
        AND (status = 'paid' OR status = 'open' OR decided_at IS NOT NULL)),
    CONSTRAINT parcel_claims_balance CHECK ((method = 'balance') = (journal_id IS NOT NULL) AND (method = 'balance' OR revoked = 0)),
    CONSTRAINT parcel_claims_offline CHECK ((method = 'offline') = (offline_way <> '')),
    CONSTRAINT parcel_claims_revoked CHECK (revoked BETWEEN 0 AND amount)
);
-- 一张集运单同时只有一个在处理或已赔的理赔
CREATE UNIQUE INDEX parcel_claims_order ON parcel_claims (order_id) WHERE status IN ('open', 'paid');
CREATE INDEX parcel_claims_branch ON parcel_claims (branch_id, status, created_at);

CREATE TABLE parcel_claim_revokes (
    id         BIGSERIAL PRIMARY KEY,
    claim_id   BIGINT NOT NULL REFERENCES parcel_claims(id),
    amount     BIGINT NOT NULL CHECK (amount > 0),
    way        TEXT NOT NULL CHECK (way IN ('cash', 'transfer', 'other')),
    journal_id BIGINT NOT NULL REFERENCES wallet_journals(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by BIGINT REFERENCES users(id) ON DELETE SET NULL
);
CREATE INDEX parcel_claim_revokes_claim ON parcel_claim_revokes (claim_id);

-- 理赔的照片（顾客传的破损、少件照片，店里线下赔的凭证）
ALTER TABLE parcel_photos ADD COLUMN claim_id BIGINT REFERENCES parcel_claims(id) ON DELETE CASCADE;
ALTER TABLE parcel_photos DROP CONSTRAINT parcel_photos_check1,
    ADD CONSTRAINT parcel_photos_check1 CHECK (num_nonnulls(parcel_id, box_id, claim_id) = 1);
ALTER TABLE parcel_photos DROP CONSTRAINT parcel_photos_kind_check,
    ADD CONSTRAINT parcel_photos_kind_check CHECK (kind IN ('outside', 'open', 'box', 'claim', 'damage', 'payout'));
ALTER TABLE parcel_photos ADD CONSTRAINT parcel_photos_claim CHECK ((kind IN ('damage', 'payout')) = (claim_id IS NOT NULL));
CREATE INDEX parcel_photos_claims ON parcel_photos (claim_id, id) WHERE claim_id IS NOT NULL;

-- 轨迹多几种节点：顾客选了、退回、弃件、提醒、理赔
ALTER TABLE parcel_events DROP CONSTRAINT parcel_events_node_check,
    ADD CONSTRAINT parcel_events_node_check CHECK (node IN ('forecast', 'stored', 'problem', 'requested', 'packed', 'paid', 'departed',
        'flight', 'sailed', 'port', 'customs', 'cleared', 'dest', 'at_point', 'delivering', 'done', 'cancelled', 'note',
        'decided', 'returned', 'disposed', 'reminded', 'claim'));

-- ---- 余额：赔进顾客在本店的退款余额（BALANCE_CHECK.md 第 2 节，W26、W27）----
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_kind_check,
    ADD CONSTRAINT wallet_accounts_kind_check CHECK (kind IN ('store_credit', 'store_refund', 'store_sales',
        'stored_principal', 'stored_bonus', 'store_topup', 'store_bonus', 'store_stored_sales',
        'store_cashout', 'store_clawback', 'store_bonus_void',
        'platform_balance', 'platform_bonus', 'platform_issued',
        'pack_principal', 'store_pack_in', 'store_pack_sales', 'store_pack_discount', 'store_pack_cashout', 'store_pack_clawback',
        'store_pack_forfeit', 'store_claim'));

ALTER TABLE wallet_journals DROP CONSTRAINT wallet_journals_kind_check,
    ADD CONSTRAINT wallet_journals_kind_check CHECK (kind IN ('refund', 'spend', 'return', 'revoke',
        'topup', 'topup_revoke', 'stored_spend', 'stored_return', 'stored_refund', 'stored_cashout',
        'reclass', 'platform_adjust', 'pack_buy', 'pack_use', 'pack_return', 'pack_cashout',
        'pack_forfeit', 'pack_unforfeit', 'claim_credit', 'claim_revoke'));

INSERT INTO wallet_journal_rules (journal_kind, account_kind, legacy) VALUES
    ('claim_credit', 'store_credit', false), ('claim_credit', 'store_claim', false),
    ('claim_revoke', 'store_credit', false), ('claim_revoke', 'store_claim', false);

-- ---- 平台集运监控：给商家的提醒一天最多一次 ----
CREATE TABLE parcel_watch_notes (
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    day        DATE NOT NULL,
    flags      TEXT[] NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, day)
);

-- +goose Down
DROP TABLE parcel_watch_notes;
DELETE FROM wallet_journal_rules WHERE journal_kind IN ('claim_credit', 'claim_revoke');
ALTER TABLE wallet_journals DROP CONSTRAINT wallet_journals_kind_check,
    ADD CONSTRAINT wallet_journals_kind_check CHECK (kind IN ('refund', 'spend', 'return', 'revoke',
        'topup', 'topup_revoke', 'stored_spend', 'stored_return', 'stored_refund', 'stored_cashout',
        'reclass', 'platform_adjust', 'pack_buy', 'pack_use', 'pack_return', 'pack_cashout',
        'pack_forfeit', 'pack_unforfeit'));
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_kind_check,
    ADD CONSTRAINT wallet_accounts_kind_check CHECK (kind IN ('store_credit', 'store_refund', 'store_sales',
        'stored_principal', 'stored_bonus', 'store_topup', 'store_bonus', 'store_stored_sales',
        'store_cashout', 'store_clawback', 'store_bonus_void',
        'platform_balance', 'platform_bonus', 'platform_issued',
        'pack_principal', 'store_pack_in', 'store_pack_sales', 'store_pack_discount', 'store_pack_cashout', 'store_pack_clawback',
        'store_pack_forfeit'));
ALTER TABLE parcel_events DROP CONSTRAINT parcel_events_node_check,
    ADD CONSTRAINT parcel_events_node_check CHECK (node IN ('forecast', 'stored', 'problem', 'requested', 'packed', 'paid', 'departed',
        'flight', 'sailed', 'port', 'customs', 'cleared', 'dest', 'at_point', 'delivering', 'done', 'cancelled', 'note'));
DELETE FROM parcel_photos WHERE claim_id IS NOT NULL;
ALTER TABLE parcel_photos DROP CONSTRAINT parcel_photos_claim, DROP COLUMN claim_id;
ALTER TABLE parcel_photos DROP CONSTRAINT parcel_photos_kind_check,
    ADD CONSTRAINT parcel_photos_kind_check CHECK (kind IN ('outside', 'open', 'box', 'claim'));
ALTER TABLE parcel_photos ADD CONSTRAINT parcel_photos_check1 CHECK (num_nonnulls(parcel_id, box_id) = 1);
DROP TABLE parcel_claim_revokes;
DROP TABLE parcel_claims;
DELETE FROM order_items WHERE fee_kind = 'return';
ALTER TABLE order_items DROP CONSTRAINT order_items_fee_kind_check,
    ADD CONSTRAINT order_items_fee_kind_check CHECK (fee_kind IN ('', 'freight', 'over', 'fixed', 'extra', 'storage', 'insurance'));
DELETE FROM orders WHERE id IN (SELECT order_id FROM parcel_shipments WHERE kind = 'return');
ALTER TABLE parcel_shipments DROP CONSTRAINT parcel_shipments_status_check,
    ADD CONSTRAINT parcel_shipments_status_check CHECK (status IN ('requested', 'quoted', 'ready', 'departed', 'arrived', 'cancelled'));
ALTER TABLE parcel_shipments DROP CONSTRAINT parcel_shipments_check,
    ADD CONSTRAINT parcel_shipments_check CHECK (status = 'requested' OR status = 'cancelled' OR line_snap IS NOT NULL);
ALTER TABLE parcel_shipments DROP CONSTRAINT parcel_shipments_return, DROP CONSTRAINT parcel_shipments_line,
    DROP COLUMN id_deleted_at, DROP COLUMN id_sealed, DROP COLUMN return_tracking, DROP COLUMN return_courier,
    DROP COLUMN return_to, DROP COLUMN kind;
ALTER TABLE parcel_shipments ALTER COLUMN line_id SET NOT NULL;
UPDATE parcels SET status = 'stored', shipment_id = NULL WHERE status = 'returning';
ALTER TABLE parcels DROP CONSTRAINT parcels_ended, DROP COLUMN ended_by, DROP COLUMN ended_at, DROP COLUMN expiry_reminded,
    DROP COLUMN problem_reminded, DROP COLUMN problem_at;
ALTER TABLE parcels DROP CONSTRAINT parcels_check2,
    ADD CONSTRAINT parcels_check2 CHECK (status NOT IN ('packing', 'shipped') OR (shipment_id IS NOT NULL AND member_id IS NOT NULL));
ALTER TABLE parcels DROP CONSTRAINT parcels_status_check,
    ADD CONSTRAINT parcels_status_check CHECK (status IN ('forecast', 'stored', 'problem', 'packing', 'shipped', 'returned', 'disposed'));
