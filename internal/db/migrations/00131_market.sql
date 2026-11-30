-- 二手闲置 (docs/SECONDHAND_JOBS_DESIGN.md §6, second part): a customer who
-- has had an order lists something of their own to sell or give away; others
-- near find it, and talk to the seller in a conversation of the listing
-- (deal_threads, made in 00130), meet in person and pay there. Nothing is
-- paid on the platform: the price is a number to show (§16.6).

-- +goose Up

-- One listing. Where it is: the exact point never leaves the server (§10);
-- the name of the area and a point moved 300–500 m are what is shown.
-- status is what the platform's checks did with it (as a job's), phase what
-- the seller did: selling, reserved, sold, taken off, or past its days.
CREATE TABLE market_listings (
    id           BIGSERIAL PRIMARY KEY,
    customer_id  BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    -- the city it is in (the plaza's), for the city's state (§9)
    plaza_id     BIGINT REFERENCES plazas(id) ON DELETE SET NULL,
    country_code TEXT NOT NULL CHECK (country_code ~ '^[A-Z]{2}$'),
    category     TEXT NOT NULL CHECK (category ~ '^[a-z_]{2,20}$'),
    title        TEXT NOT NULL CHECK (char_length(title) BETWEEN 1 AND 30),
    body         TEXT NOT NULL DEFAULT '' CHECK (char_length(body) <= 1000),
    lang         TEXT NOT NULL DEFAULT '',
    condition    TEXT NOT NULL CHECK (condition IN ('new', 'like_new', 'light', 'worn', 'broken')),
    -- in the minor unit of the country's money; 0 and free when given away (§6.3: never "ask me")
    price        BIGINT NOT NULL DEFAULT 0 CHECK (price >= 0),
    currency     TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    free         BOOLEAN NOT NULL DEFAULT false,
    haggle       BOOLEAN NOT NULL DEFAULT false,
    -- the seller can bring it, paid on meeting; where to
    deliver      BOOLEAN NOT NULL DEFAULT false,
    deliver_note TEXT NOT NULL DEFAULT '' CHECK (char_length(deliver_note) <= 60),
    -- 回国清仓: the day the seller leaves the country
    leaving_on   DATE,
    -- [{url, w, h}]: the seller's uploads (post_photos)
    photos       JSONB NOT NULL DEFAULT '[]',
    lat          DOUBLE PRECISION NOT NULL,
    lng          DOUBLE PRECISION NOT NULL,
    area         TEXT NOT NULL DEFAULT '' CHECK (char_length(area) <= 60),
    shown_lat    DOUBLE PRECISION NOT NULL,
    shown_lng    DOUBLE PRECISION NOT NULL,
    status       TEXT NOT NULL CHECK (status IN ('pending', 'published', 'folded', 'removed', 'deleted')),
    held         BOOLEAN NOT NULL DEFAULT false,
    phase        TEXT NOT NULL DEFAULT 'selling' CHECK (phase IN ('selling', 'reserved', 'sold', 'off', 'expired')),
    -- why the platform looks first: new_seller, low_price, high_price, same_photo, words, struck, strict
    flags        TEXT[] NOT NULL DEFAULT '{}',
    -- who it was sold to, of those who talked about it; NULL and sold: elsewhere
    sold_to      BIGINT REFERENCES customers(id) ON DELETE SET NULL,
    sold_at      TIMESTAMPTZ,
    views        INT NOT NULL DEFAULT 0,
    wants        INT NOT NULL DEFAULT 0,
    deals        INT NOT NULL DEFAULT 0,
    -- the title as compared for "the same thing again in a day" (§9)
    same_key     TEXT NOT NULL DEFAULT '',
    idem_key     TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at TIMESTAMPTZ,
    expires_at   TIMESTAMPTZ NOT NULL,
    -- "还在卖吗？" three days before the end, once a round of days
    reminded_at  TIMESTAMPTZ,
    gone_at      TIMESTAMPTZ
);
CREATE UNIQUE INDEX market_listings_idem ON market_listings (customer_id, idem_key) WHERE idem_key <> '';
CREATE INDEX market_listings_live ON market_listings (lat, lng) WHERE status = 'published' AND phase IN ('selling', 'reserved');
CREATE INDEX market_listings_customer ON market_listings (customer_id, id DESC);
CREATE INDEX market_listings_ending ON market_listings (expires_at) WHERE phase IN ('selling', 'reserved');
CREATE INDEX market_listings_same ON market_listings (same_key, created_at) WHERE same_key <> '';

-- 想要 (§6.2): kept like a favourite; the count shows on the listing.
CREATE TABLE market_wants (
    listing_id  BIGINT NOT NULL REFERENCES market_listings(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (listing_id, customer_id)
);
CREATE INDEX market_wants_customer ON market_wants (customer_id, created_at DESC);

-- who saw a listing, counted once each (§6.8)
CREATE TABLE market_views (
    listing_id  BIGINT NOT NULL REFERENCES market_listings(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    PRIMARY KEY (listing_id, customer_id)
);

-- The conversation of a listing: one per listing and buyer.
ALTER TABLE deal_threads ADD CONSTRAINT deal_threads_listing_id_fkey
    FOREIGN KEY (listing_id) REFERENCES market_listings(id) ON DELETE CASCADE;
ALTER TABLE deal_threads ADD CONSTRAINT deal_threads_listing_check CHECK ((kind = 'listing') = (listing_id IS NOT NULL));
CREATE UNIQUE INDEX deal_threads_listing ON deal_threads (listing_id, customer_id) WHERE listing_id IS NOT NULL;

-- 停用二手 (§8.6): no listing, no new conversation, until then; ordering goes on.
ALTER TABLE community_profiles ADD COLUMN market_off_until TIMESTAMPTZ;

-- Listings go through the community's queue too, with the reasons of a
-- listing (§8.5); a listing's conversation has pictures and the card to meet
-- (§6.4). Other migrations change these lists too and may run before or after
-- this one (客户群 adds 'gmsg' and 'group'), so this adds to whatever list is
-- there instead of writing the list out.
-- +goose StatementBegin
DO $$
DECLARE r record; have text[];
BEGIN
    FOR r IN SELECT * FROM (VALUES
            ('content_reports', 'content_reports_target_kind_check', 'target_kind', ARRAY['listing']),
            ('content_reports', 'content_reports_reason_check', 'reason', ARRAY['banned', 'untrue', 'sold']),
            ('moderation_cases', 'moderation_cases_target_kind_check', 'target_kind', ARRAY['listing']),
            ('moderation_actions', 'moderation_actions_target_kind_check', 'target_kind', ARRAY['listing']),
            ('moderation_actions', 'moderation_actions_kind_check', 'kind', ARRAY['market_off']),
            ('customer_messages', 'customer_messages_kind_check', 'kind', ARRAY['market']),
            ('deal_messages', 'deal_messages_kind_check', 'kind', ARRAY['photo', 'meet'])) v(tbl, con, col, more) LOOP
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
DELETE FROM customer_messages WHERE kind = 'market';
DELETE FROM moderation_actions WHERE kind = 'market_off' OR target_kind = 'listing';
DELETE FROM moderation_cases WHERE target_kind = 'listing';
DELETE FROM content_reports WHERE target_kind = 'listing' OR reason IN ('banned', 'untrue', 'sold');
DELETE FROM deal_messages WHERE kind IN ('photo', 'meet');
-- +goose StatementBegin
DO $$
DECLARE r record; have text[];
BEGIN
    FOR r IN SELECT * FROM (VALUES
            ('content_reports', 'content_reports_target_kind_check', 'target_kind', ARRAY['listing']),
            ('content_reports', 'content_reports_reason_check', 'reason', ARRAY['banned', 'untrue', 'sold']),
            ('moderation_cases', 'moderation_cases_target_kind_check', 'target_kind', ARRAY['listing']),
            ('moderation_actions', 'moderation_actions_target_kind_check', 'target_kind', ARRAY['listing']),
            ('moderation_actions', 'moderation_actions_kind_check', 'kind', ARRAY['market_off']),
            ('customer_messages', 'customer_messages_kind_check', 'kind', ARRAY['market']),
            ('deal_messages', 'deal_messages_kind_check', 'kind', ARRAY['photo', 'meet'])) v(tbl, con, col, more) LOOP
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
ALTER TABLE community_profiles DROP COLUMN market_off_until;
DELETE FROM deal_threads WHERE kind = 'listing';
DROP INDEX deal_threads_listing;
ALTER TABLE deal_threads DROP CONSTRAINT deal_threads_listing_check;
ALTER TABLE deal_threads DROP CONSTRAINT deal_threads_listing_id_fkey;
DROP TABLE market_views;
DROP TABLE market_wants;
DROP TABLE market_listings;
