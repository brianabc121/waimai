-- +goose Up
-- 广场长视频 (docs/PLAZA_VIDEO_DESIGN.md, second part: everybody's). A
-- customer's post may hold a video; a country may stop the customers' or the
-- stores' videos; a report may say that a video was not filmed by who posted
-- it, or that the reporter is in it. No money, no balance.

ALTER TABLE plaza_countries
    ADD COLUMN customer_video BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN store_video    BOOLEAN NOT NULL DEFAULT true;

-- A video found not to be the writer's own (the second one stops their
-- videos for a month), and the second of the video a decision is about.
ALTER TABLE moderation_actions
    ADD COLUMN copied  BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN at_secs INT CHECK (at_secs >= 0);
CREATE INDEX moderation_actions_copied ON moderation_actions (created_at) WHERE copied;

-- When a customer's post with the video first went out: it is new then, and
-- its writer is told once.
ALTER TABLE videos ADD COLUMN out_at TIMESTAMPTZ;

-- The posts of a video: asked for each time one is watched.
CREATE INDEX posts_video ON posts (((media->0->>'video')::bigint)) WHERE (media->0->>'video') IS NOT NULL;

-- Other migrations change this list too, so this adds to whatever is there.
-- +goose StatementBegin
DO $$
DECLARE have text[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'content_reports_reason_check' AND c.conrelid = 'content_reports'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have || ARRAY['copied', 'filmed']) k ORDER BY k);
    ALTER TABLE content_reports DROP CONSTRAINT content_reports_reason_check;
    EXECUTE format('ALTER TABLE content_reports ADD CONSTRAINT content_reports_reason_check CHECK (reason IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd

-- +goose Down
DELETE FROM content_reports WHERE reason IN ('copied', 'filmed');
-- +goose StatementBegin
DO $$
DECLARE have text[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'content_reports_reason_check' AND c.conrelid = 'content_reports'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have) k WHERE k NOT IN ('copied', 'filmed') ORDER BY k);
    ALTER TABLE content_reports DROP CONSTRAINT content_reports_reason_check;
    EXECUTE format('ALTER TABLE content_reports ADD CONSTRAINT content_reports_reason_check CHECK (reason IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd
DROP INDEX posts_video;
ALTER TABLE videos DROP COLUMN out_at;
DROP INDEX moderation_actions_copied;
ALTER TABLE moderation_actions DROP COLUMN at_secs, DROP COLUMN copied;
ALTER TABLE plaza_countries DROP COLUMN store_video, DROP COLUMN customer_video;
