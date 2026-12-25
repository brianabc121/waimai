-- +goose Up
-- 广场“黄页” (docs/YELLOW_PAGES_DESIGN.md): the plaza's sixth channel, a
-- directory of the businesses, people's services and institutions near by,
-- by city and by category, as the phone books of old. Customers list their
-- own (登我自己的) or someone else's shop (推荐一家, unclaimed); each entry
-- has one post (posts.yp_id) whose likes are its recommendations, whose
-- comments are its talk, and which is held, read by the model, reported and
-- taken down as the plaza's posts are. No money here: nothing is sold,
-- given or counted (§16.7).

-- the platform's numbers (HY62): one row
CREATE TABLE yp_settings (
    id         BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    rules      JSONB NOT NULL DEFAULT '{}',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL
);

-- the switch by country (HY62): open, view (read only), off
CREATE TABLE yp_countries (
    country_code TEXT PRIMARY KEY CHECK (country_code ~ '^[A-Z]{2}$'),
    mode         TEXT NOT NULL DEFAULT 'open' CHECK (mode IN ('open', 'view', 'off')),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by   BIGINT REFERENCES users(id) ON DELETE SET NULL
);

-- two levels of categories (HY4, HY59): an entry is of a second-level one;
-- open, held (looked at first), platform (only the platform lists them),
-- banned (none); kinds: the kinds of entry it takes
CREATE TABLE yp_categories (
    id         BIGSERIAL PRIMARY KEY,
    parent_id  BIGINT REFERENCES yp_categories(id) ON DELETE CASCADE,
    slug       TEXT NOT NULL UNIQUE CHECK (slug ~ '^[a-z][a-z0-9-]{1,30}$'),
    names      JSONB NOT NULL DEFAULT '{}',
    mode       TEXT NOT NULL DEFAULT 'open' CHECK (mode IN ('open', 'held', 'platform', 'banned')),
    kinds      TEXT[] NOT NULL DEFAULT '{business,person}' CHECK (kinds <@ ARRAY['business', 'person', 'org']),
    icon       TEXT NOT NULL DEFAULT '' CHECK (char_length(icon) <= 8),
    sort       INT NOT NULL DEFAULT 0,
    hidden     BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX yp_categories_parent ON yp_categories (parent_id, sort);

CREATE TABLE yp_entries (
    id           BIGSERIAL PRIMARY KEY,
    -- its link, /directory/<code> (HY63)
    code         TEXT NOT NULL UNIQUE CHECK (code ~ '^[A-Z0-9]{8}$'),
    -- business (a shop or a company), person (one's own services), org
    -- (an institution or an association)
    kind         TEXT NOT NULL CHECK (kind IN ('business', 'person', 'org')),
    -- who keeps it: a customer (customer_id), a store as one of its brands
    -- (branch_id, brand_id, 第二批), the platform (by_admin, 第三批); none
    -- for one someone else listed (推荐一家: added_by) until it is claimed
    customer_id  BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    branch_id    BIGINT REFERENCES branches(id) ON DELETE CASCADE,
    brand_id     BIGINT REFERENCES brands(id) ON DELETE CASCADE,
    added_by     BIGINT REFERENCES customers(id) ON DELETE SET NULL,
    by_admin     BIGINT REFERENCES users(id) ON DELETE SET NULL,
    -- a store's own, kept from its shop (HY45, 第二批)
    auto         BOOLEAN NOT NULL DEFAULT false,
    claimed_at   TIMESTAMPTZ,
    category_id  BIGINT NOT NULL REFERENCES yp_categories(id),
    extra_cats   BIGINT[] NOT NULL DEFAULT '{}' CHECK (cardinality(extra_cats) <= 2),
    name         TEXT NOT NULL CHECK (char_length(name) BETWEEN 2 AND 40),
    tagline      TEXT NOT NULL DEFAULT '' CHECK (char_length(tagline) <= 30),
    intro        TEXT NOT NULL DEFAULT '' CHECK (char_length(intro) <= 1000),
    -- pictures as a post's [{"t":"image","url","w","h"}]
    photos       JSONB NOT NULL DEFAULT '[]',
    -- [{"n": "+639171234567", "ok": "2026-12-25T…"|null}]: the numbers, and
    -- when each took our code (电话已验证, HY21); phone_keys the numbers alone
    phones       JSONB NOT NULL DEFAULT '[]',
    phone_keys   TEXT[] NOT NULL DEFAULT '{}',
    -- a person may keep the numbers back, only 站内咨询 (HY12)
    phones_shown BOOLEAN NOT NULL DEFAULT true,
    -- {"whatsapp": "+63…", "viber": "+63…", "wechat": "id", "line": "id", "telegram": "id"}
    messengers   JSONB NOT NULL DEFAULT '{}',
    website      TEXT NOT NULL DEFAULT '' CHECK (char_length(website) <= 200),
    -- shop: an address on the map; visit: goes to people, visit_km round its
    -- point (the whole circle when null), the point never shown; online:
    -- the whole country, the point never shown (HY2, §15)
    place_mode   TEXT NOT NULL CHECK (place_mode IN ('shop', 'visit', 'online')),
    address      TEXT NOT NULL DEFAULT '' CHECK (char_length(address) <= 200),
    lat          DOUBLE PRECISION NOT NULL,
    lng          DOUBLE PRECISION NOT NULL,
    visit_km     INT CHECK (visit_km IS NULL OR visit_km BETWEEN 1 AND 300),
    area         TEXT NOT NULL DEFAULT '' CHECK (char_length(area) <= 80),
    plaza_id     BIGINT REFERENCES plazas(id) ON DELETE SET NULL,
    country_code TEXT NOT NULL DEFAULT '',
    tz           TEXT NOT NULL DEFAULT '',
    -- {"mode": "week"|"24h"|"ask"|"none", "days": [[["08:00","20:00"]], …7, Monday first]} (HY11)
    hours        JSONB NOT NULL DEFAULT '{"mode": "none"}',
    rest_until   DATE,
    langs        TEXT[] NOT NULL DEFAULT '{}',
    price_note   TEXT NOT NULL DEFAULT '' CHECK (char_length(price_note) <= 100),
    -- live; paused by its keeper; folded (收起来: stale, flags, the
    -- platform; fold_why says); deleted
    status       TEXT NOT NULL DEFAULT 'live' CHECK (status IN ('live', 'paused', 'folded', 'deleted')),
    fold_why     TEXT NOT NULL DEFAULT '' CHECK (fold_why IN ('', 'stale', 'flags', 'unkept', 'platform', 'store')),
    -- 平台核实: the platform checked its address and numbers (HY9)
    verified     BOOLEAN NOT NULL DEFAULT false,
    -- the last "还在营业" (HY35): never moves it up (HY38)
    confirmed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    post_id      BIGINT REFERENCES posts(id) ON DELETE SET NULL,
    -- the times its numbers were shown, its page opened (for its keeper)
    reveals      INT NOT NULL DEFAULT 0 CHECK (reveals >= 0),
    views        INT NOT NULL DEFAULT 0 CHECK (views >= 0),
    -- when its name or numbers last changed (HY23, HY27)
    changed_at   TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (num_nonnulls(customer_id, branch_id, by_admin) <= 1),
    CHECK ((branch_id IS NULL) = (brand_id IS NULL)),
    CHECK (kind <> 'person' OR customer_id IS NOT NULL OR status = 'deleted'),
    CHECK (place_mode = 'visit' OR visit_km IS NULL)
);
CREATE INDEX yp_entries_point ON yp_entries (lat, lng) WHERE status = 'live';
CREATE INDEX yp_entries_country ON yp_entries (country_code, category_id) WHERE status = 'live';
CREATE INDEX yp_entries_customer ON yp_entries (customer_id) WHERE customer_id IS NOT NULL;
CREATE INDEX yp_entries_added ON yp_entries (added_by) WHERE added_by IS NOT NULL;
CREATE INDEX yp_entries_brand ON yp_entries (brand_id) WHERE brand_id IS NOT NULL;
CREATE INDEX yp_entries_phones ON yp_entries USING gin (phone_keys) WHERE status <> 'deleted';
CREATE INDEX yp_entries_name ON yp_entries USING gin (lower(name) gin_trgm_ops) WHERE status <> 'deleted';

-- who was shown which entry's numbers (HY12, HY55): 30 a day, 20 an hour;
-- forgotten after 30 days (§15)
CREATE TABLE yp_reveals (
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    entry_id    BIGINT NOT NULL REFERENCES yp_entries(id) ON DELETE CASCADE,
    day         DATE NOT NULL DEFAULT current_date,
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, entry_id, day)
);
CREATE INDEX yp_reveals_at ON yp_reveals (at);
CREATE INDEX yp_reveals_entry ON yp_reveals (entry_id, at);

-- a number a customer took our code on, for their entries (HY21): fresh
-- for a day
CREATE TABLE yp_phone_checks (
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    phone       TEXT NOT NULL,
    checked_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, phone)
);

-- an entry's one post: its recommendations (likes), its talk, its checks
ALTER TABLE posts ADD COLUMN yp_id BIGINT REFERENCES yp_entries(id) ON DELETE SET NULL;
CREATE UNIQUE INDEX posts_one_a_yp ON posts (yp_id) WHERE yp_id IS NOT NULL AND status <> 'deleted';
ALTER TABLE posts DROP CONSTRAINT posts_one_group_order,
    ADD CONSTRAINT posts_one_group_order CHECK (num_nonnulls(run_id, gorder_id, meetup_id, shot_of, yp_id) <= 1);

-- the notes read (登记须知, HY54), asked once; the platform kept one from
-- the directory until then (停用黄页, HY53); one who looked at too many
-- numbers in an hour sees none until then (HY55)
ALTER TABLE community_profiles ADD COLUMN yp_ok_at TIMESTAMPTZ,
    ADD COLUMN yp_blocked_until TIMESTAMPTZ,
    ADD COLUMN yp_reveal_stop TIMESTAMPTZ;

-- a code texted to check an entry's number (HY21)
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
    r RECORD;
BEGIN
    FOR r IN SELECT * FROM (VALUES
        ('phone_verifications', 'phone_verifications_purpose_check', 'purpose', ARRAY['yp_phone'])
    ) AS t(tbl, con, col, add) LOOP
        SELECT array_agg(m[1]) INTO have
            FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
            WHERE c.conname = r.con AND c.conrelid = r.tbl::regclass;
        have := ARRAY(SELECT DISTINCT k FROM unnest(have || r.add) k ORDER BY k);
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', r.tbl, r.con);
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (%I IN (%s))', r.tbl, r.con, r.col,
            (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
    END LOOP;
END $$;
-- +goose StatementEnd

-- the default categories (§5): the platform changes them in the back office
INSERT INTO yp_categories (slug, names, icon, sort) VALUES ('food', '{"zh": "餐饮美食", "en": "Food & drink"}', '🍜', 10);
INSERT INTO yp_categories (parent_id, slug, names, mode, kinds, sort)
  SELECT p.id, v.slug, v.names::jsonb, v.mode, v.kinds::text[], v.sort FROM (VALUES
    ('chinese-restaurant', '{"zh": "中餐馆", "en": "Chinese restaurants"}', 'open', '{business}', 10),
    ('hotpot-bbq', '{"zh": "火锅烧烤", "en": "Hotpot & BBQ"}', 'open', '{business}', 20),
    ('tea-coffee', '{"zh": "奶茶咖啡", "en": "Tea & coffee"}', 'open', '{business}', 30),
    ('bakery', '{"zh": "面包甜品", "en": "Bakery & desserts"}', 'open', '{business}', 40),
    ('snacks', '{"zh": "小吃快餐", "en": "Snacks & fast food"}', 'open', '{business,person}', 50),
    ('catering', '{"zh": "宴会和外烩", "en": "Banquets & catering"}', 'open', '{business,person}', 60),
    ('food-wholesale', '{"zh": "食材批发", "en": "Food wholesale"}', 'open', '{business}', 70)
  ) v(slug, names, mode, kinds, sort), yp_categories p WHERE p.slug = 'food';
INSERT INTO yp_categories (slug, names, icon, sort) VALUES ('shopping', '{"zh": "超市购物", "en": "Shopping"}', '🛒', 20);
INSERT INTO yp_categories (parent_id, slug, names, mode, kinds, sort)
  SELECT p.id, v.slug, v.names::jsonb, v.mode, v.kinds::text[], v.sort FROM (VALUES
    ('chinese-grocery', '{"zh": "中国超市", "en": "Chinese groceries"}', 'open', '{business}', 10),
    ('convenience', '{"zh": "便利店", "en": "Convenience stores"}', 'open', '{business}', 20),
    ('phones-digital', '{"zh": "手机数码", "en": "Phones & electronics"}', 'open', '{business,person}', 30),
    ('furniture', '{"zh": "家电家具", "en": "Appliances & furniture"}', 'open', '{business}', 40),
    ('clothes-baby', '{"zh": "服装母婴", "en": "Clothes & baby"}', 'open', '{business}', 50),
    ('gifts-flowers', '{"zh": "礼品鲜花", "en": "Gifts & flowers"}', 'open', '{business,person}', 60)
  ) v(slug, names, mode, kinds, sort), yp_categories p WHERE p.slug = 'shopping';
INSERT INTO yp_categories (slug, names, icon, sort) VALUES ('services', '{"zh": "生活服务", "en": "Home services"}', '🧹', 30);
INSERT INTO yp_categories (parent_id, slug, names, mode, kinds, sort)
  SELECT p.id, v.slug, v.names::jsonb, v.mode, v.kinds::text[], v.sort FROM (VALUES
    ('cleaning', '{"zh": "家政保洁", "en": "Cleaning"}', 'open', '{business,person}', 10),
    ('nanny', '{"zh": "月嫂保姆", "en": "Nannies & maternity care"}', 'open', '{business,person}', 20),
    ('movers', '{"zh": "搬家货运", "en": "Movers"}', 'open', '{business,person}', 30),
    ('appliance-repair', '{"zh": "家电维修", "en": "Appliance repair"}', 'open', '{business,person}', 40),
    ('aircon', '{"zh": "空调清洗维修", "en": "Aircon cleaning & repair"}', 'open', '{business,person}', 50),
    ('plumbing-electric', '{"zh": "水电维修", "en": "Plumbing & electrical"}', 'open', '{business,person}', 60),
    ('locksmith', '{"zh": "开锁换锁", "en": "Locksmiths"}', 'open', '{business,person}', 70),
    ('drain', '{"zh": "管道疏通", "en": "Drain cleaning"}', 'open', '{business,person}', 80),
    ('laundry', '{"zh": "洗衣", "en": "Laundry"}', 'open', '{business,person}', 90),
    ('pets', '{"zh": "宠物", "en": "Pets"}', 'open', '{business,person}', 100),
    ('photo', '{"zh": "摄影摄像", "en": "Photo & video"}', 'open', '{business,person}', 110),
    ('wedding', '{"zh": "婚庆", "en": "Weddings"}', 'open', '{business,person}', 120)
  ) v(slug, names, mode, kinds, sort), yp_categories p WHERE p.slug = 'services';
INSERT INTO yp_categories (slug, names, icon, sort) VALUES ('renovation', '{"zh": "装修建材", "en": "Renovation"}', '🔨', 40);
INSERT INTO yp_categories (parent_id, slug, names, mode, kinds, sort)
  SELECT p.id, v.slug, v.names::jsonb, v.mode, v.kinds::text[], v.sort FROM (VALUES
    ('interior', '{"zh": "装修设计", "en": "Renovation & design"}', 'open', '{business,person}', 10),
    ('rewiring', '{"zh": "水电改造", "en": "Rewiring & pipes"}', 'open', '{business,person}', 20),
    ('custom-furniture', '{"zh": "家具定制", "en": "Custom furniture"}', 'open', '{business,person}', 30),
    ('hardware', '{"zh": "建材五金", "en": "Building materials"}', 'open', '{business}', 40),
    ('curtains-lights', '{"zh": "窗帘灯具", "en": "Curtains & lights"}', 'open', '{business,person}', 50)
  ) v(slug, names, mode, kinds, sort), yp_categories p WHERE p.slug = 'renovation';
INSERT INTO yp_categories (slug, names, icon, sort) VALUES ('auto', '{"zh": "汽车出行", "en": "Cars & transport"}', '🚗', 50);
INSERT INTO yp_categories (parent_id, slug, names, mode, kinds, sort)
  SELECT p.id, v.slug, v.names::jsonb, v.mode, v.kinds::text[], v.sort FROM (VALUES
    ('airport-transfer', '{"zh": "接送机和包车", "en": "Airport transfers & charters"}', 'open', '{business,person}', 10),
    ('car-rental', '{"zh": "租车", "en": "Car rental"}', 'open', '{business,person}', 20),
    ('car-repair', '{"zh": "汽车维修保养", "en": "Car repair"}', 'open', '{business,person}', 30),
    ('driving-school', '{"zh": "驾照驾校", "en": "Driving schools"}', 'open', '{business,person}', 40),
    ('motorbike', '{"zh": "摩托车", "en": "Motorbikes"}', 'open', '{business,person}', 50)
  ) v(slug, names, mode, kinds, sort), yp_categories p WHERE p.slug = 'auto';
INSERT INTO yp_categories (slug, names, icon, sort) VALUES ('housing', '{"zh": "房产住宿", "en": "Property & stays"}', '🏢', 60);
INSERT INTO yp_categories (parent_id, slug, names, mode, kinds, sort)
  SELECT p.id, v.slug, v.names::jsonb, v.mode, v.kinds::text[], v.sort FROM (VALUES
    ('real-estate', '{"zh": "房产中介", "en": "Real estate agents"}', 'held', '{business,person}', 10),
    ('hotels', '{"zh": "酒店民宿", "en": "Hotels & stays"}', 'open', '{business}', 20),
    ('property-mgmt', '{"zh": "物业管理", "en": "Property management"}', 'open', '{business}', 30)
  ) v(slug, names, mode, kinds, sort), yp_categories p WHERE p.slug = 'housing';
INSERT INTO yp_categories (slug, names, icon, sort) VALUES ('education', '{"zh": "教育培训", "en": "Education"}', '📚', 70);
INSERT INTO yp_categories (parent_id, slug, names, mode, kinds, sort)
  SELECT p.id, v.slug, v.names::jsonb, v.mode, v.kinds::text[], v.sort FROM (VALUES
    ('chinese-school', '{"zh": "中文学校", "en": "Chinese schools"}', 'open', '{business}', 10),
    ('intl-school', '{"zh": "国际学校", "en": "International schools"}', 'open', '{business}', 20),
    ('tutoring', '{"zh": "补习家教", "en": "Tutoring"}', 'open', '{business,person}', 30),
    ('language', '{"zh": "英语和菲语", "en": "English & Filipino lessons"}', 'open', '{business,person}', 40),
    ('arts', '{"zh": "才艺兴趣", "en": "Arts & hobbies"}', 'open', '{business,person}', 50),
    ('study-abroad', '{"zh": "留学咨询", "en": "Study abroad"}', 'held', '{business,person}', 60)
  ) v(slug, names, mode, kinds, sort), yp_categories p WHERE p.slug = 'education';
INSERT INTO yp_categories (slug, names, icon, sort) VALUES ('health', '{"zh": "医疗健康", "en": "Health"}', '🩺', 80);
INSERT INTO yp_categories (parent_id, slug, names, mode, kinds, sort)
  SELECT p.id, v.slug, v.names::jsonb, v.mode, v.kinds::text[], v.sort FROM (VALUES
    ('clinic', '{"zh": "医院诊所", "en": "Hospitals & clinics"}', 'held', '{business}', 10),
    ('dentist', '{"zh": "牙科", "en": "Dentists"}', 'held', '{business}', 20),
    ('tcm', '{"zh": "中医针灸推拿", "en": "Chinese medicine"}', 'held', '{business,person}', 30),
    ('pharmacy', '{"zh": "药房", "en": "Pharmacies"}', 'open', '{business}', 40),
    ('checkup', '{"zh": "体检化验", "en": "Check-ups & labs"}', 'open', '{business}', 50),
    ('counselling', '{"zh": "心理咨询", "en": "Counselling"}', 'held', '{business,person}', 60)
  ) v(slug, names, mode, kinds, sort), yp_categories p WHERE p.slug = 'health';
INSERT INTO yp_categories (slug, names, icon, sort) VALUES ('beauty', '{"zh": "美容美发", "en": "Beauty"}', '💇', 90);
INSERT INTO yp_categories (parent_id, slug, names, mode, kinds, sort)
  SELECT p.id, v.slug, v.names::jsonb, v.mode, v.kinds::text[], v.sort FROM (VALUES
    ('hair', '{"zh": "理发", "en": "Hair"}', 'open', '{business,person}', 10),
    ('nails', '{"zh": "美甲美睫", "en": "Nails & lashes"}', 'open', '{business,person}', 20),
    ('skincare', '{"zh": "美容护肤", "en": "Skincare"}', 'open', '{business,person}', 30),
    ('massage', '{"zh": "按摩足疗", "en": "Massage"}', 'open', '{business,person}', 40),
    ('fitness', '{"zh": "健身瑜伽", "en": "Fitness & yoga"}', 'open', '{business,person}', 50)
  ) v(slug, names, mode, kinds, sort), yp_categories p WHERE p.slug = 'beauty';
INSERT INTO yp_categories (slug, names, icon, sort) VALUES ('business', '{"zh": "商务服务", "en": "Business services"}', '💼', 100);
INSERT INTO yp_categories (parent_id, slug, names, mode, kinds, sort)
  SELECT p.id, v.slug, v.names::jsonb, v.mode, v.kinds::text[], v.sort FROM (VALUES
    ('visa', '{"zh": "签证移民", "en": "Visas & immigration"}', 'held', '{business,person}', 10),
    ('translation', '{"zh": "翻译公证", "en": "Translation & notary"}', 'held', '{business,person}', 20),
    ('accounting', '{"zh": "会计报税", "en": "Accounting & tax"}', 'held', '{business,person}', 30),
    ('company-setup', '{"zh": "公司注册", "en": "Company registration"}', 'held', '{business,person}', 40),
    ('lawyer', '{"zh": "律师", "en": "Lawyers"}', 'held', '{business,person}', 50),
    ('printing', '{"zh": "广告印刷", "en": "Printing & signs"}', 'open', '{business,person}', 60),
    ('courier', '{"zh": "物流快递", "en": "Couriers"}', 'open', '{business,person}', 70),
    ('forwarding', '{"zh": "集运", "en": "Parcel forwarding"}', 'open', '{business,person}', 80),
    ('insurance', '{"zh": "保险", "en": "Insurance"}', 'held', '{business,person}', 90),
    ('remittance', '{"zh": "汇款", "en": "Remittance"}', 'held', '{business}', 100)
  ) v(slug, names, mode, kinds, sort), yp_categories p WHERE p.slug = 'business';
INSERT INTO yp_categories (slug, names, icon, sort) VALUES ('community', '{"zh": "华人社团和机构", "en": "Community & institutions"}', '🏛️', 110);
INSERT INTO yp_categories (parent_id, slug, names, mode, kinds, sort)
  SELECT p.id, v.slug, v.names::jsonb, v.mode, v.kinds::text[], v.sort FROM (VALUES
    ('embassy', '{"zh": "使领馆", "en": "Embassies & consulates"}', 'platform', '{org}', 10),
    ('government', '{"zh": "政府机构", "en": "Government offices"}', 'platform', '{org}', 20),
    ('hometown', '{"zh": "同乡会", "en": "Hometown associations"}', 'open', '{org}', 30),
    ('chamber', '{"zh": "商会", "en": "Chambers of commerce"}', 'open', '{org}', 40),
    ('association', '{"zh": "华人社团", "en": "Chinese associations"}', 'open', '{org}', 50),
    ('religion', '{"zh": "宗教场所", "en": "Places of worship"}', 'open', '{org}', 60),
    ('media', '{"zh": "华文媒体", "en": "Chinese media"}', 'open', '{org}', 70)
  ) v(slug, names, mode, kinds, sort), yp_categories p WHERE p.slug = 'community';
INSERT INTO yp_categories (slug, names, icon, sort) VALUES ('leisure', '{"zh": "休闲娱乐", "en": "Leisure"}', '🎤', 120);
INSERT INTO yp_categories (parent_id, slug, names, mode, kinds, sort)
  SELECT p.id, v.slug, v.names::jsonb, v.mode, v.kinds::text[], v.sort FROM (VALUES
    ('ktv', '{"zh": "KTV", "en": "KTV"}', 'open', '{business}', 10),
    ('sports-venue', '{"zh": "球馆场地", "en": "Courts & venues"}', 'open', '{business}', 20),
    ('travel', '{"zh": "旅行社", "en": "Travel agents"}', 'open', '{business,person}', 30),
    ('outdoor', '{"zh": "户外运动", "en": "Outdoors"}', 'open', '{business,person}', 40),
    ('board-games', '{"zh": "棋牌桌游", "en": "Board games"}', 'open', '{business}', 50)
  ) v(slug, names, mode, kinds, sort), yp_categories p WHERE p.slug = 'leisure';

-- +goose Down
DELETE FROM phone_verifications WHERE purpose = 'yp_phone';
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
    r RECORD;
BEGIN
    FOR r IN SELECT * FROM (VALUES
        ('phone_verifications', 'phone_verifications_purpose_check', 'purpose', ARRAY['yp_phone'])
    ) AS t(tbl, con, col, add) LOOP
        SELECT array_agg(m[1]) INTO have
            FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
            WHERE c.conname = r.con AND c.conrelid = r.tbl::regclass;
        have := ARRAY(SELECT DISTINCT k FROM unnest(have) k WHERE k <> ALL (r.add) ORDER BY k);
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', r.tbl, r.con);
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (%I IN (%s))', r.tbl, r.con, r.col,
            (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
    END LOOP;
END $$;
-- +goose StatementEnd
ALTER TABLE community_profiles DROP COLUMN yp_reveal_stop, DROP COLUMN yp_blocked_until, DROP COLUMN yp_ok_at;
ALTER TABLE posts DROP CONSTRAINT posts_one_group_order,
    ADD CONSTRAINT posts_one_group_order CHECK (num_nonnulls(run_id, gorder_id, meetup_id, shot_of) <= 1);
DROP INDEX posts_one_a_yp;
ALTER TABLE posts DROP COLUMN yp_id;
DROP TABLE yp_phone_checks;
DROP TABLE yp_reveals;
DROP TABLE yp_entries;
DROP TABLE yp_categories;
DROP TABLE yp_countries;
DROP TABLE yp_settings;
