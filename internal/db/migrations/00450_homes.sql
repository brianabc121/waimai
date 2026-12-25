-- +goose Up
-- 广场“房屋” (docs/HOMES_DESIGN.md): the plaza's seventh channel, homes to
-- rent or to buy (and, later, shops and offices, and those who look for a
-- home). A customer lists only their own home, one listing a home; people
-- talk about it in its conversation (deal_threads kind 'house'), look at the
-- number its owner gives one at a time, keep it, report it. No money here:
-- the rent, the deposit and "入住先付" are only shown (§17.7). Tables,
-- columns and kinds are named house: home is taken by the services' visits
-- at home (00171) and the mall's home page.

-- the platform's numbers (FY72): one row
CREATE TABLE house_settings (
    id         BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    rules      JSONB NOT NULL DEFAULT '{}',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL
);

-- the switch by country (FY72): open, view (read only), off; how many
-- months ahead and of deposit a landlord may ask (FY23): rent_line is the
-- monthly rent (minor units) up to which the law's lower caps hold (the
-- Philippines' rent control, RA 9653 §7: one month ahead, two of deposit),
-- 0 when no such law; the line the page of a home for sale carries about
-- who may buy (FY16), by language; the unit of floor area
CREATE TABLE house_countries (
    country_code   TEXT PRIMARY KEY CHECK (country_code ~ '^[A-Z]{2}$'),
    mode           TEXT NOT NULL DEFAULT 'open' CHECK (mode IN ('open', 'view', 'off')),
    advance_max    INT NOT NULL DEFAULT 3 CHECK (advance_max BETWEEN 0 AND 24),
    deposit_max    INT NOT NULL DEFAULT 3 CHECK (deposit_max BETWEEN 0 AND 24),
    rent_line      BIGINT NOT NULL DEFAULT 0 CHECK (rent_line >= 0),
    line_advance   INT NOT NULL DEFAULT 1 CHECK (line_advance BETWEEN 0 AND 24),
    line_deposit   INT NOT NULL DEFAULT 2 CHECK (line_deposit BETWEEN 0 AND 24),
    sale_note      JSONB NOT NULL DEFAULT '{}',
    area_unit      TEXT NOT NULL DEFAULT 'sqm' CHECK (area_unit IN ('sqm', 'sqft')),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by     BIGINT REFERENCES users(id) ON DELETE SET NULL
);
INSERT INTO house_countries (country_code, rent_line, line_advance, line_deposit, sale_note) VALUES
    ('PH', 1000000, 1, 2, '{"zh": "外国人不能拥有土地；公寓外国人合计不超过 40%。具体以律师意见为准。",
        "en": "Foreigners cannot own land; foreigners together may own at most 40% of a condominium. Ask a lawyer before you buy."}');

CREATE TABLE house_listings (
    id             BIGSERIAL PRIMARY KEY,
    -- its link, /homes/<code> (FY73)
    code           TEXT NOT NULL UNIQUE CHECK (code ~ '^[A-Z0-9]{8}$'),
    -- rent, sale, biz (shops and offices: biz_deal rent, sale or transfer)
    deal           TEXT NOT NULL CHECK (deal IN ('rent', 'sale', 'biz')),
    kind           TEXT NOT NULL CHECK (kind IN ('whole', 'room', 'bed', 'ready', 'presale', 'shop', 'office', 'warehouse')),
    biz_deal       TEXT NOT NULL DEFAULT '' CHECK (biz_deal IN ('', 'rent', 'sale', 'transfer')),
    -- whose: a customer, as the owner, for family, subletting or for a
    -- roommate (FY20); a store's brand (第二批), as an agent, a developer,
    -- the property's manager or its own
    customer_id    BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    branch_id      BIGINT REFERENCES branches(id) ON DELETE CASCADE,
    brand_id       BIGINT REFERENCES brands(id) ON DELETE CASCADE,
    role           TEXT NOT NULL CHECK (role IN ('owner', 'family', 'sublet', 'roommate', 'agent', 'developer', 'property', 'own')),
    -- where (FY15): the building of a condominium or an office (its point
    -- is shown: a building is a public place), its tower, how high; or the
    -- street or village of a house, whose point is shown moved 300–500 m
    -- (exact false). No unit number is ever asked for.
    building       TEXT NOT NULL DEFAULT '' CHECK (char_length(building) <= 80),
    tower          TEXT NOT NULL DEFAULT '' CHECK (char_length(tower) <= 30),
    floor_band     TEXT NOT NULL DEFAULT '' CHECK (floor_band IN ('', 'low', 'mid', 'high')),
    floor          INT CHECK (floor IS NULL OR floor BETWEEN -5 AND 200),
    street         TEXT NOT NULL DEFAULT '' CHECK (char_length(street) <= 120),
    area           TEXT NOT NULL DEFAULT '' CHECK (char_length(area) <= 80),
    lat            DOUBLE PRECISION NOT NULL CHECK (lat BETWEEN -90 AND 90),
    lng            DOUBLE PRECISION NOT NULL CHECK (lng BETWEEN -180 AND 180),
    shown_lat      DOUBLE PRECISION NOT NULL,
    shown_lng      DOUBLE PRECISION NOT NULL,
    exact          BOOLEAN NOT NULL DEFAULT false,
    plaza_id       BIGINT REFERENCES plazas(id) ON DELETE SET NULL,
    country_code   TEXT NOT NULL DEFAULT '',
    -- the home (FY12, FY13): bedrooms (0 a studio), bathrooms, floor area
    beds           INT NOT NULL DEFAULT 0 CHECK (beds BETWEEN 0 AND 20),
    baths          INT NOT NULL DEFAULT 0 CHECK (baths BETWEEN 0 AND 20),
    size_sqm       DOUBLE PRECISION NOT NULL CHECK (size_sqm > 0 AND size_sqm <= 100000),
    furnish        TEXT NOT NULL DEFAULT '' CHECK (furnish IN ('', 'full', 'half', 'none')),
    items          TEXT[] NOT NULL DEFAULT '{}',
    amenities      TEXT[] NOT NULL DEFAULT '{}',
    cook           TEXT NOT NULL DEFAULT '' CHECK (cook IN ('', 'fire', 'electric', 'no')),
    pets           TEXT NOT NULL DEFAULT '' CHECK (pets IN ('', 'yes', 'no', 'ask')),
    -- a room or a bed: {"people": 2, "gender": "female", "bath": "shared"}
    roommates      JSONB NOT NULL DEFAULT '{}',
    -- money, only shown (§17.7): the rent a month or the price, in minor
    -- units of the country's currency; months ahead and of deposit; the
    -- other costs (FY12) {"assoc": {"how": "in"|"extra", "amount": n}, ...}
    price          BIGINT NOT NULL CHECK (price > 0 AND price <= 1e15),
    currency       TEXT NOT NULL,
    advance_months INT CHECK (advance_months IS NULL OR advance_months BETWEEN 0 AND 24),
    deposit_months INT CHECK (deposit_months IS NULL OR deposit_months BETWEEN 0 AND 24),
    fees           JSONB NOT NULL DEFAULT '{}',
    -- for sale (FY16)
    title_type     TEXT NOT NULL DEFAULT '' CHECK (title_type IN ('', 'cct', 'tct', 'contract', 'other')),
    handover       TEXT NOT NULL DEFAULT '' CHECK (handover = '' OR handover ~ '^[0-9]{4}-[0-9]{2}$'),
    foreign_ok     TEXT NOT NULL DEFAULT '' CHECK (foreign_ok IN ('', 'yes', 'no', 'unsure')),
    loan           TEXT NOT NULL DEFAULT '' CHECK (loan IN ('', 'yes', 'cash', 'mortgaged')),
    finish         TEXT NOT NULL DEFAULT '' CHECK (finish IN ('', 'fitted', 'basic', 'bare')),
    built_year     INT CHECK (built_year IS NULL OR built_year BETWEEN 1800 AND 2200),
    tax_note       TEXT NOT NULL DEFAULT '' CHECK (char_length(tax_note) <= 100),
    -- shops (FY17, 第二批)
    transfer_fee   BIGINT CHECK (transfer_fee IS NULL OR transfer_fee >= 0),
    food_ok        BOOLEAN,
    license_no     TEXT NOT NULL DEFAULT '' CHECK (char_length(license_no) <= 60),
    -- when and how long (FY12, FY21)
    min_months     INT CHECK (min_months IS NULL OR min_months BETWEEN 1 AND 120),
    move_in        DATE,
    view_times     TEXT NOT NULL DEFAULT '' CHECK (char_length(view_times) <= 60),
    langs          TEXT[] NOT NULL DEFAULT '{}',
    title          TEXT NOT NULL CHECK (char_length(title) BETWEEN 6 AND 40),
    intro          TEXT NOT NULL DEFAULT '' CHECK (char_length(intro) <= 1000),
    lang           TEXT NOT NULL DEFAULT '',
    -- pictures as a post's [{"url","w","h"}] (FY24): the home's, its plans,
    -- the renderings of one not built; videos [{"id": n, "name": "tour"}] (FY25)
    photos         JSONB NOT NULL DEFAULT '[]',
    plans          JSONB NOT NULL DEFAULT '[]',
    renders        JSONB NOT NULL DEFAULT '[]',
    videos         JSONB NOT NULL DEFAULT '[]',
    -- the number shown one at a time to those signed in (FY34)
    phone          TEXT NOT NULL DEFAULT '' CHECK (char_length(phone) <= 20),
    messengers     JSONB NOT NULL DEFAULT '{}',
    show_phone     BOOLEAN NOT NULL DEFAULT false,
    -- pending (looked at first), published, folded (after reports),
    -- removed (by the platform), deleted (by its owner)
    status         TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'published', 'folded', 'removed', 'deleted')),
    held           BOOLEAN NOT NULL DEFAULT false,
    -- open; talking (有人在谈, until talking_until); done (rented or sold);
    -- off (taken off by its owner); expired (its days ran out)
    phase          TEXT NOT NULL DEFAULT 'open' CHECK (phase IN ('open', 'talking', 'done', 'off', 'expired')),
    flags          TEXT[] NOT NULL DEFAULT '{}',
    -- the same home (FY26, FY48): its building, tower, floor, bedrooms
    house_key       TEXT NOT NULL DEFAULT '',
    -- "最新发布" goes by first_published_at: the first time this home went
    -- out, kept when it is listed again within 30 days (FY48)
    first_published_at TIMESTAMPTZ,
    published_at   TIMESTAMPTZ,
    expires_at     TIMESTAMPTZ NOT NULL,
    reminded_at    TIMESTAMPTZ,
    talking_until  TIMESTAMPTZ,
    done_at        TIMESTAMPTZ,
    gone_at        TIMESTAMPTZ,
    -- the price before the last cut and when (降 ₱2,000, FY49); when the
    -- price last changed (FY30: up only 7 days after)
    was_price      BIGINT,
    price_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    views          INT NOT NULL DEFAULT 0 CHECK (views >= 0),
    favs           INT NOT NULL DEFAULT 0 CHECK (favs >= 0),
    chats          INT NOT NULL DEFAULT 0 CHECK (chats >= 0),
    reveals        INT NOT NULL DEFAULT 0 CHECK (reveals >= 0),
    idem_key       TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (num_nonnulls(customer_id, branch_id) = 1),
    CHECK ((branch_id IS NULL) = (brand_id IS NULL)),
    CHECK ((customer_id IS NOT NULL) = (role IN ('owner', 'family', 'sublet', 'roommate'))),
    CHECK (deal = 'rent' AND kind IN ('whole', 'room', 'bed') AND biz_deal = ''
        OR deal = 'sale' AND kind IN ('ready', 'presale') AND biz_deal = ''
        OR deal = 'biz' AND kind IN ('shop', 'office', 'warehouse') AND biz_deal <> '')
);
CREATE UNIQUE INDEX house_listings_idem ON house_listings (customer_id, idem_key) WHERE idem_key <> '';
CREATE INDEX house_listings_live ON house_listings (shown_lat, shown_lng) WHERE status = 'published' AND phase IN ('open', 'talking', 'done');
CREATE INDEX house_listings_customer ON house_listings (customer_id, id DESC) WHERE customer_id IS NOT NULL;
CREATE INDEX house_listings_brand ON house_listings (brand_id, id DESC) WHERE brand_id IS NOT NULL;
CREATE INDEX house_listings_ending ON house_listings (expires_at) WHERE phase IN ('open', 'talking');
CREATE INDEX house_listings_key ON house_listings (house_key) WHERE house_key <> '';

-- 收藏 (FY18): the count shows to its owner
CREATE TABLE house_favs (
    house_id     BIGINT NOT NULL REFERENCES house_listings(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (house_id, customer_id)
);
CREATE INDEX house_favs_customer ON house_favs (customer_id, created_at DESC);

-- who opened a home's page, counted once each (FY57)
CREATE TABLE house_views (
    house_id     BIGINT NOT NULL REFERENCES house_listings(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    PRIMARY KEY (house_id, customer_id)
);

-- who was shown which home's number (FY34): 30 a day, 20 in an hour;
-- forgotten after 30 days (§16)
CREATE TABLE house_reveals (
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    house_id     BIGINT NOT NULL REFERENCES house_listings(id) ON DELETE CASCADE,
    day         DATE NOT NULL DEFAULT current_date,
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, house_id, day)
);
CREATE INDEX house_reveals_at ON house_reveals (at);

-- a home's prices (FY49): what the page's record shows, the platform too
CREATE TABLE house_prices (
    id       BIGSERIAL PRIMARY KEY,
    house_id  BIGINT NOT NULL REFERENCES house_listings(id) ON DELETE CASCADE,
    price    BIGINT NOT NULL,
    currency TEXT NOT NULL,
    at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX house_prices_house ON house_prices (house_id, at);

-- 聊一聊 (FY33): the conversation of a home, one per home and asker
ALTER TABLE deal_threads ADD COLUMN house_id BIGINT REFERENCES house_listings(id) ON DELETE CASCADE;
ALTER TABLE deal_threads ADD CONSTRAINT deal_threads_house_check CHECK ((kind = 'house') = (house_id IS NOT NULL));
CREATE UNIQUE INDEX deal_threads_house ON deal_threads (house_id, customer_id) WHERE house_id IS NOT NULL;

-- the notes read (发布须知, FY67), asked once; 停用房源 until then (FY68);
-- one who looked at too many numbers in an hour sees none until then (FY34)
ALTER TABLE community_profiles ADD COLUMN house_ok_at TIMESTAMPTZ,
    ADD COLUMN house_off_until TIMESTAMPTZ,
    ADD COLUMN house_reveal_stop TIMESTAMPTZ;
-- 停用房源 for ever is kept under the number when the account closes
ALTER TABLE phone_stops ADD COLUMN house_off BOOLEAN NOT NULL DEFAULT false;

-- homes go through the community's queue (FY70, FY71), are reported (FY63)
-- and their owners stopped (FY68); other migrations change these lists too,
-- so this adds to whatever list is there (as 00131 does)
-- +goose StatementBegin
DO $$
DECLARE r record; have text[];
BEGIN
    FOR r IN SELECT * FROM (VALUES
            ('content_reports', 'content_reports_target_kind_check', 'target_kind', ARRAY['house']),
            ('moderation_cases', 'moderation_cases_target_kind_check', 'target_kind', ARRAY['house']),
            ('moderation_actions', 'moderation_actions_target_kind_check', 'target_kind', ARRAY['house']),
            ('moderation_actions', 'moderation_actions_kind_check', 'kind', ARRAY['house_off']),
            ('deal_threads', 'deal_threads_kind_check', 'kind', ARRAY['house'])) v(tbl, con, col, more) LOOP
        SELECT array_agg(m[1]) INTO have
            FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
            WHERE c.conname = r.con AND c.conrelid = r.tbl::regclass;
        have := ARRAY(SELECT DISTINCT k FROM unnest(have || r.more) k ORDER BY k);
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', r.tbl, r.con);
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (%I IN (%s))', r.tbl, r.con, r.col,
            (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
    END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
DELETE FROM moderation_actions WHERE kind = 'house_off' OR target_kind = 'house';
DELETE FROM moderation_cases WHERE target_kind = 'house';
DELETE FROM content_reports WHERE target_kind = 'house';
DELETE FROM deal_threads WHERE kind = 'house';
-- +goose StatementBegin
DO $$
DECLARE r record; have text[];
BEGIN
    FOR r IN SELECT * FROM (VALUES
            ('content_reports', 'content_reports_target_kind_check', 'target_kind', ARRAY['house']),
            ('moderation_cases', 'moderation_cases_target_kind_check', 'target_kind', ARRAY['house']),
            ('moderation_actions', 'moderation_actions_target_kind_check', 'target_kind', ARRAY['house']),
            ('moderation_actions', 'moderation_actions_kind_check', 'kind', ARRAY['house_off']),
            ('deal_threads', 'deal_threads_kind_check', 'kind', ARRAY['house'])) v(tbl, con, col, more) LOOP
        SELECT array_agg(m[1]) INTO have
            FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
            WHERE c.conname = r.con AND c.conrelid = r.tbl::regclass;
        have := ARRAY(SELECT DISTINCT k FROM unnest(have) k WHERE k <> ALL (r.more) ORDER BY k);
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', r.tbl, r.con);
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (%I IN (%s))', r.tbl, r.con, r.col,
            (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
    END LOOP;
END $$;
-- +goose StatementEnd
ALTER TABLE phone_stops DROP COLUMN house_off;
ALTER TABLE community_profiles DROP COLUMN house_reveal_stop, DROP COLUMN house_off_until, DROP COLUMN house_ok_at;
DROP INDEX deal_threads_house;
ALTER TABLE deal_threads DROP CONSTRAINT deal_threads_house_check;
ALTER TABLE deal_threads DROP COLUMN house_id;
DROP TABLE house_prices;
DROP TABLE house_reveals;
DROP TABLE house_views;
DROP TABLE house_favs;
DROP TABLE house_listings;
DROP TABLE house_countries;
DROP TABLE house_settings;
