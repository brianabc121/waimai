-- 黄页 常用电话 and the platform's own entries (docs/YELLOW_PAGES_DESIGN.md
-- HY60, HY61, §22.7). 常用电话 are the numbers the platform keeps for a
-- country, or one city of it (报警、急救、使领馆领事保护): its editors check
-- each against the official site every 90 days. An entry the platform lists
-- itself (a consulate, a government office: categories only the platform
-- lists) has its post too, for recommendations, comments and reports, by a
-- third author: the platform.

-- +goose Up

CREATE TABLE yp_hotlines (
    id           BIGSERIAL PRIMARY KEY,
    country_code TEXT NOT NULL CHECK (country_code ~ '^[A-Z]{2}$'),
    -- one city's (its plaza); NULL: the whole country's
    plaza_id     BIGINT REFERENCES plazas(id) ON DELETE CASCADE,
    -- {"zh": ..., "en": ...}
    names        JSONB NOT NULL,
    notes        JSONB NOT NULL DEFAULT '{}',
    -- as it is dialled: 911, +63 2 8231 1033
    phone        TEXT NOT NULL CHECK (phone ~ '^\+?[0-9][0-9 ()-]{1,24}$'),
    -- where it was checked (the official page), for the editors
    source       TEXT NOT NULL DEFAULT '' CHECK (char_length(source) <= 300),
    sort         INT NOT NULL DEFAULT 0,
    checked_at   DATE NOT NULL DEFAULT current_date,
    checked_by   BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX yp_hotlines_country ON yp_hotlines (country_code, sort, id);

-- The Philippines', checked 2026-12-25 against what the embassy said on
-- 2026-05-27 and the consular protection centre on 2026-01-19.
INSERT INTO yp_hotlines (country_code, names, notes, phone, source, sort, checked_at) VALUES
    ('PH', '{"zh": "报警 · 急救 · 火警", "en": "Police · Ambulance · Fire"}',
        '{"zh": "菲律宾全国紧急电话", "en": "The Philippines'' emergency number"}', '911', '', 10, '2026-12-25'),
    ('PH', '{"zh": "中国驻菲律宾使馆 领事保护", "en": "Chinese Embassy in Manila · consular protection"}',
        '{"zh": "遇到冒充使馆的电话先挂断，打这个核实", "en": "Hang up on a call that says it is the embassy, and check here"}',
        '+63 2 8231 1033', 'https://www.chinanews.com.cn/hr/2026/05-27/10629760.shtml', 20, '2026-12-25'),
    ('PH', '{"zh": "外交部全球领事保护与服务应急热线", "en": "China''s consular protection hotline"}',
        '{"zh": "24 小时；热线不会打电话让你转账", "en": "24 hours; it never calls you to transfer money"}',
        '+86 10 12308', 'https://www.news.cn/20260119/853c976fec9348b98f4ef40950cff680/c.html', 30, '2026-12-25');

-- The posts' authors grow where they stand: other threads add to them too.
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'posts_author_check' AND c.conrelid = 'posts'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have || ARRAY['platform']) k ORDER BY k);
    ALTER TABLE posts DROP CONSTRAINT posts_author_check;
    EXECUTE format('ALTER TABLE posts ADD CONSTRAINT posts_author_check CHECK (author IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd
-- the platform's post is of no customer and no store, and only an entry's
ALTER TABLE posts ADD CONSTRAINT posts_platform_yp CHECK (author <> 'platform' OR (yp_id IS NOT NULL AND branch_id IS NULL));

-- +goose Down
ALTER TABLE posts DROP CONSTRAINT posts_platform_yp;
UPDATE yp_entries SET post_id = NULL WHERE post_id IN (SELECT id FROM posts WHERE author = 'platform');
DELETE FROM posts WHERE author = 'platform';
-- +goose StatementBegin
DO $$
DECLARE
    have TEXT[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'posts_author_check' AND c.conrelid = 'posts'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have) k WHERE k <> 'platform' ORDER BY k);
    ALTER TABLE posts DROP CONSTRAINT posts_author_check;
    EXECUTE format('ALTER TABLE posts ADD CONSTRAINT posts_author_check CHECK (author IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd
DROP TABLE yp_hotlines;
