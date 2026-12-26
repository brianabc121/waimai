-- +goose Up
-- 广场分类信息竞价推广第一批上（docs/LISTING_ADS_DESIGN.md §5–§7、§9.3、§9.4、§14，
-- 规则 TG63–TG104）：商家推房屋和黄页。同一套竞价引擎、同一本商家推广金：
-- 计划按频道分（一个品牌每个频道一个计划），推的是一条信息（一套房源、一条黄页），
-- 点击记在原来的 tg_clicks 上、整点合进原来那张 tg_charge（W74 不变，B-S100）。
-- 不加账户、不加凭证种类。个人推广金和推一推是第二批。

-- ---- plans by channel (TG78) ----
-- mall: the plan there was (附近的店, the search, 到店服务); homes, yp, jobs:
-- the channels of the plaza. One plan a brand (or head office brand) a
-- channel. items_mode: all its listings that may be promoted, or the ones
-- picked (tg_plan_items).
ALTER TABLE tg_plans
    ADD COLUMN channel    TEXT NOT NULL DEFAULT 'mall' CHECK (channel IN ('mall', 'homes', 'yp', 'jobs')),
    ADD COLUMN items_mode TEXT NOT NULL DEFAULT 'all' CHECK (items_mode IN ('all', 'picked'));
ALTER TABLE tg_plans DROP CONSTRAINT tg_plans_brand_id_key;
CREATE UNIQUE INDEX tg_plans_brand_channel ON tg_plans (brand_id, channel) WHERE brand_id IS NOT NULL;
DROP INDEX tg_plans_chain;
CREATE UNIQUE INDEX tg_plans_chain ON tg_plans (chain_brand_id, channel) WHERE chain_brand_id IS NOT NULL;

-- the listings a plan picked (只推选中的)
CREATE TABLE tg_plan_items (
    plan_id     BIGINT NOT NULL REFERENCES tg_plans(id) ON DELETE CASCADE,
    target_kind TEXT NOT NULL CHECK (target_kind IN ('house', 'yp', 'market', 'job')),
    target_id   BIGINT NOT NULL,
    PRIMARY KEY (plan_id, target_kind, target_id)
);

-- ---- the kinds of bids, clicks and shows ----
-- homes_rent, homes_sale, homes_biz: a homes plan's bid at each tab (租房、
-- 买房、商铺写字楼, TG78); yp, jobs: one bid; market: a person's (第二批).
-- A click's kind is its bid's; its term the words typed in a search ('' in
-- a list).
ALTER TABLE tg_bids DROP CONSTRAINT tg_bids_kind_check;
ALTER TABLE tg_bids ADD CONSTRAINT tg_bids_kind_check
    CHECK (kind IN ('nearby', 'search', 'services', 'homes_rent', 'homes_sale', 'homes_biz', 'yp', 'jobs', 'market'));
ALTER TABLE tg_clicks DROP CONSTRAINT tg_clicks_kind_check;
ALTER TABLE tg_clicks ADD CONSTRAINT tg_clicks_kind_check
    CHECK (kind IN ('nearby', 'search', 'services', 'homes_rent', 'homes_sale', 'homes_biz', 'yp', 'jobs', 'market'));
ALTER TABLE tg_shows DROP CONSTRAINT tg_shows_kind_check;
ALTER TABLE tg_shows ADD CONSTRAINT tg_shows_kind_check
    CHECK (kind IN ('nearby', 'search', 'services', 'homes_rent', 'homes_sale', 'homes_biz', 'yp', 'jobs', 'market'));
ALTER TABLE tg_reports DROP CONSTRAINT tg_reports_kind_check;
ALTER TABLE tg_reports ADD CONSTRAINT tg_reports_kind_check
    CHECK (kind IN ('nearby', 'search', 'services', 'homes_rent', 'homes_sale', 'homes_biz', 'yp', 'jobs', 'market'));

-- a click on a listing's ad (TG90): which channel and which listing; the
-- mall's have none
ALTER TABLE tg_clicks
    ADD COLUMN channel     TEXT NOT NULL DEFAULT 'mall' CHECK (channel IN ('mall', 'homes', 'yp', 'jobs', 'market')),
    ADD COLUMN target_kind TEXT NOT NULL DEFAULT '' CHECK (target_kind IN ('', 'house', 'yp', 'market', 'job')),
    ADD COLUMN target_id   BIGINT,
    ADD CONSTRAINT tg_clicks_target CHECK ((channel = 'mall') = (target_kind = '') AND (target_kind = '') = (target_id IS NULL));
CREATE INDEX tg_clicks_target ON tg_clicks (target_kind, target_id, created_at) WHERE target_id IS NOT NULL;
CREATE INDEX tg_clicks_target_viewer ON tg_clicks (viewer, target_kind, target_id, created_at) WHERE target_id IS NOT NULL;

-- a listing's ad seen on the screen, a day (its numbers and C, TG85)
CREATE TABLE tg_item_shows (
    target_kind TEXT NOT NULL CHECK (target_kind IN ('house', 'yp', 'market', 'job')),
    target_id   BIGINT NOT NULL,
    day         DATE NOT NULL,
    shows       INT NOT NULL DEFAULT 0 CHECK (shows >= 0),
    PRIMARY KEY (target_kind, target_id, day)
);
-- a listing's C (TG85): its clicks and shows in the channel's places for
-- ads in the last 14 days against its city's, worked out once a day like
-- the plans' (tg_rates)
CREATE TABLE tg_item_rates (
    target_kind TEXT NOT NULL CHECK (target_kind IN ('house', 'yp', 'market', 'job')),
    target_id   BIGINT NOT NULL,
    clicks      BIGINT NOT NULL CHECK (clicks >= 0),
    shows       BIGINT NOT NULL CHECK (shows >= 0),
    city_clicks BIGINT NOT NULL CHECK (city_clicks >= 0),
    city_shows  BIGINT NOT NULL CHECK (city_shows >= 0),
    c           INT NOT NULL CHECK (c BETWEEN 80 AND 120),
    day         DATE NOT NULL,
    PRIMARY KEY (target_kind, target_id)
);

-- ---- the platform's switches and floors by channel (TG73, TG79, Q9) ----
-- a channel shows ads only where it is on: the platform's switch and the
-- country's for the channel (off until the platform turns it on)
CREATE TABLE tg_channels (
    country_code TEXT NOT NULL CHECK (country_code ~ '^[A-Z]{2}$'),
    channel      TEXT NOT NULL CHECK (channel IN ('homes', 'yp', 'jobs', 'market')),
    enabled      BOOLEAN NOT NULL DEFAULT false,
    updated_by   BIGINT,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (country_code, channel)
);
-- a channel's floor (one a channel: a homes plan's three bids are all at
-- the homes floor) and a store's least budget a day
ALTER TABLE tg_floors DROP CONSTRAINT tg_floors_kind_check;
ALTER TABLE tg_floors ADD CONSTRAINT tg_floors_kind_check
    CHECK (kind IN ('nearby', 'search', 'services', 'homes', 'yp', 'jobs', 'market'));
-- the Philippines to begin with (Q9): ₱2.00 a click at homes, ₱1.00 at the
-- directory and the jobs, ₱0.50 at 二手 (people only, ₱20.00 a day the
-- least); a store's day ₱50.00 the least
INSERT INTO tg_floors (country_code, kind, currency, floor, min_daily, starts_at, note) VALUES
    ('PH', 'homes', 'PHP', 200, 5000, now(), '初始'),
    ('PH', 'yp', 'PHP', 100, 5000, now(), '初始'),
    ('PH', 'jobs', 'PHP', 100, 5000, now(), '初始'),
    ('PH', 'market', 'PHP', 50, 2000, now(), '初始');

-- ---- which categories may be promoted (§6.3, §6.4) ----
-- ok; review (推广先审: the platform looks at a license first, TG75); no
-- (may not be promoted); none (不出广告: not a business)
CREATE TABLE tg_cat_rules (
    channel     TEXT NOT NULL CHECK (channel IN ('yp', 'market')),
    category_id BIGINT NOT NULL,
    rule        TEXT NOT NULL CHECK (rule IN ('ok', 'review', 'no', 'none')),
    note        TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    updated_by  BIGINT,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (channel, category_id)
);
-- the directory's defaults (§6.3): money changers and remittance, loans,
-- betting may not; visas, clinics and dentists, Chinese medicine, lawyers,
-- study abroad are looked at first; embassies and government offices are
-- not businesses. The others may (no row).
INSERT INTO tg_cat_rules (channel, category_id, rule, note)
    SELECT 'yp', c.id, v.rule, v.note FROM yp_categories c JOIN (VALUES
        ('remittance', 'no', '汇款换汇要政府执照，骗局多'),
        ('visa', 'review', '签证移民：先看公司登记和代理资格证明'),
        ('clinic', 'review', '医疗：先看执业许可'),
        ('dentist', 'review', '牙科：先看执业许可'),
        ('tcm', 'review', '中医：先看执业许可'),
        ('lawyer', 'review', '法律：先看律师执照'),
        ('study-abroad', 'review', '留学：先看登记证明'),
        ('embassy', 'none', '不是生意'),
        ('government', 'none', '不是生意')
    ) v(slug, rule, note) ON v.slug = c.slug
    ON CONFLICT DO NOTHING;

-- 推广先审 (§6.3, §9.4): a listing of a category looked at first, its
-- promoter's license or registration; the platform passes it for a year
-- or sends it back with why
CREATE TABLE tg_item_reviews (
    id          BIGSERIAL PRIMARY KEY,
    target_kind TEXT NOT NULL CHECK (target_kind IN ('yp', 'house', 'market', 'job')),
    target_id   BIGINT NOT NULL,
    merchant_id BIGINT REFERENCES merchants(id),
    branch_id   BIGINT REFERENCES branches(id),
    customer_id BIGINT REFERENCES customers(id),
    files       JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(files) = 'array'),
    note        TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    status      TEXT NOT NULL DEFAULT 'asked' CHECK (status IN ('asked', 'ok', 'refused')),
    answer      TEXT NOT NULL DEFAULT '' CHECK (char_length(answer) <= 200),
    ok_until    TIMESTAMPTZ,
    asked_by    BIGINT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    decided_by  BIGINT REFERENCES users(id),
    decided_at  TIMESTAMPTZ,
    CONSTRAINT tg_item_reviews_whose CHECK (num_nonnulls(merchant_id, customer_id) = 1 AND (merchant_id IS NULL) = (branch_id IS NULL)),
    CONSTRAINT tg_item_reviews_decided CHECK ((status = 'asked') = (decided_at IS NULL) AND (status <> 'refused' OR answer <> '')
        AND (status = 'ok') = (ok_until IS NOT NULL))
);
CREATE INDEX tg_item_reviews_item ON tg_item_reviews (target_kind, target_id, id DESC);
CREATE INDEX tg_item_reviews_asked ON tg_item_reviews (created_at) WHERE status = 'asked';

-- +goose Down
DROP TABLE tg_item_reviews;
DROP TABLE tg_cat_rules;
DELETE FROM tg_floors WHERE kind IN ('homes', 'yp', 'jobs', 'market');
ALTER TABLE tg_floors DROP CONSTRAINT tg_floors_kind_check;
ALTER TABLE tg_floors ADD CONSTRAINT tg_floors_kind_check CHECK (kind IN ('nearby', 'search', 'services'));
DROP TABLE tg_channels;
DROP TABLE tg_item_rates;
DROP TABLE tg_item_shows;
DROP INDEX tg_clicks_target_viewer;
DROP INDEX tg_clicks_target;
DELETE FROM tg_appeals WHERE click_id IN (SELECT id FROM tg_clicks WHERE channel <> 'mall');
DELETE FROM tg_clicks WHERE channel <> 'mall';
ALTER TABLE tg_clicks DROP CONSTRAINT tg_clicks_target, DROP COLUMN target_id, DROP COLUMN target_kind, DROP COLUMN channel;
DELETE FROM tg_reports WHERE kind NOT IN ('nearby', 'search', 'services');
ALTER TABLE tg_reports DROP CONSTRAINT tg_reports_kind_check;
ALTER TABLE tg_reports ADD CONSTRAINT tg_reports_kind_check CHECK (kind IN ('nearby', 'search', 'services'));
DELETE FROM tg_shows WHERE kind NOT IN ('nearby', 'search', 'services');
ALTER TABLE tg_shows DROP CONSTRAINT tg_shows_kind_check;
ALTER TABLE tg_shows ADD CONSTRAINT tg_shows_kind_check CHECK (kind IN ('nearby', 'search', 'services'));
ALTER TABLE tg_clicks DROP CONSTRAINT tg_clicks_kind_check;
ALTER TABLE tg_clicks ADD CONSTRAINT tg_clicks_kind_check CHECK (kind IN ('nearby', 'search', 'services'));
DELETE FROM tg_bids WHERE kind NOT IN ('nearby', 'search', 'services');
ALTER TABLE tg_bids DROP CONSTRAINT tg_bids_kind_check;
ALTER TABLE tg_bids ADD CONSTRAINT tg_bids_kind_check CHECK (kind IN ('nearby', 'search', 'services'));
DROP TABLE tg_plan_items;
DELETE FROM tg_day_spend WHERE plan_id IN (SELECT id FROM tg_plans WHERE channel <> 'mall');
DELETE FROM tg_plans WHERE channel <> 'mall';
DROP INDEX tg_plans_chain;
CREATE UNIQUE INDEX tg_plans_chain ON tg_plans (chain_brand_id) WHERE chain_brand_id IS NOT NULL;
DROP INDEX tg_plans_brand_channel;
ALTER TABLE tg_plans ADD CONSTRAINT tg_plans_brand_id_key UNIQUE (brand_id);
ALTER TABLE tg_plans DROP COLUMN items_mode, DROP COLUMN channel;
