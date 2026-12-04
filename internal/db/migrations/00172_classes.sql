-- +goose Up
-- 服务第四批（三）课程名额（docs/SERVICE_DESIGN.md §5.11、规则 G9、Q36）：
-- 课程是一种服务（book_shape = class），店里排场次（哪天几点、哪位老师、哪个
-- 教室、总名额和网上名额）；顾客约的是一个名额，每个约上的名额是一张服务订单
-- （一行，数量 1，单价是那节课的价钱）；满了排候补，有人取消，第一位候补自动
-- 补上；迟取消和缺课可以扣一次课包（默认关），是一张余额凭证，没有订单。

-- 场次。老师和教室一节课只占一次（service_busy 里 kind = 'class' 的两行），
-- 名额不另占时间。
CREATE TABLE class_sessions (
    id            BIGSERIAL PRIMARY KEY,
    branch_id     BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    item_id       BIGINT NOT NULL REFERENCES menu_items(id),
    staff_id      BIGINT REFERENCES service_staff(id) ON DELETE SET NULL,
    resource_id   BIGINT REFERENCES resources(id) ON DELETE SET NULL,
    starts_at     TIMESTAMPTZ NOT NULL,
    ends_at       TIMESTAMPTZ NOT NULL,
    seats         INT NOT NULL CHECK (seats BETWEEN 1 AND 500),
    online_seats  INT NOT NULL CHECK (online_seats >= 0),
    -- 按周重复排的场次共用第一节的 id
    series_id     BIGINT,
    note          TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    cancelled_at  TIMESTAMPTZ,
    cancel_reason TEXT NOT NULL DEFAULT '' CHECK (length(cancel_reason) <= 200),
    created_by    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at),
    CHECK (online_seats <= seats)
);
CREATE INDEX class_sessions_branch ON class_sessions (branch_id, starts_at);
CREATE INDEX class_sessions_staff ON class_sessions (staff_id, starts_at) WHERE staff_id IS NOT NULL;

ALTER TABLE service_busy ADD COLUMN class_id BIGINT REFERENCES class_sessions(id) ON DELETE CASCADE,
    DROP CONSTRAINT service_busy_kind_check,
    ADD CONSTRAINT service_busy_kind_check CHECK (kind IN ('do', 'tidy', 'stay', 'lock', 'trip', 'class')),
    DROP CONSTRAINT service_busy_check1,
    ADD CONSTRAINT service_busy_line CHECK ((kind IN ('lock', 'class')) = (order_item_id IS NULL)),
    ADD CONSTRAINT service_busy_class CHECK ((kind = 'class') = (class_id IS NOT NULL));
CREATE INDEX service_busy_class_id ON service_busy (class_id) WHERE class_id IS NOT NULL;

-- 名额：约上的（booked）、到了（attended）、候补（waitlist）；取消（cancelled）、
-- 迟取消（late_cancel）、缺课（no_show）、候补没补上（wait_expired）。约上的
-- 名额都有一张服务订单；候补没有。online：顾客自己在网上约的（占网上名额）。
CREATE TABLE class_seats (
    id          BIGSERIAL PRIMARY KEY,
    session_id  BIGINT NOT NULL REFERENCES class_sessions(id) ON DELETE CASCADE,
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    phone       TEXT NOT NULL CHECK (length(phone) BETWEEN 1 AND 30),
    name        TEXT NOT NULL DEFAULT '' CHECK (length(name) <= 80),
    customer_id BIGINT REFERENCES customers(id),
    member_id   BIGINT REFERENCES store_members(id) ON DELETE SET NULL,
    order_id    BIGINT UNIQUE REFERENCES orders(id),
    status      TEXT NOT NULL CHECK (status IN ('booked', 'waitlist', 'attended', 'cancelled', 'late_cancel', 'no_show', 'wait_expired')),
    wait_no     INT,
    online      BOOLEAN NOT NULL DEFAULT false,
    by_store    BOOLEAN NOT NULL DEFAULT false,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    changed_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT class_seats_order CHECK (status NOT IN ('booked', 'attended', 'late_cancel', 'no_show') OR order_id IS NOT NULL),
    CONSTRAINT class_seats_wait CHECK (status NOT IN ('waitlist', 'wait_expired') OR (order_id IS NULL AND wait_no IS NOT NULL))
);
CREATE UNIQUE INDEX class_seats_one ON class_seats (session_id, phone) WHERE status IN ('booked', 'waitlist', 'attended');
CREATE INDEX class_seats_session ON class_seats (session_id, status);
CREATE INDEX class_seats_phone ON class_seats (branch_id, phone, created_at DESC);

ALTER TABLE orders ADD COLUMN class_session_id BIGINT REFERENCES class_sessions(id);
CREATE INDEX orders_class_session ON orders (class_session_id) WHERE class_session_id IS NOT NULL;

-- 迟取消、缺课扣一次课包：课包本金按 BK6 的取整（剩余本金 ÷ 剩余次数，向上取整，
-- 最后一次扣完）转成门店的“课包违约收入” store_pack_forfeit（凭证 pack_forfeit）；
-- 撤销缺课时整次退回（凭证 pack_unforfeit）。一个名额同时只有一次没退回的扣次。
CREATE TABLE pack_forfeits (
    id                BIGSERIAL PRIMARY KEY,
    pack_id           BIGINT NOT NULL REFERENCES customer_packs(id),
    branch_id         BIGINT NOT NULL REFERENCES branches(id),
    seat_id           BIGINT NOT NULL REFERENCES class_seats(id),
    principal         BIGINT NOT NULL CHECK (principal > 0),
    reason            TEXT NOT NULL CHECK (reason IN ('late_cancel', 'no_show')),
    journal_id        BIGINT REFERENCES wallet_journals(id),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    returned_at       TIMESTAMPTZ,
    return_journal_id BIGINT REFERENCES wallet_journals(id),
    CONSTRAINT pack_forfeits_returned CHECK ((returned_at IS NULL) = (return_journal_id IS NULL))
);
CREATE UNIQUE INDEX pack_forfeits_seat ON pack_forfeits (seat_id) WHERE returned_at IS NULL;
CREATE INDEX pack_forfeits_pack ON pack_forfeits (pack_id, created_at);
CREATE INDEX pack_forfeits_branch ON pack_forfeits (branch_id, created_at);

ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_kind_check,
    ADD CONSTRAINT wallet_accounts_kind_check CHECK (kind IN ('store_credit', 'store_refund', 'store_sales',
        'stored_principal', 'stored_bonus', 'store_topup', 'store_bonus', 'store_stored_sales',
        'store_cashout', 'store_clawback', 'store_bonus_void',
        'platform_balance', 'platform_bonus', 'platform_issued',
        'pack_principal', 'store_pack_in', 'store_pack_sales', 'store_pack_discount', 'store_pack_cashout', 'store_pack_clawback',
        'store_pack_forfeit'));

ALTER TABLE wallet_journals DROP CONSTRAINT wallet_journals_kind_check,
    ADD CONSTRAINT wallet_journals_kind_check CHECK (kind IN ('refund', 'spend', 'return', 'revoke',
        'topup', 'topup_revoke', 'stored_spend', 'stored_return', 'stored_refund', 'stored_cashout',
        'reclass', 'platform_adjust', 'pack_buy', 'pack_use', 'pack_return', 'pack_cashout',
        'pack_forfeit', 'pack_unforfeit'));

INSERT INTO wallet_journal_rules (journal_kind, account_kind, legacy) VALUES
    ('pack_forfeit', 'pack_principal', false), ('pack_forfeit', 'store_pack_forfeit', false),
    ('pack_unforfeit', 'pack_principal', false), ('pack_unforfeit', 'store_pack_forfeit', false);

-- +goose Down
DELETE FROM wallet_journal_rules WHERE journal_kind IN ('pack_forfeit', 'pack_unforfeit');
ALTER TABLE wallet_journals DROP CONSTRAINT wallet_journals_kind_check,
    ADD CONSTRAINT wallet_journals_kind_check CHECK (kind IN ('refund', 'spend', 'return', 'revoke',
        'topup', 'topup_revoke', 'stored_spend', 'stored_return', 'stored_refund', 'stored_cashout',
        'reclass', 'platform_adjust', 'pack_buy', 'pack_use', 'pack_return', 'pack_cashout'));
ALTER TABLE wallet_accounts DROP CONSTRAINT wallet_accounts_kind_check,
    ADD CONSTRAINT wallet_accounts_kind_check CHECK (kind IN ('store_credit', 'store_refund', 'store_sales',
        'stored_principal', 'stored_bonus', 'store_topup', 'store_bonus', 'store_stored_sales',
        'store_cashout', 'store_clawback', 'store_bonus_void',
        'platform_balance', 'platform_bonus', 'platform_issued',
        'pack_principal', 'store_pack_in', 'store_pack_sales', 'store_pack_discount', 'store_pack_cashout', 'store_pack_clawback'));
DROP TABLE pack_forfeits;
ALTER TABLE orders DROP COLUMN class_session_id;
DROP TABLE class_seats;
DELETE FROM service_busy WHERE kind = 'class';
ALTER TABLE service_busy DROP CONSTRAINT service_busy_class, DROP CONSTRAINT service_busy_line,
    ADD CONSTRAINT service_busy_check1 CHECK ((kind = 'lock') = (order_item_id IS NULL)),
    DROP CONSTRAINT service_busy_kind_check,
    ADD CONSTRAINT service_busy_kind_check CHECK (kind IN ('do', 'tidy', 'stay', 'lock', 'trip')),
    DROP COLUMN class_id;
DROP TABLE class_sessions;
