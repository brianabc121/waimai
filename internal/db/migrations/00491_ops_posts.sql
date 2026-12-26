-- +goose Up
-- 平台运营接口第二批上 (docs/OPS_API_DESIGN.md §8, §13, §14): the posts the
-- platform's accounts write through /ops/v1, where what they say comes from,
-- the fingerprints that keep the same thing from being put in twice, and
-- how many a city takes a day. No money, no balance.

-- Where what the accounts write comes from (YY89): registered once in the
-- back office, named in every post (YY90). 'own' is the platform's own
-- (平台自己拍写), there from the start and never taken away.
CREATE TABLE ops_sources (
    id             BIGSERIAL PRIMARY KEY,
    name           TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60),
    url            TEXT NOT NULL DEFAULT '' CHECK (char_length(url) <= 300),
    kind           TEXT NOT NULL CHECK (kind IN ('own', 'licensed', 'gov', 'open', 'ugc')),
    -- what may be done with it: link to it, sum it up, use its words and
    -- pictures, fetch its pictures from its sites (YY43)
    uses           TEXT NOT NULL CHECK (uses IN ('link', 'summary', 'full', 'pull')),
    -- the sites its pictures may be fetched from (uses = 'pull')
    domains        TEXT[] NOT NULL DEFAULT '{}',
    -- how a post says where it is from ("经 菲华商报 授权"); the name when empty
    credit         TEXT NOT NULL DEFAULT '' CHECK (char_length(credit) <= 60),
    license_note   TEXT NOT NULL DEFAULT '' CHECK (char_length(license_note) <= 500),
    -- what came from it is put away when its licence ends (YY94)
    expires_on     DATE,
    off_at         TIMESTAMPTZ,
    created_by     BIGINT REFERENCES users(id),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by     BIGINT REFERENCES users(id),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX ops_sources_own_idx ON ops_sources (kind) WHERE kind = 'own';
INSERT INTO ops_sources (name, kind, uses, credit) VALUES ('平台自己拍写', 'own', 'full', '平台自己拍摄');

-- A post of an account says where it is from under its words (YY36, YY46):
-- {"name": "菲律宾移民局官网", "date": "2026-12-20", "url": "…", "by": "…",
-- "ai": true, "kind": "gov"}. NULL on everybody else's. The plaza's 热门
-- leaves these out (YY39).
ALTER TABLE posts ADD COLUMN ops_src JSONB;

-- what the key did to write it, and why it waited for a person (YY23)
CREATE TABLE ops_posts (
    post_id     BIGINT PRIMARY KEY REFERENCES posts(id) ON DELETE CASCADE,
    key_id      BIGINT NOT NULL REFERENCES ops_keys(id),
    account_id  BIGINT NOT NULL REFERENCES customers(id),
    plaza_id    BIGINT,
    source_id   BIGINT NOT NULL REFERENCES ops_sources(id),
    source_url  TEXT NOT NULL DEFAULT '',
    ai          BOOLEAN NOT NULL DEFAULT false,
    -- info: news, rates, directory, reminders; life: the rest (YY99)
    kind        TEXT NOT NULL DEFAULT 'life' CHECK (kind IN ('info', 'life')),
    ref         TEXT NOT NULL DEFAULT '',
    -- the day it counts on (its city's, Manila's clock) for the limits
    day         DATE NOT NULL,
    -- held for 运营内容抽查: the key's first of the day, its job's first
    -- ten, one in twenty after (YY23)
    check_why   TEXT NOT NULL DEFAULT '' CHECK (check_why IN ('', 'day', 'first', 'random')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX ops_posts_account_day_idx ON ops_posts (account_id, day);
CREATE INDEX ops_posts_plaza_day_idx ON ops_posts (plaza_id, day);
CREATE INDEX ops_posts_key_day_idx ON ops_posts (key_id, day);
CREATE INDEX ops_posts_source_idx ON ops_posts (source_id);

-- Fingerprints of what was put in (YY42, YY93): the address it came from,
-- its words, its pictures. Looked up for 365 days.
CREATE TABLE ops_prints (
    kind        TEXT NOT NULL CHECK (kind IN ('url', 'text', 'photo')),
    print       TEXT NOT NULL,
    object_kind TEXT NOT NULL,
    object_id   BIGINT NOT NULL,
    at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX ops_prints_idx ON ops_prints (kind, print, at DESC);
CREATE INDEX ops_prints_object_idx ON ops_prints (object_kind, object_id);

-- How many posts the accounts may write in a city a day (YY99) goes by how
-- many real ones the city had a day in the 7 days before: worked out the
-- first time a city's day is asked for and kept, the limits read from it
-- with the rules of the moment.
CREATE TABLE ops_caps (
    plaza_id  BIGINT NOT NULL,
    day       DATE NOT NULL,
    real_avg  NUMERIC(8, 1) NOT NULL,
    at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (plaza_id, day)
);

-- the platform hears of a source's licence ending 14 days before (YY94),
-- as of the open API's other alerts
ALTER TABLE open_alerts DROP CONSTRAINT open_alerts_kind_check;
ALTER TABLE open_alerts ADD CONSTRAINT open_alerts_kind_check CHECK (kind IN ('errors', 'limited', 'push_refused', 'mismatch',
    'webhook_failing', 'key_countries', 'revoked_tried', 'busy', 'ops_source_ending'));

-- +goose Down
DELETE FROM open_alerts WHERE kind = 'ops_source_ending';
ALTER TABLE open_alerts DROP CONSTRAINT open_alerts_kind_check;
ALTER TABLE open_alerts ADD CONSTRAINT open_alerts_kind_check CHECK (kind IN ('errors', 'limited', 'push_refused', 'mismatch',
    'webhook_failing', 'key_countries', 'revoked_tried', 'busy'));
DROP TABLE ops_caps;
DROP TABLE ops_prints;
DROP TABLE ops_posts;
ALTER TABLE posts DROP COLUMN ops_src;
DROP TABLE ops_sources;
