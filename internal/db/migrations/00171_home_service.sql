-- +goose Up
-- 服务行业第四批（二）：上门服务（docs/SERVICE_DESIGN.md 第 5.9 节，规则 G7，Q34、Q35）。
-- 经营方式加“上门服务”（home）；约的时候选地址，超出配送范围不让约；
-- 服务人员每单前后留路程；上门费走订单现有的配送费（不计税、不进门槛）；
-- 出发、到达（带位置）、开始、结束四次打卡；一键求助发给店主和平台。

ALTER TABLE branches DROP CONSTRAINT branches_service_modes_check,
    ADD CONSTRAINT branches_service_modes_check CHECK (service_modes <@ ARRAY['delivery', 'pickup', 'dine_in', 'visit', 'home', 'hire']
        AND (NOT 'hire' = ANY (service_modes) OR service_modes = ARRAY['hire']));

-- 按摩类的店开上门要平台审核（Q34）：店里勾上“上门服务”就是 pending，
-- 平台通过前顾客约不了上门
ALTER TABLE branches
    ADD COLUMN home_review      TEXT NOT NULL DEFAULT '' CHECK (home_review IN ('', 'pending', 'approved', 'rejected')),
    ADD COLUMN home_review_note TEXT NOT NULL DEFAULT '' CHECK (length(home_review_note) <= 200),
    ADD COLUMN home_asked_at    TIMESTAMPTZ,
    ADD COLUMN home_reviewed_at TIMESTAMPTZ;
CREATE INDEX branches_home_review ON branches (home_asked_at) WHERE home_review = 'pending';

-- 平台按国家关掉上门服务（没有这一行 = 开着）
CREATE TABLE home_countries (
    country_code TEXT PRIMARY KEY CHECK (country_code ~ '^[A-Z]{2}$'),
    enabled      BOOLEAN NOT NULL DEFAULT true,
    note         TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 只有勾了“可以上门”的人才派上门单
ALTER TABLE service_staff ADD COLUMN home_ok BOOLEAN NOT NULL DEFAULT false;

-- 服务在哪做：visit 到店（默认），home 上门，both 都可以
ALTER TABLE menu_items ADD COLUMN svc_where TEXT NOT NULL DEFAULT 'visit' CHECK (svc_where IN ('visit', 'home', 'both'));

-- 服务活动可以是“免上门费”（就是免配送费，只对上门单起作用，K2 改）
ALTER TABLE promotions DROP CONSTRAINT promotions_dine_kind,
    ADD CONSTRAINT promotions_dine_kind CHECK (scope IN ('delivery', 'service')
        OR (kind <> 'free_delivery' AND per_phone_limit IS NULL));

-- 上门单是服务订单：service_type = home，地址和上门费用外卖单现有的列
-- （address_line、dest_lat、dest_lng、zone_id、delivery_fee）
ALTER TABLE orders DROP CONSTRAINT orders_service_type_check,
    ADD CONSTRAINT orders_service_type_check CHECK (service_type IN ('delivery', 'pickup', 'dine_in', 'visit', 'home'));
ALTER TABLE orders DROP CONSTRAINT orders_service_shape,
    ADD CONSTRAINT orders_service_shape CHECK (
        (kind = 'service') = (service_type IN ('visit', 'home'))
        AND (kind = 'service') = (service_status IS NOT NULL AND starts_at IS NOT NULL AND ends_at IS NOT NULL)
        AND (kind = 'service' OR order_type <> 'walk_in')
        AND (kind = 'goods' OR (order_type IN ('mall', 'web', 'staff', 'walk_in')
            AND acceptance_status = CASE WHEN service_status IN ('cancelled', 'no_show') THEN 'cancelled' ELSE 'accepted' END
            AND packing_status = 'none' AND fulfillment_status = 'none'))
        -- 到店的服务单没有上门费
        AND (service_type <> 'visit' OR delivery_fee = 0)
        AND (service_type <> 'home' OR (dest_lat IS NOT NULL AND dest_lng IS NOT NULL AND order_type <> 'walk_in'))
    );

-- 路程（trip）：上门单每位服务人员前后各一段。两段路程可以重叠（上一家到
-- 下一家只走一次），路程和做服务、收尾、锁定不能重叠。
ALTER TABLE service_busy DROP CONSTRAINT service_busy_kind_check,
    ADD CONSTRAINT service_busy_kind_check CHECK (kind IN ('do', 'tidy', 'stay', 'lock', 'trip'));
ALTER TABLE service_busy ADD COLUMN trip SMALLINT GENERATED ALWAYS AS (CASE WHEN kind = 'trip' THEN 1 ELSE 0 END) STORED;
ALTER TABLE service_busy DROP CONSTRAINT service_busy_staff,
    ADD CONSTRAINT service_busy_staff EXCLUDE USING gist (staff_id WITH =, during WITH &&)
        WHERE (staff_id IS NOT NULL AND NOT forced AND kind <> 'trip'),
    ADD CONSTRAINT service_busy_staff_trip EXCLUDE USING gist (staff_id WITH =, during WITH &&, trip WITH <>)
        WHERE (staff_id IS NOT NULL AND NOT forced);

-- 上门的四次打卡：每单每位服务人员一行（开始、结束记在服务行上）
CREATE TABLE service_trips (
    order_id    BIGINT NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    staff_id    BIGINT NOT NULL REFERENCES service_staff(id) ON DELETE CASCADE,
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    departed_at TIMESTAMPTZ,
    arrived_at  TIMESTAMPTZ,
    -- 到达时手机给的位置和离地址多少米
    arrived_lat DOUBLE PRECISION,
    arrived_lng DOUBLE PRECISION,
    arrived_m   INT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (order_id, staff_id),
    CHECK (arrived_at IS NULL OR departed_at IS NOT NULL)
);
CREATE INDEX service_trips_branch ON service_trips (branch_id, departed_at);

-- 一键求助：服务人员或顾客按的，带订单和位置，店主和平台都看得到
CREATE TABLE service_help (
    id          BIGSERIAL PRIMARY KEY,
    order_id    BIGINT NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    side        TEXT NOT NULL CHECK (side IN ('staff', 'customer')),
    staff_id    BIGINT REFERENCES service_staff(id) ON DELETE SET NULL,
    lat         DOUBLE PRECISION,
    lng         DOUBLE PRECISION,
    note        TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- 店里或平台处理了（谁、什么时候、写了什么）
    handled_at  TIMESTAMPTZ,
    handled_by  TEXT NOT NULL DEFAULT '' CHECK (handled_by IN ('', 'store', 'platform')),
    handle_note TEXT NOT NULL DEFAULT '' CHECK (length(handle_note) <= 200)
);
CREATE INDEX service_help_open ON service_help (created_at) WHERE handled_at IS NULL;
CREATE INDEX service_help_branch ON service_help (branch_id, created_at DESC);

-- 上门单的顾客和服务人员用“顾客联系骑手”那套会话（出发时打开）；
-- 服务单结束（付完、取消、没来）会话跟着结束
-- +goose StatementBegin
CREATE FUNCTION service_thread_end() RETURNS trigger AS $$
BEGIN
    IF NEW.kind = 'service' AND NEW.service_status IN ('done', 'cancelled', 'no_show')
        AND OLD.service_status IS DISTINCT FROM NEW.service_status THEN
        UPDATE rider_threads SET ended_at = now() WHERE order_id = NEW.id AND ended_at IS NULL;
        IF FOUND THEN
            INSERT INTO rider_messages (order_id, sender, kind, body) VALUES (NEW.id, 'system', 'event', 'ended');
        END IF;
    END IF;
    RETURN NEW;
END
$$ LANGUAGE plpgsql;
-- +goose StatementEnd
CREATE TRIGGER orders_service_thread_end AFTER UPDATE OF service_status ON orders
    FOR EACH ROW EXECUTE FUNCTION service_thread_end();

-- +goose Down
-- Orders served at home are in the books: once there are any, this cannot
-- be undone (review 5b80f72 M3-7, as 00173).
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM orders WHERE service_type = 'home') THEN
        RAISE EXCEPTION '00171 cannot be undone: there are orders served at home; restore the backup taken before upgrading';
    END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER orders_service_thread_end ON orders;
DROP FUNCTION service_thread_end();
DROP TABLE service_help;
DROP TABLE service_trips;
DELETE FROM service_busy WHERE kind = 'trip';
ALTER TABLE service_busy DROP CONSTRAINT service_busy_staff_trip, DROP CONSTRAINT service_busy_staff,
    ADD CONSTRAINT service_busy_staff EXCLUDE USING gist (staff_id WITH =, during WITH &&) WHERE (staff_id IS NOT NULL AND NOT forced);
ALTER TABLE service_busy DROP COLUMN trip;
ALTER TABLE service_busy DROP CONSTRAINT service_busy_kind_check,
    ADD CONSTRAINT service_busy_kind_check CHECK (kind IN ('do', 'tidy', 'stay', 'lock'));
DELETE FROM orders WHERE service_type = 'home';
DELETE FROM promotion_items WHERE promotion_id IN (SELECT id FROM promotions WHERE scope = 'service' AND kind = 'free_delivery');
DELETE FROM promotion_redemptions WHERE promotion_id IN (SELECT id FROM promotions WHERE scope = 'service' AND kind = 'free_delivery');
UPDATE orders SET promotion_id = NULL WHERE promotion_id IN (SELECT id FROM promotions WHERE scope = 'service' AND kind = 'free_delivery');
DELETE FROM promotions WHERE scope = 'service' AND kind = 'free_delivery';
ALTER TABLE promotions DROP CONSTRAINT promotions_dine_kind,
    ADD CONSTRAINT promotions_dine_kind CHECK (scope = 'delivery'
        OR (kind <> 'free_delivery' AND (scope = 'service' OR per_phone_limit IS NULL)));
ALTER TABLE orders DROP CONSTRAINT orders_service_shape,
    ADD CONSTRAINT orders_service_shape CHECK (
        (kind = 'service') = (service_type = 'visit')
        AND (kind = 'service') = (service_status IS NOT NULL AND starts_at IS NOT NULL AND ends_at IS NOT NULL)
        AND (kind = 'service' OR order_type <> 'walk_in')
        AND (kind = 'goods' OR (order_type IN ('mall', 'web', 'staff', 'walk_in')
            AND acceptance_status = CASE WHEN service_status IN ('cancelled', 'no_show') THEN 'cancelled' ELSE 'accepted' END
            AND packing_status = 'none' AND fulfillment_status = 'none'))
    );
ALTER TABLE orders DROP CONSTRAINT orders_service_type_check,
    ADD CONSTRAINT orders_service_type_check CHECK (service_type IN ('delivery', 'pickup', 'dine_in', 'visit'));
ALTER TABLE menu_items DROP COLUMN svc_where;
ALTER TABLE service_staff DROP COLUMN home_ok;
DROP TABLE home_countries;
DROP INDEX branches_home_review;
ALTER TABLE branches DROP COLUMN home_review, DROP COLUMN home_review_note, DROP COLUMN home_asked_at,
    DROP COLUMN home_reviewed_at;
UPDATE branches SET service_modes = array_remove(service_modes, 'home');
ALTER TABLE branches DROP CONSTRAINT branches_service_modes_check,
    ADD CONSTRAINT branches_service_modes_check CHECK (service_modes <@ ARRAY['delivery', 'pickup', 'dine_in', 'visit', 'hire']
        AND (NOT 'hire' = ANY (service_modes) OR service_modes = ARRAY['hire']));
