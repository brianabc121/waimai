-- +goose Up
-- 竞价推广第三批上（docs/MALL_ADS_DESIGN.md §7.2、§7.3、§18.4）：搜索词和
-- 到店服务的出价、平台看词、不能买的词、点击率 C 按最近 14 天算。不动钱：
-- 点击照第二批的扣法和整点记账（W74、W75）。

-- a search word's state: why it may not be bought ('brand' another store's
-- name, 'banned' a word the platform keeps off, 'platform' refused when it
-- looked), the platform's note, who looked; alias: the same word in the
-- platform's translations (milk tea for 奶茶), matched as the word (TG18)
ALTER TABLE tg_bids
    ADD COLUMN why         TEXT NOT NULL DEFAULT '' CHECK (why IN ('', 'brand', 'banned', 'platform')),
    ADD COLUMN note        TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    ADD COLUMN alias       TEXT[] NOT NULL DEFAULT '{}',
    ADD COLUMN reviewed_by BIGINT REFERENCES users(id),
    ADD COLUMN reviewed_at TIMESTAMPTZ,
    ADD COLUMN created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    ADD CONSTRAINT tg_bids_term CHECK ((kind = 'search') = (term <> '')),
    ADD CONSTRAINT tg_bids_why CHECK ((status = 'refused') = (why <> ''));
CREATE INDEX tg_bids_review ON tg_bids (created_at) WHERE status = 'review';

-- words the platform keeps off, in a country or everywhere ('') (TG19)
CREATE TABLE tg_banned_words (
    id           BIGSERIAL PRIMARY KEY,
    country_code TEXT NOT NULL DEFAULT '' CHECK (country_code = '' OR country_code ~ '^[A-Z]{2}$'),
    word         TEXT NOT NULL CHECK (char_length(word) BETWEEN 1 AND 40),
    note         TEXT NOT NULL CHECK (note <> '' AND char_length(note) <= 200),
    created_by   BIGINT REFERENCES users(id),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (country_code, word)
);

-- C of a plan at a kind of place (TG22), worked out once a day from the
-- last 14 days: its clicks and shows, and its city's (or its country's,
-- when the city has had too few shows)
CREATE TABLE tg_rates (
    plan_id     BIGINT NOT NULL REFERENCES tg_plans(id),
    kind        TEXT NOT NULL CHECK (kind IN ('nearby', 'search', 'services')),
    clicks      BIGINT NOT NULL CHECK (clicks >= 0),
    shows       BIGINT NOT NULL CHECK (shows >= 0),
    city_clicks BIGINT NOT NULL CHECK (city_clicks >= 0),
    city_shows  BIGINT NOT NULL CHECK (city_shows >= 0),
    c           INT NOT NULL CHECK (c BETWEEN 80 AND 120),
    day         DATE NOT NULL,
    PRIMARY KEY (plan_id, kind)
);
ALTER TABLE tg_setup ADD COLUMN rates_on DATE;

-- +goose Down
ALTER TABLE tg_setup DROP COLUMN rates_on;
DROP TABLE tg_rates;
DROP TABLE tg_banned_words;
DROP INDEX tg_bids_review;
ALTER TABLE tg_bids DROP CONSTRAINT tg_bids_why, DROP CONSTRAINT tg_bids_term,
    DROP COLUMN created_at, DROP COLUMN reviewed_at, DROP COLUMN reviewed_by, DROP COLUMN alias, DROP COLUMN note, DROP COLUMN why;
