-- +goose Up
-- 广场竞价推广第二批上②（docs/LISTING_ADS_DESIGN.md §6、§7.2、§8.2、§9.2，
-- 规则 TG74–TG77、TG80、TG81、TG89–TG91、TG95、TG98）：个人的“推一推”。
-- 一个人推自己的房源、黄页、二手闲置：每天最多花多少、推几天、出价；点了才收钱，
-- 当场从那天的上限、一共的上限和个人推广金可用的里减，整点一张 tgc_charge（W81），
-- 一天收的不超过每天、一共收的不超过每天 × 天数（W82，TG-S21）。
-- 商家的点击照旧记在 tg_clicks（不动）；个人的记在 tgc_clicks，两边一起去重。

-- ---- 推一推 (TG80): one listing of a person, a few days ----
-- channel and target: what is promoted; kind: its bid's (a home's by its
-- tab, TG78); daily the most a day, days how many, bid the most a click
-- (the suggested bid when it began unless the person set one, TG81);
-- on until ends_at, stopped (by the person, the platform, a refund asked)
-- or ended. One on at a time a listing; five a person (in the code, held).
CREATE TABLE tg_boosts (
    id           BIGSERIAL PRIMARY KEY,
    customer_id  BIGINT NOT NULL REFERENCES customers(id),
    channel      TEXT NOT NULL CHECK (channel IN ('homes', 'yp', 'market')),
    target_kind  TEXT NOT NULL CHECK (target_kind IN ('house', 'yp', 'market')),
    target_id    BIGINT NOT NULL,
    kind         TEXT NOT NULL CHECK (kind IN ('homes_rent', 'homes_sale', 'homes_biz', 'yp', 'market')),
    country_code TEXT NOT NULL CHECK (country_code ~ '^[A-Z]{2}$'),
    currency     TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    tz           TEXT NOT NULL,
    daily        BIGINT NOT NULL CHECK (daily > 0),
    days         INT NOT NULL CHECK (days IN (1, 3, 7, 14)),
    bid          BIGINT NOT NULL CHECK (bid > 0),
    suggested    BIGINT NOT NULL CHECK (suggested > 0),
    starts_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    ends_at      TIMESTAMPTZ NOT NULL,
    status       TEXT NOT NULL DEFAULT 'on' CHECK (status IN ('on', 'stopped', 'ended')),
    stopped_at   TIMESTAMPTZ,
    -- self, platform (with why, TG98), refund (退回 asked, TG95), gone (the
    -- listing cannot be promoted any more)
    stopped_by   TEXT NOT NULL DEFAULT '' CHECK (stopped_by IN ('', 'self', 'platform', 'refund', 'gone')),
    stop_note    TEXT NOT NULL DEFAULT '' CHECK (char_length(stop_note) <= 200),
    stopped_user BIGINT REFERENCES users(id),
    idem_key     TEXT NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT tg_boosts_ends CHECK (ends_at = starts_at + make_interval(days => days)),
    CONSTRAINT tg_boosts_target CHECK ((channel = 'homes') = (target_kind = 'house') AND (channel = 'yp') = (target_kind = 'yp')
        AND (channel = 'homes') = (kind IN ('homes_rent', 'homes_sale', 'homes_biz')) AND (channel = 'yp') = (kind = 'yp')),
    CONSTRAINT tg_boosts_stopped CHECK ((status = 'stopped') = (stopped_at IS NOT NULL) AND (status = 'stopped') = (stopped_by <> '')
        AND (stopped_by <> 'platform' OR (stop_note <> '' AND stopped_user IS NOT NULL)))
);
CREATE UNIQUE INDEX tg_boosts_idem ON tg_boosts (customer_id, idem_key);
CREATE UNIQUE INDEX tg_boosts_one ON tg_boosts (target_kind, target_id) WHERE status = 'on';
CREATE INDEX tg_boosts_on ON tg_boosts (channel, target_kind, target_id) WHERE status = 'on';
CREATE INDEX tg_boosts_customer ON tg_boosts (customer_id, id DESC);

-- a 推一推's day (the person's country's time zone): what it took, how many
-- clicks; stopped once a click would pass the day's most (TG89)
CREATE TABLE tgc_day_spend (
    boost_id BIGINT NOT NULL REFERENCES tg_boosts(id),
    day      DATE NOT NULL,
    spent    BIGINT NOT NULL DEFAULT 0 CHECK (spent >= 0),
    clicks   INT NOT NULL DEFAULT 0 CHECK (clicks >= 0),
    stopped  BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (boost_id, day)
);

-- a 推一推's ad seen, a day (its numbers)
CREATE TABLE tgc_shows (
    boost_id BIGINT NOT NULL REFERENCES tg_boosts(id),
    day      DATE NOT NULL,
    shows    INT NOT NULL DEFAULT 0 CHECK (shows >= 0),
    PRIMARY KEY (boost_id, day)
);

-- ---- a click on a person's ad (TG90, TG91) ----
-- As tg_clicks: what the card said (the bid, E C R, the next score, the
-- floor, the price), charged or why not; charged ones with the day's most
-- and what the day took before it (budget, spent_before) and the whole
-- 推一推's (total, total_before); booked on the hour's tgc_charge, or
-- taken back (tgc_click_back when booked).
CREATE TABLE tgc_clicks (
    id              BIGSERIAL PRIMARY KEY,
    boost_id        BIGINT NOT NULL REFERENCES tg_boosts(id),
    customer_id     BIGINT NOT NULL REFERENCES customers(id),
    currency        TEXT NOT NULL CHECK (length(currency) = 3),
    channel         TEXT NOT NULL CHECK (channel IN ('homes', 'yp', 'market')),
    target_kind     TEXT NOT NULL CHECK (target_kind IN ('house', 'yp', 'market')),
    target_id       BIGINT NOT NULL,
    kind            TEXT NOT NULL CHECK (kind IN ('homes_rent', 'homes_sale', 'homes_biz', 'yp', 'market')),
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
    -- self: the person's own click (TG91)
    reason          TEXT NOT NULL DEFAULT '' CHECK (reason IN ('', 'again', 'self', 'staff', 'fast', 'net', 'day_cap', 'budget', 'total', 'short', 'off')),
    budget          BIGINT CHECK (budget > 0),
    spent_before    BIGINT CHECK (spent_before >= 0),
    total           BIGINT CHECK (total > 0),
    total_before    BIGINT CHECK (total_before >= 0),
    day             DATE NOT NULL,
    viewer          TEXT CHECK (viewer <> ''),
    net             TEXT NOT NULL DEFAULT '',
    nonce           TEXT NOT NULL UNIQUE,
    shown_at        TIMESTAMPTZ NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    journal_id      BIGINT REFERENCES wallet_journals(id),
    backed_at       TIMESTAMPTZ,
    backed_by       BIGINT,
    back_note       TEXT NOT NULL DEFAULT '' CHECK (char_length(back_note) <= 200),
    back_journal_id BIGINT REFERENCES wallet_journals(id),
    forgot_at       TIMESTAMPTZ,
    CONSTRAINT tgc_clicks_viewer CHECK ((viewer IS NULL) = (forgot_at IS NOT NULL)),
    CONSTRAINT tgc_clicks_charged CHECK (charged = (reason = '')
        AND charged = (budget IS NOT NULL AND spent_before IS NOT NULL AND total IS NOT NULL AND total_before IS NOT NULL)),
    CONSTRAINT tgc_clicks_price CHECK (NOT charged OR (price <= bid AND price >= floor AND spent_before + price <= budget
        AND total_before + price <= total)),
    CONSTRAINT tgc_clicks_booked CHECK (charged OR (journal_id IS NULL AND backed_at IS NULL)),
    CONSTRAINT tgc_clicks_back CHECK ((backed_at IS NULL) = (back_note = '') AND (back_journal_id IS NULL OR (journal_id IS NOT NULL AND backed_at IS NOT NULL)))
);
CREATE INDEX tgc_clicks_boost ON tgc_clicks (boost_id, created_at);
CREATE INDEX tgc_clicks_customer ON tgc_clicks (customer_id, id DESC);
CREATE INDEX tgc_clicks_unbooked ON tgc_clicks (created_at) WHERE charged AND journal_id IS NULL AND backed_at IS NULL;
CREATE INDEX tgc_clicks_viewer ON tgc_clicks (viewer, created_at) WHERE viewer IS NOT NULL;
CREATE INDEX tgc_clicks_target ON tgc_clicks (viewer, target_kind, target_id, created_at) WHERE viewer IS NOT NULL;
CREATE INDEX tgc_clicks_net ON tgc_clicks (net, created_at) WHERE net <> '';
CREATE INDEX tgc_clicks_journal ON tgc_clicks (journal_id) WHERE journal_id IS NOT NULL;

-- 申诉 (TG38): a person's click they say should not have been paid; the
-- platform lets it through (tgc_click_back) or refuses with why
CREATE TABLE tgc_appeals (
    id          BIGSERIAL PRIMARY KEY,
    click_id    BIGINT NOT NULL UNIQUE REFERENCES tgc_clicks(id),
    customer_id BIGINT NOT NULL REFERENCES customers(id),
    note        TEXT NOT NULL CHECK (char_length(note) BETWEEN 2 AND 200),
    status      TEXT NOT NULL DEFAULT 'asked' CHECK (status IN ('asked', 'backed', 'refused')),
    answer      TEXT NOT NULL DEFAULT '' CHECK (char_length(answer) <= 200),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    decided_by  BIGINT REFERENCES users(id),
    decided_at  TIMESTAMPTZ,
    CONSTRAINT tgc_appeals_decided CHECK ((status = 'asked') = (decided_at IS NULL) AND (status <> 'refused' OR answer <> ''))
);
CREATE INDEX tgc_appeals_asked ON tgc_appeals (created_at) WHERE status = 'asked';

-- 禁投 a person (§9.4): no 推一推 of theirs shows, none may begin
CREATE TABLE tgc_blocks (
    id          BIGSERIAL PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES customers(id),
    note        TEXT NOT NULL CHECK (char_length(note) BETWEEN 2 AND 200),
    until       TIMESTAMPTZ,
    created_by  BIGINT REFERENCES users(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    lifted_at   TIMESTAMPTZ,
    lifted_by   BIGINT REFERENCES users(id),
    lift_note   TEXT NOT NULL DEFAULT '' CHECK (char_length(lift_note) <= 200),
    CONSTRAINT tgc_blocks_until CHECK (until IS NULL OR until > created_at),
    CONSTRAINT tgc_blocks_lifted CHECK ((lifted_at IS NULL) = (lifted_by IS NULL) AND (lifted_at IS NULL OR lift_note <> ''))
);
CREATE INDEX tgc_blocks_customer ON tgc_blocks (customer_id) WHERE lifted_at IS NULL;
-- +goose StatementBegin
CREATE FUNCTION tgc_blocked(p_customer BIGINT) RETURNS BOOLEAN LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM tgc_blocks WHERE customer_id = p_customer AND lifted_at IS NULL AND (until IS NULL OR until > now()))
$$;
-- +goose StatementEnd

-- told once (TG-S24): a person's 推广金 cannot pay one more click of a
-- 推一推 that is on; the mark goes once it can, to tell again
CREATE TABLE tgc_tells (
    customer_id BIGINT NOT NULL REFERENCES customers(id),
    currency    TEXT NOT NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('out')),
    available   BIGINT NOT NULL,
    told_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, currency, kind)
);

-- ---- 二手's categories (TG77): all may be promoted; the platform turns
-- one off (no). The categories are words (market_listings.category), not
-- the directory's ids, so they have a table of their own.
CREATE TABLE tg_market_cats (
    category   TEXT PRIMARY KEY CHECK (category ~ '^[a-z_]{2,20}$'),
    rule       TEXT NOT NULL CHECK (rule IN ('ok', 'no')),
    note       TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    updated_by BIGINT,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- ---- 二手 (TG84): how it is handed over, what it cost new ----
-- meet_note: where to meet (见面点), with deliver (送上门) how it is
-- handed over; orig_price what it cost new, bought_on the month it was
-- bought (写了原价或买了多久)
ALTER TABLE market_listings
    ADD COLUMN meet_note  TEXT NOT NULL DEFAULT '' CHECK (char_length(meet_note) <= 60),
    ADD COLUMN orig_price BIGINT CHECK (orig_price > 0),
    ADD COLUMN bought_on  DATE CHECK (bought_on IS NULL OR extract(day FROM bought_on) = 1);

-- +goose Down
ALTER TABLE market_listings DROP COLUMN bought_on, DROP COLUMN orig_price, DROP COLUMN meet_note;
DROP TABLE tg_market_cats;
DROP TABLE tgc_tells;
DROP FUNCTION tgc_blocked(BIGINT);
DROP TABLE tgc_blocks;
DROP TABLE tgc_appeals;
DROP TABLE tgc_clicks;
DROP TABLE tgc_shows;
DROP TABLE tgc_day_spend;
DROP TABLE tg_boosts;
