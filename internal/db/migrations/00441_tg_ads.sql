-- +goose Up
-- 竞价推广 in the mall's 附近的店 (docs/MALL_ADS_DESIGN.md §5–§8, the second
-- batch; rules TG1–TG42 there, W74 and W75 of docs/BALANCE_CHECK.md). A
-- brand's owner opens a plan with a bid and a daily budget; each list of
-- the stores near a customer holds an auction for its places for ads; a
-- click on an ad is paid out of the merchant's 推广金 at the price the
-- auction set (the next one's score over one's own quality, a cent more),
-- never above the bid nor below the floor, never past the day's budget. The
-- clicks of an hour are booked as one journal at the hour's end.

-- ---- the books (BALANCE_CHECK.md §2.3) ----
-- tg_charge: the paid clicks of a merchant's hour in a currency
-- (tg_charge:<merchant>:<currency>:<hour>), tg_balance −x / tg_spent +x;
-- tg_click_back: a booked click found not to count, paid back
-- (tg_click_back:<click>), the other way.
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'wallet_journals_kind_check' AND c.conrelid = 'wallet_journals'::regclass;
    IF NOT ARRAY['tg_charge', 'tg_click_back'] <@ have THEN
        have := ARRAY(SELECT DISTINCT k FROM unnest(have || ARRAY['tg_charge', 'tg_click_back']) k ORDER BY k);
        ALTER TABLE wallet_journals DROP CONSTRAINT wallet_journals_kind_check;
        EXECUTE format('ALTER TABLE wallet_journals ADD CONSTRAINT wallet_journals_kind_check CHECK (kind IN (%s))',
            (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
    END IF;
END $$;
-- +goose StatementEnd
-- W78: they move the 推广金's own accounts only
INSERT INTO wallet_journal_rules (journal_kind, account_kind, legacy) VALUES
    ('tg_charge', 'tg_balance', false), ('tg_charge', 'tg_spent', false),
    ('tg_click_back', 'tg_balance', false), ('tg_click_back', 'tg_spent', false)
    ON CONFLICT DO NOTHING;

-- ---- the platform's switch and floors (TG11, TG17, TG25, TG28, TG39) ----
-- Ads show nowhere until the platform turns them on, for the whole platform
-- (the one row of tg_setup) and for the country.
CREATE TABLE tg_setup (
    one        BOOLEAN PRIMARY KEY DEFAULT true CHECK (one),
    enabled    BOOLEAN NOT NULL DEFAULT false,
    updated_by BIGINT,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO tg_setup (one) VALUES (true);
CREATE TABLE tg_countries (
    country_code TEXT PRIMARY KEY CHECK (country_code ~ '^[A-Z]{2}$'),
    enabled      BOOLEAN NOT NULL DEFAULT false,
    updated_by   BIGINT,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- A country's floor for a kind of place, in its currency, and the least a
-- day's budget may be: rows are only added, the one in force is the latest
-- begun. A higher floor begins 7 days after it is set at the soonest, a
-- lower one at once (TG28).
CREATE TABLE tg_floors (
    id           BIGSERIAL PRIMARY KEY,
    country_code TEXT NOT NULL CHECK (country_code ~ '^[A-Z]{2}$'),
    kind         TEXT NOT NULL CHECK (kind IN ('nearby', 'search', 'services')),
    currency     TEXT NOT NULL CHECK (length(currency) = 3),
    floor        BIGINT NOT NULL CHECK (floor > 0),
    min_daily    BIGINT NOT NULL CHECK (min_daily > 0),
    starts_at    TIMESTAMPTZ NOT NULL,
    note         TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    created_by   BIGINT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX tg_floors_in_force ON tg_floors (country_code, kind, starts_at DESC, id DESC);
-- the Philippines to begin with (the design's examples): ₱1.00 a click near
-- the customer, ₱2.00 in a search, ₱50.00 a day at the least (TG39)
INSERT INTO tg_floors (country_code, kind, currency, floor, min_daily, starts_at, note) VALUES
    ('PH', 'nearby', 'PHP', 100, 5000, now(), '初始'),
    ('PH', 'search', 'PHP', 200, 5000, now(), '初始'),
    ('PH', 'services', 'PHP', 100, 5000, now(), '初始');

-- ---- plans and bids (TG14, TG16, TG17) ----
-- One plan a delivery brand, the owner's: a day's budget in the store's
-- currency, the hours to show in (none: whenever the brand takes orders),
-- on or off. The platform may pause one, with why, never change it (TG52).
CREATE TABLE tg_plans (
    id           BIGSERIAL PRIMARY KEY,
    merchant_id  BIGINT NOT NULL REFERENCES merchants(id),
    branch_id    BIGINT NOT NULL REFERENCES branches(id),
    brand_id     BIGINT NOT NULL UNIQUE REFERENCES brands(id),
    currency     TEXT NOT NULL CHECK (length(currency) = 3),
    daily_budget BIGINT NOT NULL CHECK (daily_budget > 0),
    hours        JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(hours) = 'array'),
    active       BOOLEAN NOT NULL DEFAULT false,
    paused_by    BIGINT,
    paused_at    TIMESTAMPTZ,
    pause_note   TEXT NOT NULL DEFAULT '' CHECK (char_length(pause_note) <= 200),
    created_by   BIGINT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by   BIGINT,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT tg_plans_paused CHECK ((paused_at IS NULL) = (pause_note = ''))
);
CREATE INDEX tg_plans_merchant ON tg_plans (merchant_id);
CREATE INDEX tg_plans_branch ON tg_plans (branch_id);
-- What a plan bids for a click at a kind of place: 附近的店 has no term;
-- the search's terms come with the third batch.
CREATE TABLE tg_bids (
    id      BIGSERIAL PRIMARY KEY,
    plan_id BIGINT NOT NULL REFERENCES tg_plans(id),
    kind    TEXT NOT NULL CHECK (kind IN ('nearby', 'search', 'services')),
    term    TEXT NOT NULL DEFAULT '' CHECK (char_length(term) <= 40),
    bid     BIGINT NOT NULL CHECK (bid > 0),
    status  TEXT NOT NULL DEFAULT 'ok' CHECK (status IN ('ok', 'review', 'refused')),
    UNIQUE (plan_id, kind, term)
);

-- ---- what a plan spent in a day (TG39, TG40, W75) ----
-- The store's day. Held while a click is charged, so that a day never takes
-- more than its budget; stopped once a click would have gone past it.
CREATE TABLE tg_day_spend (
    plan_id BIGINT NOT NULL REFERENCES tg_plans(id),
    day     DATE NOT NULL,
    spent   BIGINT NOT NULL DEFAULT 0 CHECK (spent >= 0),
    clicks  INT NOT NULL DEFAULT 0 CHECK (clicks >= 0),
    stopped BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (plan_id, day)
);

-- ---- clicks (TG26, TG29, TG31–TG38) ----
-- Every click on an ad, paid or not (why not, if not), with what the
-- auction knew when the card was shown: the bid, the quality's three parts
-- and their product, the next one's score (bid × quality, in the
-- currency's smallest unit × 100; none when nobody was next), the floor,
-- and the price. charged: taken out of the 推广金 and the day's budget at
-- the click, booked with the hour's tg_charge (journal_id). budget and
-- spent_before are the day's when it was charged (W75). Found not to
-- count later (backed_at): not booked yet, it never is; booked, a
-- tg_click_back pays it back (back_journal_id). viewer and net are hashes:
-- who it was is never kept (TG59).
CREATE TABLE tg_clicks (
    id              BIGSERIAL PRIMARY KEY,
    plan_id         BIGINT NOT NULL REFERENCES tg_plans(id),
    merchant_id     BIGINT NOT NULL REFERENCES merchants(id),
    branch_id       BIGINT NOT NULL REFERENCES branches(id),
    brand_id        BIGINT NOT NULL REFERENCES brands(id),
    currency        TEXT NOT NULL CHECK (length(currency) = 3),
    kind            TEXT NOT NULL CHECK (kind IN ('nearby', 'search', 'services')),
    term            TEXT NOT NULL DEFAULT '',
    slot            INT NOT NULL CHECK (slot > 0),
    bid             BIGINT NOT NULL CHECK (bid > 0),
    q_e             INT NOT NULL CHECK (q_e > 0),
    q_c             INT NOT NULL CHECK (q_c > 0),
    q_r             INT NOT NULL CHECK (q_r > 0),
    quality         INT NOT NULL CHECK (quality > 0),
    next_score      BIGINT CHECK (next_score > 0),
    floor           BIGINT NOT NULL CHECK (floor > 0),
    price           BIGINT NOT NULL CHECK (price > 0),
    charged         BOOLEAN NOT NULL,
    reason          TEXT NOT NULL DEFAULT '' CHECK (reason IN ('', 'again', 'staff', 'fast', 'net', 'day_cap', 'budget', 'short', 'off')),
    budget          BIGINT CHECK (budget > 0),
    spent_before    BIGINT CHECK (spent_before >= 0),
    day             DATE NOT NULL,
    viewer          TEXT NOT NULL CHECK (viewer <> ''),
    net             TEXT NOT NULL DEFAULT '',
    nonce           TEXT NOT NULL UNIQUE,
    shown_at        TIMESTAMPTZ NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    journal_id      BIGINT REFERENCES wallet_journals(id),
    backed_at       TIMESTAMPTZ,
    backed_by       BIGINT,
    back_note       TEXT NOT NULL DEFAULT '' CHECK (char_length(back_note) <= 200),
    back_journal_id BIGINT REFERENCES wallet_journals(id),
    CONSTRAINT tg_clicks_charged CHECK (charged = (reason = '') AND charged = (budget IS NOT NULL AND spent_before IS NOT NULL)),
    CONSTRAINT tg_clicks_price CHECK (NOT charged OR (price <= bid AND price >= floor AND spent_before + price <= budget)),
    CONSTRAINT tg_clicks_booked CHECK (charged OR (journal_id IS NULL AND backed_at IS NULL)),
    CONSTRAINT tg_clicks_back CHECK ((backed_at IS NULL) = (back_note = '') AND (back_journal_id IS NULL OR (journal_id IS NOT NULL AND backed_at IS NOT NULL)))
);
CREATE INDEX tg_clicks_plan ON tg_clicks (plan_id, id DESC);
CREATE INDEX tg_clicks_merchant ON tg_clicks (merchant_id, id DESC);
CREATE INDEX tg_clicks_branch ON tg_clicks (branch_id, id DESC);
CREATE INDEX tg_clicks_brand ON tg_clicks (brand_id);
CREATE INDEX tg_clicks_unbooked ON tg_clicks (merchant_id, currency) WHERE charged AND journal_id IS NULL AND backed_at IS NULL;
CREATE INDEX tg_clicks_journal ON tg_clicks (journal_id) WHERE journal_id IS NOT NULL;
CREATE INDEX tg_clicks_back_journal ON tg_clicks (back_journal_id) WHERE back_journal_id IS NOT NULL;
CREATE INDEX tg_clicks_viewer ON tg_clicks (viewer, created_at);
CREATE INDEX tg_clicks_net ON tg_clicks (net, created_at) WHERE net <> '';

-- ---- seen on the screen (概况 and, from the third batch, the click rate) ----
-- A card shown counts once (its nonce); the nonces go after two days.
CREATE TABLE tg_shows (
    plan_id BIGINT NOT NULL REFERENCES tg_plans(id),
    kind    TEXT NOT NULL CHECK (kind IN ('nearby', 'search', 'services')),
    term    TEXT NOT NULL DEFAULT '',
    day     DATE NOT NULL,
    shows   INT NOT NULL DEFAULT 0 CHECK (shows >= 0),
    PRIMARY KEY (plan_id, kind, term, day)
);
CREATE TABLE tg_seen (
    nonce   TEXT PRIMARY KEY,
    seen_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX tg_seen_at ON tg_seen (seen_at);

-- +goose Down
DROP TABLE tg_seen;
DROP TABLE tg_shows;
DROP TABLE tg_clicks;
DROP TABLE tg_day_spend;
DROP TABLE tg_bids;
DROP TABLE tg_plans;
DROP TABLE tg_floors;
DROP TABLE tg_countries;
DROP TABLE tg_setup;
DELETE FROM wallet_journal_rules WHERE journal_kind IN ('tg_charge', 'tg_click_back');
