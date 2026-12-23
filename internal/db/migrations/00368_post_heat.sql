-- +goose Up
-- 广场热度值 (docs/PLAZA_HEAT_DESIGN.md, first part): a post in the plaza has
-- a heat, worked out every few minutes from the people who liked it,
-- commented, shared it and opened it in the last days; a heat past a tier
-- the platform set is to show the post in cities further away (the second
-- part: reach_km stays 0 until then). No money, no balance.

-- heat: the number; heat_tier: the tier of the platform's table it reaches
-- (0: none); heat_at: when the number last changed; reach_km: how far past a
-- city's circle the post is read now.
ALTER TABLE posts
    ADD COLUMN heat      INT NOT NULL DEFAULT 0 CHECK (heat >= 0),
    ADD COLUMN heat_tier SMALLINT NOT NULL DEFAULT 0 CHECK (heat_tier BETWEEN 0 AND 6),
    ADD COLUMN heat_at   TIMESTAMPTZ,
    ADD COLUMN reach_km  INT NOT NULL DEFAULT 0 CHECK (reach_km >= 0);
CREATE INDEX posts_heat ON posts (heat DESC) WHERE heat > 0;

-- A person shared a post (copied its link, or the phone's share sheet): one
-- more kind of the marks kept once a person a day.
ALTER TABLE post_seen DROP CONSTRAINT post_seen_kind_check;
ALTER TABLE post_seen ADD CONSTRAINT post_seen_kind_check CHECK (kind IN ('view', 'open', 'enter', 'share'));

-- The platform's numbers of the heat, as JSON over the defaults in the code
-- (post_heat.go), beside the community's.
ALTER TABLE community_settings ADD COLUMN heat_rules JSONB NOT NULL DEFAULT '{}';

-- What happened to a post's reach: the heat that took it to a tier or back
-- from one, and (the second part) what the platform did by hand.
CREATE TABLE post_heat_log (
    id       BIGSERIAL PRIMARY KEY,
    post_id  BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    heat     INT NOT NULL,
    tier     SMALLINT NOT NULL,
    reach_km INT NOT NULL DEFAULT 0,
    -- up, down: the heat crossed a tier
    what     TEXT NOT NULL CHECK (what IN ('up', 'down')),
    admin_id BIGINT REFERENCES users(id) ON DELETE SET NULL
);
CREATE INDEX post_heat_log_post ON post_heat_log (post_id, id);

-- +goose Down
DROP TABLE post_heat_log;
ALTER TABLE community_settings DROP COLUMN heat_rules;
DELETE FROM post_seen WHERE kind = 'share';
ALTER TABLE post_seen DROP CONSTRAINT post_seen_kind_check;
ALTER TABLE post_seen ADD CONSTRAINT post_seen_kind_check CHECK (kind IN ('view', 'open', 'enter'));
DROP INDEX posts_heat;
ALTER TABLE posts DROP COLUMN heat, DROP COLUMN heat_tier, DROP COLUMN heat_at, DROP COLUMN reach_km;
