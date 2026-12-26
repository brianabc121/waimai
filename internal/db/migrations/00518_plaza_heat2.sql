-- +goose Up
-- 热度 2.0 (docs/PLAZA_RECO_DESIGN.md §7, §16.1, the second part of the first
-- batch): a post's heat is its points (what people did with it, each person
-- by three factors) times how it does against its kind (the quality factor);
-- the tiers go by scope (周边 / 全国 / 各地), start at heats worked out
-- every night and ask for a number of people; each step further is asked of
-- the readers there. The project is not live: the old numbers are replaced,
-- nothing is carried over. No money, no balance.

-- heat_base: the points, times ten. heat_q: the quality factor, times a
-- hundred. heat_people: those who did more than look (RC23). heat_views:
-- the signed-in people who met it. All four as of the last time the heat was
-- written. heat_top: the highest heat it ever had (RC21 goes by it).
-- heat_mid, heat_prev: its heat some three and six hours ago (heat_prev_at:
-- when heat_mid was taken), for the arrow on its card (RC32).
-- reach_scope: how far it is read, in a word, from reach_km (near: past its
-- city; country: 20000, further than any two places of one; world: 40000,
-- abroad too). reach_back: the tier the readers there sent it back
-- from (0: none): it never rises to that tier by itself again (RC24).
-- reach_tried: the furthest tier whose readers were asked and kept it.
ALTER TABLE posts
    ADD COLUMN heat_base    INT NOT NULL DEFAULT 0,
    ADD COLUMN heat_q       SMALLINT NOT NULL DEFAULT 100,
    ADD COLUMN heat_people  INT NOT NULL DEFAULT 0,
    ADD COLUMN heat_views   INT NOT NULL DEFAULT 0,
    ADD COLUMN heat_top     INT NOT NULL DEFAULT 0,
    ADD COLUMN heat_mid     INT NOT NULL DEFAULT 0,
    ADD COLUMN heat_prev    INT NOT NULL DEFAULT 0,
    ADD COLUMN heat_prev_at TIMESTAMPTZ,
    ADD COLUMN reach_scope  TEXT GENERATED ALWAYS AS (CASE WHEN reach_km <= 0 THEN '' WHEN reach_km < 20000 THEN 'near'
        WHEN reach_km < 40000 THEN 'country' ELSE 'world' END) STORED,
    ADD COLUMN reach_back   SMALLINT NOT NULL DEFAULT 0,
    ADD COLUMN reach_tried  SMALLINT NOT NULL DEFAULT 0;

-- the old heats were counted another way: every post starts again
UPDATE posts SET heat = 0, heat_tier = 0, heat_at = NULL, heat_low_at = NULL, reach_km = 0, reach_tier = 0, reach_ok_km = 0,
    reach_wait = '', reach_told_km = 0,
    reach_mode = CASE WHEN reach_mode = 'local' THEN 'local' ELSE 'auto' END,
    reach_set_km = 0, reach_until = CASE WHEN reach_mode = 'local' THEN reach_until END
WHERE heat <> 0 OR heat_tier <> 0 OR reach_km <> 0 OR reach_tier <> 0 OR reach_ok_km <> 0 OR reach_wait <> '' OR reach_mode IN ('manual', 'held');
-- and the rules are the new defaults
UPDATE community_settings SET heat_rules = '{}';

-- back: the readers of a tier's scope did little with it, it went back one (RC24)
ALTER TABLE post_heat_log DROP CONSTRAINT post_heat_log_what_check;
ALTER TABLE post_heat_log ADD CONSTRAINT post_heat_log_what_check
    CHECK (what IN ('up', 'down', 'out', 'in', 'pass', 'hold', 'manual', 'local', 'auto', 'gamed', 'expire', 'edit', 'far_off', 'flag', 'back'));

-- a comment's letters and digits, counted when it is written: one of fewer
-- than five (or of emoji only) is worth less to a post's heat (§7.1)
ALTER TABLE post_comments ADD COLUMN chars SMALLINT NOT NULL DEFAULT 0;
UPDATE post_comments SET chars = least(100, char_length(regexp_replace(body, '[[:space:][:punct:]]', '', 'g')));

-- the post a follow was pressed on (看完关注了作者, §7.1): of the one followed
ALTER TABLE customer_follows ADD COLUMN src_post_id BIGINT REFERENCES posts(id) ON DELETE SET NULL;
ALTER TABLE customer_favorites ADD COLUMN src_post_id BIGINT REFERENCES posts(id) ON DELETE SET NULL;
CREATE INDEX customer_follows_src_post ON customer_follows (src_post_id) WHERE src_post_id IS NOT NULL;
CREATE INDEX customer_favorites_src_post ON customer_favorites (src_post_id) WHERE src_post_id IS NOT NULL;

-- 同类基准 (§7.1): the points one person who met a post brought on
-- average, for the posts of a country and a form (note: a customer's words
-- and pictures; video: a customer's video; store), worked out every night
-- over 30 days. country '': the whole platform. src: own (the
-- country's posts), all (too few: the platform's), none (too few anywhere:
-- the rules' number).
CREATE TABLE reco_baselines (
    country TEXT NOT NULL,
    form    TEXT NOT NULL CHECK (form IN ('note', 'video', 'store')),
    day     DATE NOT NULL,
    base    DOUBLE PRECISION NOT NULL CHECK (base >= 0),
    posts   INT NOT NULL,
    views   INT NOT NULL,
    src     TEXT NOT NULL CHECK (src IN ('own', 'all', 'none')),
    PRIMARY KEY (country, form, day)
);

-- 档位门槛 (RC21): tops[k-1] is the heat of the post at the top k in a
-- hundred of a country's posts of 30 days, by the highest heat each had;
-- every night, a day's number at most a fifth from the day before. country
-- '': the whole platform. src as above (none: tops is empty, the tiers go by
-- their floors).
CREATE TABLE heat_cutoffs (
    country TEXT NOT NULL,
    day     DATE NOT NULL,
    tops    INT[] NOT NULL,
    posts   INT NOT NULL,
    src     TEXT NOT NULL CHECK (src IN ('own', 'all', 'none')),
    PRIMARY KEY (country, day)
);

-- +goose Down
DROP TABLE heat_cutoffs;
DROP TABLE reco_baselines;
DROP INDEX customer_favorites_src_post;
DROP INDEX customer_follows_src_post;
ALTER TABLE customer_favorites DROP COLUMN src_post_id;
ALTER TABLE customer_follows DROP COLUMN src_post_id;
ALTER TABLE post_comments DROP COLUMN chars;
DELETE FROM post_heat_log WHERE what = 'back';
ALTER TABLE post_heat_log DROP CONSTRAINT post_heat_log_what_check;
ALTER TABLE post_heat_log ADD CONSTRAINT post_heat_log_what_check
    CHECK (what IN ('up', 'down', 'out', 'in', 'pass', 'hold', 'manual', 'local', 'auto', 'gamed', 'expire', 'edit', 'far_off', 'flag'));
UPDATE community_settings SET heat_rules = '{}';
ALTER TABLE posts DROP COLUMN heat_base, DROP COLUMN heat_q, DROP COLUMN heat_people, DROP COLUMN heat_views, DROP COLUMN heat_top,
    DROP COLUMN heat_mid, DROP COLUMN heat_prev, DROP COLUMN heat_prev_at, DROP COLUMN reach_scope, DROP COLUMN reach_back, DROP COLUMN reach_tried;
