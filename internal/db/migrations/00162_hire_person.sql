-- 求职招聘开放给个人 (docs/OPEN_HIRING_DESIGN.md, second part): a person
-- posts a job for their home or a one-off job (家政、育儿照护、家教、私人司机、
-- 请师傅、临时帮工) from their customer account. The place of work is kept
-- exactly on the server and shown only as the area and a point some hundred
-- metres off; the door number goes on the interview card of the one
-- applicant it is for. A job is of a store (branch_id) or of a person
-- (customer_id), never both.

-- +goose Up

ALTER TABLE hire_posts ALTER COLUMN branch_id DROP NOT NULL;
ALTER TABLE hire_posts
    ADD COLUMN poster       TEXT NOT NULL DEFAULT 'store' CHECK (poster IN ('store', 'person')),
    ADD COLUMN customer_id  BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    -- the name on the job (陈太太, Mr. Tan), never a link to their page
    ADD COLUMN poster_name  TEXT NOT NULL DEFAULT '' CHECK (char_length(poster_name) <= 20),
    -- where a person's job is: its country and city (a store's are the store's)
    ADD COLUMN country_code TEXT NOT NULL DEFAULT '' CHECK (country_code ~ '^([A-Z]{2})?$'),
    ADD COLUMN city         TEXT NOT NULL DEFAULT '' CHECK (char_length(city) <= 60),
    -- the place of work: the real point and the door (the server's only),
    -- the area and the point shown (300–500 m off)
    ADD COLUMN place_lat    DOUBLE PRECISION,
    ADD COLUMN place_lng    DOUBLE PRECISION,
    ADD COLUMN place_addr   TEXT NOT NULL DEFAULT '' CHECK (char_length(place_addr) <= 120),
    ADD COLUMN place_area   TEXT NOT NULL DEFAULT '' CHECK (char_length(place_area) <= 60),
    ADD COLUMN pub_lat      DOUBLE PRECISION,
    ADD COLUMN pub_lng      DOUBLE PRECISION,
    -- living in the employer's home (家政、育儿照护): every one is looked at first (§6.2)
    ADD COLUMN live_in      BOOLEAN NOT NULL DEFAULT false,
    ADD CONSTRAINT hire_posts_who_check CHECK (
        (poster = 'store') = (branch_id IS NOT NULL)
        AND (poster = 'person') = (customer_id IS NOT NULL)
        AND (poster = 'store' OR (place_lat IS NOT NULL AND place_lng IS NOT NULL AND pub_lat IS NOT NULL AND pub_lng IS NOT NULL
            AND country_code <> '')));
CREATE INDEX hire_posts_customer ON hire_posts (customer_id, created_at DESC) WHERE customer_id IS NOT NULL;
-- the same description by another poster in a week (同文多号, §7.2)
CREATE INDEX hire_posts_body ON hire_posts (md5(body), created_at) WHERE char_length(body) >= 20;

-- An application to a person's job: the poster is the customer who posted it.
ALTER TABLE hire_applications ALTER COLUMN branch_id DROP NOT NULL;
ALTER TABLE hire_applications
    ADD COLUMN poster_id BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    ADD CONSTRAINT hire_applications_who_check CHECK ((branch_id IS NULL) <> (poster_id IS NULL));
CREATE INDEX hire_applications_poster ON hire_applications (poster_id, status, created_at DESC) WHERE poster_id IS NOT NULL;

-- A person said they are 18 or more and take the rules of posting jobs
-- (§4.2); the platform stops a person posting jobs until then (§7.3,
-- 9999-12-31 for ever); when they last opened their applications.
ALTER TABLE customers
    ADD COLUMN hire_ok_at     TIMESTAMPTZ,
    ADD COLUMN hire_off_until TIMESTAMPTZ,
    ADD COLUMN hire_seen_at   TIMESTAMPTZ;

-- People post jobs in a country (Q15: where jobs are on); a number not of
-- the country holds every job of theirs for a look (Q3).
ALTER TABLE channel_countries
    ADD COLUMN hire_person             BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN hire_foreign_phone_hold BOOLEAN NOT NULL DEFAULT true;

-- Stopping a person posting jobs, and a job reported for passing itself off
-- as another company or person (§7.3). Other migrations change these lists
-- too, so this adds to whatever list is there.
-- +goose StatementBegin
DO $$
DECLARE r record; have text[];
BEGIN
    FOR r IN SELECT * FROM (VALUES
            ('content_reports', 'content_reports_reason_check', 'reason', ARRAY['impersonate']),
            ('moderation_actions', 'moderation_actions_kind_check', 'kind', ARRAY['hire_off_customer'])) v(tbl, con, col, more) LOOP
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
DELETE FROM moderation_actions WHERE kind = 'hire_off_customer';
DELETE FROM content_reports WHERE reason = 'impersonate';
-- +goose StatementBegin
DO $$
DECLARE r record; have text[];
BEGIN
    FOR r IN SELECT * FROM (VALUES
            ('content_reports', 'content_reports_reason_check', 'reason', ARRAY['impersonate']),
            ('moderation_actions', 'moderation_actions_kind_check', 'kind', ARRAY['hire_off_customer'])) v(tbl, con, col, more) LOOP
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
ALTER TABLE channel_countries DROP COLUMN hire_foreign_phone_hold, DROP COLUMN hire_person;
ALTER TABLE customers DROP COLUMN hire_seen_at, DROP COLUMN hire_off_until, DROP COLUMN hire_ok_at;
DELETE FROM hire_applications WHERE poster_id IS NOT NULL;
DROP INDEX hire_applications_poster;
ALTER TABLE hire_applications DROP CONSTRAINT hire_applications_who_check, DROP COLUMN poster_id;
ALTER TABLE hire_applications ALTER COLUMN branch_id SET NOT NULL;
DELETE FROM hire_posts WHERE poster = 'person';
DROP INDEX hire_posts_body;
DROP INDEX hire_posts_customer;
ALTER TABLE hire_posts DROP CONSTRAINT hire_posts_who_check, DROP COLUMN live_in, DROP COLUMN pub_lng, DROP COLUMN pub_lat,
    DROP COLUMN place_area, DROP COLUMN place_addr, DROP COLUMN place_lng, DROP COLUMN place_lat, DROP COLUMN city, DROP COLUMN country_code,
    DROP COLUMN poster_name, DROP COLUMN customer_id, DROP COLUMN poster;
ALTER TABLE hire_posts ALTER COLUMN branch_id SET NOT NULL;
