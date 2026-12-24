-- +goose Up
-- 热门动态跨地区展示 (docs/PLAZA_HEAT_DESIGN.md, second part): a post whose
-- heat passed a tier of the platform's table is read in cities further away,
-- reach_km past their circle. What keeps it from going there is on the post:
-- the platform's hand, the author's switch, the tier it fell back from. No
-- money, no balance.

-- reach_mode: auto (the heat decides), held (the platform said no further
-- than reach_set_km), manual (the platform set reach_set_km itself, a "平台
-- 推荐"), local (the platform keeps it in its own city); the last two until
-- reach_until when set, and then auto again.
-- reach_tier: the tier the reach goes by: the heat's tier at once when it
-- rises, and only after hours below it when it falls (heat_low_at: since
-- when it is below).
-- reach_ok_km: how far the platform let it go where a tier asks for a look.
-- reach_wait: why it is not as far as its tier says: review (the platform
-- has not looked), new (mostly new customers behind it: the platform
-- looks first), reports (reports not decided).
-- reach_told_km: the furthest its writer was told about.
-- heat_gamed_at: the platform found its heat was made up: it has none since.
ALTER TABLE posts
    ADD COLUMN reach_mode    TEXT NOT NULL DEFAULT 'auto' CHECK (reach_mode IN ('auto', 'held', 'manual', 'local')),
    ADD COLUMN reach_tier    SMALLINT NOT NULL DEFAULT 0 CHECK (reach_tier BETWEEN 0 AND 6),
    ADD COLUMN reach_set_km  INT NOT NULL DEFAULT 0 CHECK (reach_set_km >= 0),
    ADD COLUMN reach_until   TIMESTAMPTZ,
    ADD COLUMN reach_by      BIGINT REFERENCES users(id) ON DELETE SET NULL,
    ADD COLUMN reach_ok_km   INT NOT NULL DEFAULT 0 CHECK (reach_ok_km >= 0),
    ADD COLUMN reach_wait    TEXT NOT NULL DEFAULT '' CHECK (reach_wait IN ('', 'review', 'new', 'reports')),
    ADD COLUMN reach_told_km INT NOT NULL DEFAULT 0,
    ADD COLUMN heat_low_at   TIMESTAMPTZ,
    ADD COLUMN heat_gamed_at TIMESTAMPTZ;
CREATE INDEX posts_reach ON posts (reach_km) WHERE reach_km > 0;
CREATE INDEX posts_reach_wait ON posts (id) WHERE reach_wait <> '';
CREATE INDEX posts_reach_hand ON posts (id) WHERE reach_mode <> 'auto';
CREATE INDEX posts_heat_gamed ON posts (heat_gamed_at) WHERE heat_gamed_at IS NOT NULL;

-- "热门时让更远的城市看到" (我的 → 隐私设置): off, what they write stays
-- around their own city whatever its heat.
ALTER TABLE community_profiles ADD COLUMN far_ok BOOLEAN NOT NULL DEFAULT true;

-- What happened to a post's reach, by the heat and by hand:
-- up, down: the heat crossed a tier; out, in: it is read further, or less
-- far, with the tier unchanged; pass, hold, manual, local, auto, gamed: the
-- platform (admin_id) let it through, held it, set its reach, kept it in its
-- city, gave it back to the heat, found its heat made up; expire: what the
-- platform set ran out; edit: changed while hot, it went back to its city;
-- far_off: its writer switched "热门时让更远的城市看到" off, it came back.
ALTER TABLE post_heat_log DROP CONSTRAINT post_heat_log_what_check;
ALTER TABLE post_heat_log ADD CONSTRAINT post_heat_log_what_check
    CHECK (what IN ('up', 'down', 'out', 'in', 'pass', 'hold', 'manual', 'local', 'auto', 'gamed', 'expire', 'edit', 'far_off'));
ALTER TABLE post_heat_log ADD COLUMN note TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 500);

-- Who saw a post from which city's plaza, a day: the numbers a store and
-- the platform see city by city. Counted with the marks of post_seen, once
-- a person a day.
CREATE TABLE post_city_daily (
    post_id  BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    plaza_id BIGINT NOT NULL REFERENCES plazas(id) ON DELETE CASCADE,
    day      DATE NOT NULL,
    views    INT NOT NULL DEFAULT 0,
    opens    INT NOT NULL DEFAULT 0,
    enters   INT NOT NULL DEFAULT 0,
    PRIMARY KEY (post_id, plaza_id, day)
);
CREATE INDEX post_city_daily_day ON post_city_daily (day);

-- What the platform does to a post's reach is a decision its writer is told
-- of and may appeal like the others: held (不放), kept in its city (限本城),
-- its heat found made up (认定刷热度). Other migrations change this list
-- too, so this adds to whatever list is there.
-- +goose StatementBegin
DO $$
DECLARE have text[]; more text[] := ARRAY['reach_hold', 'reach_local', 'heat_gamed'];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'moderation_actions_kind_check' AND c.conrelid = 'moderation_actions'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have || more) k ORDER BY k);
    ALTER TABLE moderation_actions DROP CONSTRAINT moderation_actions_kind_check;
    EXECUTE format('ALTER TABLE moderation_actions ADD CONSTRAINT moderation_actions_kind_check CHECK (kind IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd

-- +goose Down
DELETE FROM moderation_actions WHERE kind IN ('reach_hold', 'reach_local', 'heat_gamed');
-- +goose StatementBegin
DO $$
DECLARE have text[]; more text[] := ARRAY['reach_hold', 'reach_local', 'heat_gamed'];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'moderation_actions_kind_check' AND c.conrelid = 'moderation_actions'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have) k WHERE k <> ALL (more) ORDER BY k);
    ALTER TABLE moderation_actions DROP CONSTRAINT moderation_actions_kind_check;
    EXECUTE format('ALTER TABLE moderation_actions ADD CONSTRAINT moderation_actions_kind_check CHECK (kind IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd
DROP TABLE post_city_daily;
ALTER TABLE post_heat_log DROP COLUMN note;
DELETE FROM post_heat_log WHERE what NOT IN ('up', 'down');
ALTER TABLE post_heat_log DROP CONSTRAINT post_heat_log_what_check;
ALTER TABLE post_heat_log ADD CONSTRAINT post_heat_log_what_check CHECK (what IN ('up', 'down'));
ALTER TABLE community_profiles DROP COLUMN far_ok;
DROP INDEX posts_heat_gamed;
DROP INDEX posts_reach_hand;
DROP INDEX posts_reach_wait;
DROP INDEX posts_reach;
ALTER TABLE posts DROP COLUMN reach_mode, DROP COLUMN reach_tier, DROP COLUMN reach_set_km, DROP COLUMN reach_until, DROP COLUMN reach_by,
    DROP COLUMN reach_ok_km, DROP COLUMN reach_wait, DROP COLUMN reach_told_km, DROP COLUMN heat_low_at, DROP COLUMN heat_gamed_at;
