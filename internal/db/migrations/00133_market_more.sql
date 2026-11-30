-- 二手闲置和求职招聘第三批 (docs/SECONDHAND_JOBS_DESIGN.md §6.5, §6.6, §6.7,
-- §6.3): stores that are a place to meet, the reviews after a sale, the
-- help that fills a listing in from its picture, and who heard a listing
-- got cheaper.

-- +goose Up

-- 见面点 (§6.5): the store says it is a public place where second-hand
-- buyers and sellers may meet; the card to meet suggests it to people near.
ALTER TABLE branches ADD COLUMN meet_spot BOOLEAN NOT NULL DEFAULT false;
CREATE INDEX branches_meet_spot ON branches (lat, lng) WHERE meet_spot AND deleted_at IS NULL;

-- 成交互评 (§6.7): once the seller says who bought it, each side reviews the
-- other once, within days. role is what the reviewed one was: a buyer's
-- review of the seller is role 'seller', shown on the seller's card; a
-- seller's review of a buyer is role 'buyer', shown to sellers only.
CREATE TABLE market_reviews (
    id         BIGSERIAL PRIMARY KEY,
    listing_id BIGINT NOT NULL REFERENCES market_listings(id) ON DELETE CASCADE,
    thread_id  BIGINT REFERENCES deal_threads(id) ON DELETE SET NULL,
    from_id    BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    to_id      BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    role       TEXT NOT NULL CHECK (role IN ('seller', 'buyer')),
    rating     TEXT NOT NULL CHECK (rating IN ('good', 'ok', 'bad')),
    body       TEXT NOT NULL DEFAULT '' CHECK (char_length(body) <= 100),
    status     TEXT NOT NULL DEFAULT 'published' CHECK (status IN ('published', 'removed')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (listing_id, from_id)
);
CREATE INDEX market_reviews_to ON market_reviews (to_id, role) WHERE status = 'published';

-- AI 帮填 (§6.3, Q14): how many times a customer asked today
CREATE TABLE market_fills (
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    day         DATE NOT NULL,
    n           INT NOT NULL DEFAULT 0,
    PRIMARY KEY (customer_id, day)
);

-- 降价提醒 (§6.6): the last time those who want it heard it got cheaper
ALTER TABLE market_listings ADD COLUMN cheaper_at TIMESTAMPTZ;

-- a review can be reported; it is never deleted by its writer (§6.7). Other
-- migrations change these lists too, in any order, so this adds to them.
-- +goose StatementBegin
DO $$
DECLARE r record; have text[];
BEGIN
    FOR r IN SELECT * FROM (VALUES
            ('content_reports', 'content_reports_target_kind_check', 'target_kind', ARRAY['review']),
            ('moderation_cases', 'moderation_cases_target_kind_check', 'target_kind', ARRAY['review']),
            ('moderation_actions', 'moderation_actions_target_kind_check', 'target_kind', ARRAY['review'])) v(tbl, con, col, more) LOOP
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
DELETE FROM moderation_actions WHERE target_kind = 'review';
DELETE FROM moderation_cases WHERE target_kind = 'review';
DELETE FROM content_reports WHERE target_kind = 'review';
-- +goose StatementBegin
DO $$
DECLARE r record; have text[];
BEGIN
    FOR r IN SELECT * FROM (VALUES
            ('content_reports', 'content_reports_target_kind_check', 'target_kind', ARRAY['review']),
            ('moderation_cases', 'moderation_cases_target_kind_check', 'target_kind', ARRAY['review']),
            ('moderation_actions', 'moderation_actions_target_kind_check', 'target_kind', ARRAY['review'])) v(tbl, con, col, more) LOOP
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
ALTER TABLE market_listings DROP COLUMN cheaper_at;
DROP TABLE market_fills;
DROP TABLE market_reviews;
DROP INDEX branches_meet_spot;
ALTER TABLE branches DROP COLUMN meet_spot;
