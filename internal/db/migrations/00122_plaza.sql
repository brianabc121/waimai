-- The plaza (docs/FEED_PLAZA_DESIGN.md, second part, §7–§10, §12, §13):
-- cities made from the stores' places, which the platform merges, names and
-- opens; what customers write there, with the store they ordered from and
-- the products they had; people's pages and who may see them; blocking; the
-- state of a city, the countries, and the platform's switch that stops all
-- customers writing.

-- +goose Up

-- A city of the plaza: one or more cities of the stores' addresses
-- (plaza_cities), named in each language by the platform (§10.2).
CREATE TABLE plazas (
    id           BIGSERIAL PRIMARY KEY,
    country_code TEXT NOT NULL CHECK (country_code ~ '^[A-Z]{2}$'),
    -- the name in Chinese (the platform's), and in the other languages
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    names        JSONB NOT NULL DEFAULT '{}',
    -- auto: shown once it has enough stores (§10.2); on, off: the platform says
    open         TEXT NOT NULL DEFAULT 'auto' CHECK (open IN ('auto', 'on', 'off')),
    -- §12.4: normal, slow, strict (all held), readonly (no customer writing)
    state        TEXT NOT NULL DEFAULT 'normal' CHECK (state IN ('normal', 'slow', 'strict', 'readonly')),
    -- back to normal then, when set
    state_until  TIMESTAMPTZ,
    state_by     BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Which cities of the addresses make up a city of the plaza: one city of an
-- address belongs to one city of the plaza only (§10.2).
CREATE TABLE plaza_cities (
    country_code TEXT NOT NULL,
    province     TEXT NOT NULL,
    city         TEXT NOT NULL,
    plaza_id     BIGINT NOT NULL REFERENCES plazas(id) ON DELETE CASCADE,
    PRIMARY KEY (country_code, province, city)
);
CREATE INDEX plaza_cities_plaza ON plaza_cities (plaza_id);

-- What a country allows (§13.3, Q27, Q28): customers writing (open), store
-- posts only (stores), or no plaza (closed); the age to say, when higher than
-- the platform's; and, for Vietnam, the phone numbers that may write.
CREATE TABLE plaza_countries (
    country_code TEXT PRIMARY KEY CHECK (country_code ~ '^[A-Z]{2}$'),
    mode         TEXT NOT NULL DEFAULT 'stores' CHECK (mode IN ('open', 'stores', 'closed')),
    age_min      INT CHECK (age_min BETWEEN 13 AND 21),
    -- only numbers starting with this write (e.g. +84); '' for any
    phone_prefix TEXT NOT NULL DEFAULT '' CHECK (phone_prefix ~ '^(\+[0-9]{1,4})?$'),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by   BIGINT REFERENCES users(id) ON DELETE SET NULL
);
-- Vietnam asks for a Vietnamese number (Q28)
INSERT INTO plaza_countries (country_code, mode, phone_prefix) VALUES ('VN', 'stores', '+84');

-- The plaza's side of a post.
ALTER TABLE posts
    -- the city it is in: the store's, or where the customer wrote it (§10.4)
    ADD COLUMN plaza_id     BIGINT REFERENCES plazas(id) ON DELETE SET NULL,
    -- in the plaza (§7.5): in; held for the platform first (a store's, Q7);
    -- ask: a store's post waiting for its time, to go there then; out: not
    -- the store's one of the day, or kept out (§11.4); '' never asked to go
    ADD COLUMN plaza        TEXT NOT NULL DEFAULT '' CHECK (plaza IN ('', 'ask', 'in', 'held', 'out')),
    -- the store's business day it went to the plaza on (one a store a day)
    ADD COLUMN plaza_day    DATE,
    -- 晒单, 求推荐, 新店, 优惠, 商家动态 … (§7.2)
    ADD COLUMN topic        TEXT NOT NULL DEFAULT '',
    -- a customer's post about a store they ordered from (§8.2): the brand,
    -- the order (never shown), and the products they had ("同款")
    ADD COLUMN tag_brand_id BIGINT REFERENCES brands(id) ON DELETE SET NULL,
    ADD COLUMN tag_order_id BIGINT REFERENCES orders(id) ON DELETE SET NULL,
    ADD COLUMN tag_items    JSONB NOT NULL DEFAULT '[]',
    -- the text as compared for "the same again" (§12.3)
    ADD COLUMN same_key     TEXT NOT NULL DEFAULT '';
CREATE INDEX posts_plaza ON posts (plaza_id, publish_at DESC) WHERE status = 'published' AND plaza = 'in';
CREATE INDEX posts_plaza_branch ON posts (branch_id, publish_at DESC) WHERE status = 'published' AND plaza = 'in';
CREATE INDEX posts_plaza_day ON posts (branch_id, plaza_day) WHERE plaza IN ('in', 'held');
CREATE INDEX posts_same ON posts (same_key, created_at) WHERE same_key <> '';
ALTER TABLE post_comments ADD COLUMN same_key TEXT NOT NULL DEFAULT '';
CREATE INDEX post_comments_same ON post_comments (same_key, created_at) WHERE same_key <> '';

-- A customer's picture of a post (§8.2): shrunk and without its location
-- by the browser; hash is a fingerprint, to find the same picture again (§12.3).
CREATE TABLE post_photos (
    token       TEXT PRIMARY KEY,
    customer_id BIGINT REFERENCES customers(id) ON DELETE SET NULL,
    image       BYTEA,
    object      TEXT,
    w           INT NOT NULL DEFAULT 0,
    h           INT NOT NULL DEFAULT 0,
    hash        BIGINT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (image IS NOT NULL OR object IS NOT NULL)
);
CREATE INDEX post_photos_customer ON post_photos (customer_id, created_at);
CREATE INDEX post_photos_hash ON post_photos (created_at) WHERE hash IS NOT NULL;

-- A customer's page and who may see it (§9.2).
ALTER TABLE community_profiles
    ADD COLUMN visibility   TEXT NOT NULL DEFAULT 'all' CHECK (visibility IN ('all', 'month', 'self')),
    ADD COLUMN show_city    BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN show_stores  BOOLEAN NOT NULL DEFAULT false,
    -- the age they said they are, against a country that asks more (§13.1)
    ADD COLUMN age_ok_min   INT NOT NULL DEFAULT 0,
    -- the name may change once in 7 days (§9.3)
    ADD COLUMN name_at      TIMESTAMPTZ,
    -- the city they last looked at or wrote in
    ADD COLUMN plaza_id     BIGINT REFERENCES plazas(id) ON DELETE SET NULL;
UPDATE community_profiles SET age_ok_min = 16 WHERE age_ok_at IS NOT NULL;

-- Blocking (§8.5): neither sees the other's posts and comments; the one
-- blocked cannot comment under the other's posts. Nobody is told.
CREATE TABLE customer_blocks (
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    blocked_id  BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, blocked_id),
    CHECK (customer_id <> blocked_id)
);
CREATE INDEX customer_blocks_blocked ON customer_blocks (blocked_id);

-- "不看这家店" (§7.4): the brand's posts are no longer shown to the customer
-- in the plaza; its store page is as it was.
CREATE TABLE customer_hidden_brands (
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    brand_id    BIGINT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, brand_id)
);

-- A post kept out of the plaza (§11.4: shown on the store page and the
-- person's page only), a store kept out of it for a while, and a person's
-- name and picture taken down.
ALTER TABLE moderation_actions DROP CONSTRAINT moderation_actions_kind_check;
ALTER TABLE moderation_actions ADD CONSTRAINT moderation_actions_kind_check
    CHECK (kind IN ('remove', 'mute', 'cleanup', 'severe', 'plaza_out', 'plaza_pause'));
ALTER TABLE moderation_actions DROP CONSTRAINT moderation_actions_target_kind_check;
ALTER TABLE moderation_actions ADD CONSTRAINT moderation_actions_target_kind_check
    CHECK (target_kind IN ('', 'post', 'comment', 'person'));
ALTER TABLE moderation_cases DROP CONSTRAINT moderation_cases_decision_check;
ALTER TABLE moderation_cases ADD CONSTRAINT moderation_cases_decision_check
    CHECK (decision IN ('', 'keep', 'out', 'remove', 'severe'));

-- A customer who closed their account (§9.4): the number is free to sign up again.
ALTER TABLE customers ADD COLUMN closed_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE customers DROP COLUMN closed_at;
UPDATE moderation_cases SET decision = 'keep' WHERE decision = 'out';
ALTER TABLE moderation_cases DROP CONSTRAINT moderation_cases_decision_check;
ALTER TABLE moderation_cases ADD CONSTRAINT moderation_cases_decision_check
    CHECK (decision IN ('', 'keep', 'remove', 'severe'));
DELETE FROM moderation_actions WHERE kind IN ('plaza_out', 'plaza_pause') OR target_kind = 'person';
ALTER TABLE moderation_actions DROP CONSTRAINT moderation_actions_target_kind_check;
ALTER TABLE moderation_actions ADD CONSTRAINT moderation_actions_target_kind_check
    CHECK (target_kind IN ('', 'post', 'comment'));
ALTER TABLE moderation_actions DROP CONSTRAINT moderation_actions_kind_check;
ALTER TABLE moderation_actions ADD CONSTRAINT moderation_actions_kind_check
    CHECK (kind IN ('remove', 'mute', 'cleanup', 'severe'));
DROP TABLE customer_hidden_brands;
DROP TABLE customer_blocks;
ALTER TABLE community_profiles DROP COLUMN visibility, DROP COLUMN show_city, DROP COLUMN show_stores,
    DROP COLUMN age_ok_min, DROP COLUMN name_at, DROP COLUMN plaza_id;
DROP TABLE post_photos;
ALTER TABLE post_comments DROP COLUMN same_key;
DELETE FROM posts WHERE author = 'customer';
ALTER TABLE posts DROP COLUMN plaza_id, DROP COLUMN plaza, DROP COLUMN plaza_day, DROP COLUMN topic,
    DROP COLUMN tag_brand_id, DROP COLUMN tag_order_id, DROP COLUMN tag_items, DROP COLUMN same_key;
DROP TABLE plaza_countries;
DROP TABLE plaza_cities;
DROP TABLE plazas;
