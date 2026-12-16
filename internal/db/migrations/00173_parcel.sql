-- +goose Up
-- 快递集运第一批：集运核心（docs/PARCEL_DESIGN.md 第 11.1、12 节）。
-- 经营方式加“集运”（parcel）；集运单是订单的第三种 kind = 'parcel'，
-- 编号 P- + 门店流水；运费、附加费、增值服务、仓储超期、保价都是系统行
-- （line_kind = 'fee'），计算过程存在行上（fee_calc），计价引擎不加阶段；
-- 上门费是订单的配送费。国内仓属于商家，几家门店共用；线路、增值服务、
-- 自提点、包裹、集运单、箱、批次、轨迹按门店。

-- ---- 经营方式和门店设置 ----
ALTER TABLE branches DROP CONSTRAINT branches_service_modes_check,
    ADD CONSTRAINT branches_service_modes_check CHECK (service_modes <@ ARRAY['delivery', 'pickup', 'dine_in', 'visit', 'home', 'parcel', 'hire']
        AND (NOT 'hire' = ANY (service_modes) OR service_modes = ARRAY['hire']));
-- 免费存几天、超期每天多少、最长存几天、报价有效天数、人民币换算、到付开关、满几件才能申请
ALTER TABLE branches ADD COLUMN parcel_settings JSONB NOT NULL DEFAULT '{}';

-- 到付只给店里开了的会员（Q9）
ALTER TABLE store_members ADD COLUMN parcel_cod BOOLEAN NOT NULL DEFAULT false;

-- ---- 订单的第三种：集运单 ----
ALTER TABLE orders DROP CONSTRAINT orders_kind_check,
    ADD CONSTRAINT orders_kind_check CHECK (kind IN ('goods', 'service', 'parcel'));
-- 服务单的形状只管服务单（原来写的是 kind = 'goods' OR ...）
ALTER TABLE orders DROP CONSTRAINT orders_service_shape,
    ADD CONSTRAINT orders_service_shape CHECK (
        (kind = 'service') = (service_type IN ('visit', 'home'))
        AND (kind = 'service') = (service_status IS NOT NULL AND starts_at IS NOT NULL AND ends_at IS NOT NULL)
        AND (kind = 'service' OR order_type <> 'walk_in')
        AND (kind <> 'service' OR (order_type IN ('mall', 'web', 'staff', 'walk_in')
            AND acceptance_status = CASE WHEN service_status IN ('cancelled', 'no_show') THEN 'cancelled' ELSE 'accepted' END
            AND packing_status = 'none' AND fulfillment_status = 'none'))
        AND (service_type <> 'visit' OR delivery_fee = 0)
        AND (service_type <> 'home' OR (dest_lat IS NOT NULL AND dest_lng IS NOT NULL AND order_type <> 'walk_in'))
    );
-- JY11：集运单到自提点取或者送货上门；没有包装费、服务费、桌台；自提没有上门费
ALTER TABLE orders ADD CONSTRAINT orders_parcel_shape CHECK (kind <> 'parcel' OR (
    service_type IN ('pickup', 'delivery') AND order_type IN ('mall', 'web', 'staff')
    AND packaging_fee = 0 AND service_charge = 0 AND service_charge_bp = 0 AND session_id IS NULL
    AND (service_type <> 'pickup' OR delivery_fee = 0)));

-- 系统行的种类和计算过程（计费重量、用的价目、天数、申报价值），验算按它重算
ALTER TABLE order_items
    ADD COLUMN fee_kind TEXT NOT NULL DEFAULT '' CHECK (fee_kind IN ('', 'freight', 'over', 'fixed', 'extra', 'storage', 'insurance')),
    ADD COLUMN fee_calc JSONB,
    ADD CONSTRAINT order_items_fee_kind CHECK (fee_kind = '' OR line_kind = 'fee');

-- K1：商品订单只有商品行；集运单只有系统行
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION order_items_kind_fits() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE k TEXT;
BEGIN
    SELECT kind INTO k FROM orders WHERE id = NEW.order_id;
    IF NEW.line_kind <> 'goods' AND k NOT IN ('service', 'parcel') THEN
        RAISE EXCEPTION 'a goods order holds goods only (order %)', NEW.order_id USING ERRCODE = 'check_violation';
    END IF;
    IF k = 'parcel' AND NEW.line_kind <> 'fee' THEN
        RAISE EXCEPTION 'a parcel order holds fees only (order %)', NEW.order_id USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- JY10：集运活动（满减、打折、免上门费），可以限线路；券的适用订单加“集运单”
ALTER TABLE promotions DROP CONSTRAINT promotions_scope_check,
    ADD CONSTRAINT promotions_scope_check CHECK (scope IN ('delivery', 'dine_in', 'service', 'parcel'));
ALTER TABLE promotions DROP CONSTRAINT promotions_dine_kind,
    ADD CONSTRAINT promotions_dine_kind CHECK (scope IN ('delivery', 'service', 'parcel')
        OR (kind <> 'free_delivery' AND per_phone_limit IS NULL));
ALTER TABLE promotions ADD COLUMN parcel_lines BIGINT[] NOT NULL DEFAULT '{}',
    ADD CONSTRAINT promotions_parcel_lines CHECK (scope = 'parcel' OR parcel_lines = '{}');
ALTER TABLE coupon_batches DROP CONSTRAINT coupon_batches_order_kinds_check,
    ADD CONSTRAINT coupon_batches_order_kinds_check CHECK (cardinality(order_kinds) > 0
        AND order_kinds <@ ARRAY['goods', 'service', 'parcel']);

-- 岗位：仓库（在中国）、自提点（在目的国）
ALTER TABLE staff_posts DROP CONSTRAINT staff_posts_kind_check,
    ADD CONSTRAINT staff_posts_kind_check CHECK (kind IN ('station', 'packing', 'rider', 'warehouse', 'pickup_point'));

-- ---- 国内仓：属于商家，几家门店共用（Q5） ----
CREATE TABLE parcel_warehouses (
    id          BIGSERIAL PRIMARY KEY,
    merchant_id BIGINT NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    name        TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 30),
    -- 收件人格式，必须含唛头：{store} 商家名，{mark} 唛头
    contact     TEXT NOT NULL DEFAULT '{store} {mark}' CHECK (length(contact) <= 60 AND strpos(contact, '{mark}') > 0),
    phone       TEXT NOT NULL CHECK (length(phone) BETWEEN 3 AND 30),
    -- 省市区，详细地址（地址后面自动再放一遍唛头）
    region      TEXT NOT NULL CHECK (length(region) BETWEEN 1 AND 60),
    address     TEXT NOT NULL CHECK (length(address) BETWEEN 1 AND 200),
    postcode    TEXT NOT NULL DEFAULT '' CHECK (length(postcode) <= 12),
    timezone    TEXT NOT NULL DEFAULT 'Asia/Shanghai',
    active      BOOLEAN NOT NULL DEFAULT true,
    sort        INT NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX parcel_warehouses_merchant ON parcel_warehouses (merchant_id, sort, id);

-- ---- 线路和价格（docs/PARCEL_DESIGN.md 第 5.2 节） ----
CREATE TABLE parcel_lines (
    id           BIGSERIAL PRIMARY KEY,
    branch_id    BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    warehouse_id BIGINT NOT NULL REFERENCES parcel_warehouses(id),
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 30),
    name_en      TEXT NOT NULL DEFAULT '' CHECK (length(name_en) <= 60),
    mode         TEXT NOT NULL CHECK (mode IN ('air', 'sea', 'land', 'express')),
    days_min     SMALLINT NOT NULL CHECK (days_min BETWEEN 1 AND 120),
    days_max     SMALLINT NOT NULL CHECK (days_max BETWEEN 1 AND 180 AND days_max >= days_min),
    -- 每周哪几天出发（0 = 周日），出发前几天几点截单（仓库时区）
    depart_days  SMALLINT[] NOT NULL DEFAULT '{}' CHECK (depart_days <@ ARRAY[0, 1, 2, 3, 4, 5, 6]::SMALLINT[]),
    cutoff_days  SMALLINT NOT NULL DEFAULT 1 CHECK (cutoff_days BETWEEN 0 AND 7),
    cutoff_time  TEXT NOT NULL DEFAULT '18:00' CHECK (cutoff_time ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
    tax_included BOOLEAN NOT NULL DEFAULT false,
    customs      TEXT NOT NULL CHECK (length(customs) BETWEEN 2 AND 100),
    needs_id     BOOLEAN NOT NULL DEFAULT false,
    goods        TEXT[] NOT NULL DEFAULT '{general}' CHECK (cardinality(goods) > 0
        AND goods <@ ARRAY['general', 'battery', 'liquid', 'powder', 'food', 'bulky', 'brand', 'medicine']),
    -- 怎么算运费（pricing.LinePlan）：计费方式、除数、进位、最低、首重续重 / 阶梯 / 每立方、超限
    plan         JSONB NOT NULL,
    -- 每票固定费（清关操作费，可以 0）
    fixed_fee    BIGINT NOT NULL DEFAULT 0 CHECK (fixed_fee BETWEEN 0 AND 100000000),
    fixed_name   TEXT NOT NULL DEFAULT '' CHECK (length(fixed_name) <= 30),
    -- 保价费率（万分之几，0 = 不收保价）和最低保费；不保价丢件按运费几倍赔
    insure_bp    INT NOT NULL DEFAULT 0 CHECK (insure_bp BETWEEN 0 AND 3000),
    insure_min   BIGINT NOT NULL DEFAULT 0 CHECK (insure_min BETWEEN 0 AND 100000000),
    lost_times   SMALLINT NOT NULL DEFAULT 3 CHECK (lost_times BETWEEN 0 AND 20),
    active       BOOLEAN NOT NULL DEFAULT true,
    sort         INT NOT NULL DEFAULT 0,
    version      INT NOT NULL DEFAULT 1,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX parcel_lines_branch ON parcel_lines (branch_id, sort, id);

-- 增值服务：按票、按箱或按包裹收，可以只给某些线路
CREATE TABLE parcel_extras (
    id         BIGSERIAL PRIMARY KEY,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    name       TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 30),
    name_en    TEXT NOT NULL DEFAULT '' CHECK (length(name_en) <= 60),
    price      BIGINT NOT NULL CHECK (price BETWEEN 0 AND 100000000),
    per        TEXT NOT NULL CHECK (per IN ('order', 'box', 'parcel')),
    line_ids   BIGINT[] NOT NULL DEFAULT '{}',
    active     BOOLEAN NOT NULL DEFAULT true,
    sort       INT NOT NULL DEFAULT 0
);
CREATE INDEX parcel_extras_branch ON parcel_extras (branch_id, sort, id);

-- 目的国的自提点
CREATE TABLE parcel_points (
    id         BIGSERIAL PRIMARY KEY,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    name       TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 30),
    address    TEXT NOT NULL CHECK (length(address) BETWEEN 1 AND 200),
    lat        DOUBLE PRECISION,
    lng        DOUBLE PRECISION,
    hours      TEXT NOT NULL DEFAULT '' CHECK (length(hours) <= 60),
    phone      TEXT NOT NULL DEFAULT '' CHECK (length(phone) <= 30),
    -- 免费保管几天
    keep_days  SMALLINT NOT NULL DEFAULT 7 CHECK (keep_days BETWEEN 1 AND 60),
    active     BOOLEAN NOT NULL DEFAULT true,
    sort       INT NOT NULL DEFAULT 0,
    CHECK ((lat IS NULL) = (lng IS NULL))
);
CREATE INDEX parcel_points_branch ON parcel_points (branch_id, sort, id);

-- ---- 出货批次：同一线路、同一天一起走的箱子 ----
CREATE TABLE parcel_batches (
    id          BIGSERIAL PRIMARY KEY,
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    line_id     BIGINT NOT NULL REFERENCES parcel_lines(id),
    no          TEXT NOT NULL CHECK (length(no) BETWEEN 1 AND 30),
    depart_on   DATE NOT NULL,
    -- 主单号 / 提单号、航班 / 船名：只给店里看
    carrier     TEXT NOT NULL DEFAULT '' CHECK (length(carrier) <= 100),
    status      TEXT NOT NULL DEFAULT 'loading' CHECK (status IN ('loading', 'departed', 'arrived')),
    created_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    departed_at TIMESTAMPTZ,
    arrived_at  TIMESTAMPTZ,
    UNIQUE (branch_id, no)
);
CREATE INDEX parcel_batches_branch ON parcel_batches (branch_id, created_at DESC);

-- ---- 集运单：订单 kind = 'parcel' 的另一半 ----
CREATE TABLE parcel_shipments (
    order_id      BIGINT PRIMARY KEY REFERENCES orders(id) ON DELETE CASCADE,
    branch_id     BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    member_id     BIGINT NOT NULL REFERENCES store_members(id),
    line_id       BIGINT NOT NULL REFERENCES parcel_lines(id),
    -- 报价时的线路（JY9）：名称、方式、价目、固定费、保价，之后线路改价不影响
    line_snap     JSONB,
    -- 待打包 → 待付款 → 待出库 → 已出库 → 已到达（之后看订单：待取件、派送中、已签收）；已取消
    status        TEXT NOT NULL DEFAULT 'requested' CHECK (status IN ('requested', 'quoted', 'ready', 'departed', 'arrived', 'cancelled')),
    point_id      BIGINT REFERENCES parcel_points(id),
    -- 顾客要的增值服务 [{id, name, price, per, qty, done}]：打包台打了勾的才收
    extras        JSONB NOT NULL DEFAULT '[]',
    insure        BOOLEAN NOT NULL DEFAULT false,
    -- 申报：人民币分（顾客填的合计）
    declared_cny  BIGINT NOT NULL DEFAULT 0 CHECK (declared_cny >= 0),
    note          TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 300),
    requested_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- 仓储算到哪天（仓库时区）：申请那天；过期重新报价改成那天（JY7）
    storage_to    DATE NOT NULL,
    quoted_at     TIMESTAMPTZ,
    quote_until   TIMESTAMPTZ,
    -- 付了或者确认到付：从此不改价（JY9）
    committed_at  TIMESTAMPTZ,
    -- 顾客说“我已转账”：{channel_id, method, note, at}，等店里确认
    pay_claim     JSONB,
    packed_by     BIGINT REFERENCES users(id) ON DELETE SET NULL,
    packed_at     TIMESTAMPTZ,
    batch_id      BIGINT REFERENCES parcel_batches(id),
    departed_at   TIMESTAMPTZ,
    arrived_at    TIMESTAMPTZ,
    -- 到自提点的取件码（6 位）
    pickup_code   TEXT NOT NULL DEFAULT '' CHECK (pickup_code = '' OR pickup_code ~ '^[0-9]{6}$'),
    -- 商家用第三方快递送的单号和查询链接
    last_mile     TEXT NOT NULL DEFAULT '' CHECK (length(last_mile) <= 60),
    last_mile_url TEXT NOT NULL DEFAULT '' CHECK (length(last_mile_url) <= 300),
    CHECK (status = 'requested' OR status = 'cancelled' OR line_snap IS NOT NULL)
);
CREATE INDEX parcel_shipments_branch ON parcel_shipments (branch_id, status, requested_at);
CREATE INDEX parcel_shipments_member ON parcel_shipments (member_id, requested_at DESC);
CREATE INDEX parcel_shipments_batch ON parcel_shipments (batch_id) WHERE batch_id IS NOT NULL;

-- 箱：打包台量的重量和尺寸，算出来的体积重和计费重量
CREATE TABLE parcel_boxes (
    id         BIGSERIAL PRIMARY KEY,
    order_id   BIGINT NOT NULL REFERENCES parcel_shipments(order_id) ON DELETE CASCADE,
    no         SMALLINT NOT NULL CHECK (no BETWEEN 1 AND 200),
    weight_g   INT NOT NULL CHECK (weight_g > 0),
    l          SMALLINT NOT NULL CHECK (l > 0),
    w          SMALLINT NOT NULL CHECK (w > 0),
    h          SMALLINT NOT NULL CHECK (h > 0),
    volume_g   INT NOT NULL CHECK (volume_g >= 0),
    charge_g   INT NOT NULL CHECK (charge_g > 0),
    over       BOOLEAN NOT NULL DEFAULT false,
    -- 扫进批次、到目的国扫到、上了哪个货架
    loaded_at  TIMESTAMPTZ,
    arrived_at TIMESTAMPTZ,
    shelf      TEXT NOT NULL DEFAULT '' CHECK (length(shelf) <= 20),
    UNIQUE (order_id, no)
);

-- ---- 包裹：顾客寄进仓库的一个国内快递 ----
CREATE TABLE parcels (
    id           BIGSERIAL PRIMARY KEY,
    branch_id    BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    warehouse_id BIGINT REFERENCES parcel_warehouses(id),
    -- 空 = 无主
    member_id    BIGINT REFERENCES store_members(id),
    courier      TEXT NOT NULL DEFAULT '' CHECK (length(courier) <= 30),
    tracking     TEXT NOT NULL CHECK (tracking ~ '^[A-Za-z0-9-]{6,40}$'),
    status       TEXT NOT NULL CHECK (status IN ('forecast', 'stored', 'problem', 'packing', 'shipped', 'returned', 'disposed')),
    problem      TEXT NOT NULL DEFAULT '' CHECK (problem IN ('', 'banned', 'damaged', 'missing', 'mismatch', 'confirm')),
    problem_note TEXT NOT NULL DEFAULT '' CHECK (length(problem_note) <= 200),
    goods        TEXT NOT NULL DEFAULT '' CHECK (length(goods) <= 60),
    goods_en     TEXT NOT NULL DEFAULT '' CHECK (length(goods_en) <= 120),
    qty          INT NOT NULL DEFAULT 1 CHECK (qty BETWEEN 1 AND 9999),
    goods_type   TEXT NOT NULL DEFAULT 'general' CHECK (goods_type IN ('general', 'battery', 'liquid', 'powder', 'food', 'bulky', 'brand', 'medicine')),
    -- 价值，人民币分（申报和保价用）
    value_cny    BIGINT NOT NULL DEFAULT 0 CHECK (value_cny BETWEEN 0 AND 10000000000),
    note         TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    -- 顾客要开箱拍照
    want_photo   BOOLEAN NOT NULL DEFAULT false,
    forecast_at  TIMESTAMPTZ,
    stored_at    TIMESTAMPTZ,
    stored_by    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    weight_g     INT CHECK (weight_g BETWEEN 1 AND 10000000),
    l            SMALLINT CHECK (l > 0),
    w            SMALLINT CHECK (w > 0),
    h            SMALLINT CHECK (h > 0),
    shelf        TEXT NOT NULL DEFAULT '' CHECK (length(shelf) <= 20),
    shipment_id  BIGINT REFERENCES parcel_shipments(order_id) ON DELETE SET NULL,
    -- 无主包裹的认领：哪位会员、什么时候（店员确认后归到他名下，Q22）
    claim_member_id BIGINT REFERENCES store_members(id) ON DELETE SET NULL,
    claim_at     TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (branch_id, tracking),
    CHECK (status = 'forecast' OR stored_at IS NOT NULL),
    CHECK (status <> 'forecast' OR member_id IS NOT NULL),
    CHECK (status NOT IN ('packing', 'shipped') OR (shipment_id IS NOT NULL AND member_id IS NOT NULL)),
    CHECK (status = 'forecast' OR weight_g IS NOT NULL)
);
CREATE INDEX parcels_member ON parcels (member_id, status) WHERE member_id IS NOT NULL;
CREATE INDEX parcels_unknown ON parcels (branch_id, stored_at) WHERE member_id IS NULL;
CREATE INDEX parcels_shipment ON parcels (shipment_id) WHERE shipment_id IS NOT NULL;
CREATE INDEX parcels_branch_status ON parcels (branch_id, status, stored_at);

-- 照片：入库外观、开箱、打包、认领截图（店里的员工和包裹的顾客能看）
CREATE TABLE parcel_photos (
    id         BIGSERIAL PRIMARY KEY,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    parcel_id  BIGINT REFERENCES parcels(id) ON DELETE CASCADE,
    box_id     BIGINT REFERENCES parcel_boxes(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL CHECK (kind IN ('outside', 'open', 'box', 'claim')),
    image      BYTEA,
    object     TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((image IS NULL) <> (object IS NULL)),
    CHECK (num_nonnulls(parcel_id, box_id) = 1),
    CHECK ((kind = 'box') = (box_id IS NOT NULL))
);
CREATE INDEX parcel_photos_parcel ON parcel_photos (parcel_id, id) WHERE parcel_id IS NOT NULL;
CREATE INDEX parcel_photos_box ON parcel_photos (box_id, id) WHERE box_id IS NOT NULL;

-- ---- 轨迹：包裹、集运单或整个批次上的一条 ----
CREATE TABLE parcel_events (
    id         BIGSERIAL PRIMARY KEY,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    parcel_id  BIGINT REFERENCES parcels(id) ON DELETE CASCADE,
    order_id   BIGINT REFERENCES parcel_shipments(order_id) ON DELETE CASCADE,
    batch_id   BIGINT REFERENCES parcel_batches(id) ON DELETE CASCADE,
    node       TEXT NOT NULL CHECK (node IN ('forecast', 'stored', 'problem', 'requested', 'packed', 'paid', 'departed',
        'flight', 'sailed', 'port', 'customs', 'cleared', 'dest', 'at_point', 'delivering', 'done', 'cancelled', 'note')),
    at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    note       TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    created_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (num_nonnulls(parcel_id, order_id, batch_id) = 1)
);
CREATE INDEX parcel_events_order ON parcel_events (order_id, at) WHERE order_id IS NOT NULL;
CREATE INDEX parcel_events_batch ON parcel_events (batch_id, at) WHERE batch_id IS NOT NULL;
CREATE INDEX parcel_events_parcel ON parcel_events (parcel_id, at) WHERE parcel_id IS NOT NULL;

-- +goose Down
-- Parcel orders are in the books (their batches, payments, the wallet's
-- journal, which is only added to): once there are any, this cannot be
-- undone, as 00239 and 00241 say (review 5b80f72 M3-7).
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM orders WHERE kind = 'parcel') THEN
        RAISE EXCEPTION '00173 cannot be undone: there are parcel orders; restore the backup taken before upgrading';
    END IF;
END $$;
-- +goose StatementEnd
DROP TABLE parcel_events;
DROP TABLE parcel_photos;
DROP TABLE parcels;
DROP TABLE parcel_boxes;
DROP TABLE parcel_shipments;
DROP TABLE parcel_batches;
DROP TABLE parcel_points;
DROP TABLE parcel_extras;
DROP TABLE parcel_lines;
DROP TABLE parcel_warehouses;
DELETE FROM staff_posts WHERE kind IN ('warehouse', 'pickup_point');
ALTER TABLE staff_posts DROP CONSTRAINT staff_posts_kind_check,
    ADD CONSTRAINT staff_posts_kind_check CHECK (kind IN ('station', 'packing', 'rider'));
-- in one statement: a batch of parcels only would be empty in between,
-- which the check refuses (review 5b80f72 M2-5)
UPDATE coupon_batches SET order_kinds = CASE WHEN order_kinds = '{parcel}' THEN '{goods}' ELSE array_remove(order_kinds, 'parcel') END
    WHERE 'parcel' = ANY(order_kinds);
ALTER TABLE coupon_batches DROP CONSTRAINT coupon_batches_order_kinds_check,
    ADD CONSTRAINT coupon_batches_order_kinds_check CHECK (cardinality(order_kinds) > 0 AND order_kinds <@ ARRAY['goods', 'service']);
DELETE FROM orders WHERE kind = 'parcel';
DELETE FROM promotion_items WHERE promotion_id IN (SELECT id FROM promotions WHERE scope = 'parcel');
DELETE FROM promotion_redemptions WHERE promotion_id IN (SELECT id FROM promotions WHERE scope = 'parcel');
UPDATE orders SET promotion_id = NULL WHERE promotion_id IN (SELECT id FROM promotions WHERE scope = 'parcel');
DELETE FROM promotions WHERE scope = 'parcel';
ALTER TABLE promotions DROP CONSTRAINT promotions_parcel_lines, DROP COLUMN parcel_lines;
ALTER TABLE promotions DROP CONSTRAINT promotions_dine_kind,
    ADD CONSTRAINT promotions_dine_kind CHECK (scope IN ('delivery', 'service')
        OR (kind <> 'free_delivery' AND per_phone_limit IS NULL));
ALTER TABLE promotions DROP CONSTRAINT promotions_scope_check,
    ADD CONSTRAINT promotions_scope_check CHECK (scope IN ('delivery', 'dine_in', 'service'));
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION order_items_kind_fits() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.line_kind <> 'goods' AND (SELECT kind FROM orders WHERE id = NEW.order_id) <> 'service' THEN
        RAISE EXCEPTION 'a goods order holds goods only (order %)', NEW.order_id USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
ALTER TABLE order_items DROP CONSTRAINT order_items_fee_kind, DROP COLUMN fee_calc, DROP COLUMN fee_kind;
ALTER TABLE orders DROP CONSTRAINT orders_parcel_shape;
ALTER TABLE orders DROP CONSTRAINT orders_service_shape,
    ADD CONSTRAINT orders_service_shape CHECK (
        (kind = 'service') = (service_type IN ('visit', 'home'))
        AND (kind = 'service') = (service_status IS NOT NULL AND starts_at IS NOT NULL AND ends_at IS NOT NULL)
        AND (kind = 'service' OR order_type <> 'walk_in')
        AND (kind = 'goods' OR (order_type IN ('mall', 'web', 'staff', 'walk_in')
            AND acceptance_status = CASE WHEN service_status IN ('cancelled', 'no_show') THEN 'cancelled' ELSE 'accepted' END
            AND packing_status = 'none' AND fulfillment_status = 'none'))
        AND (service_type <> 'visit' OR delivery_fee = 0)
        AND (service_type <> 'home' OR (dest_lat IS NOT NULL AND dest_lng IS NOT NULL AND order_type <> 'walk_in'))
    );
ALTER TABLE orders DROP CONSTRAINT orders_kind_check,
    ADD CONSTRAINT orders_kind_check CHECK (kind IN ('goods', 'service'));
ALTER TABLE store_members DROP COLUMN parcel_cod;
ALTER TABLE branches DROP COLUMN parcel_settings;
UPDATE branches SET service_modes = array_remove(service_modes, 'parcel');
ALTER TABLE branches DROP CONSTRAINT branches_service_modes_check,
    ADD CONSTRAINT branches_service_modes_check CHECK (service_modes <@ ARRAY['delivery', 'pickup', 'dine_in', 'visit', 'home', 'hire']
        AND (NOT 'hire' = ANY (service_modes) OR service_modes = ARRAY['hire']));
