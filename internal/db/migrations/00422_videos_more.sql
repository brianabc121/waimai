-- +goose Up
-- 广场长视频 (docs/PLAZA_VIDEO_DESIGN.md, third part: watching and running
-- them). A smaller copy at 480p, made after the post is out; the plaza's list
-- of videos only; a word to the platform when a day's sending nears its
-- limit. No money, no balance.

ALTER TABLE videos
    -- the copy at 480p: when it was asked for, the file, its size
    ADD COLUMN small_at     TIMESTAMPTZ,
    ADD COLUMN small_object TEXT,
    ADD COLUMN small_size   BIGINT NOT NULL DEFAULT 0;

-- the plaza's "视频"
CREATE INDEX posts_plaza_video ON posts (publish_at DESC) WHERE status = 'published' AND media->0->>'t' = 'video';

-- when the platform was last told that the day's sending is nearly full
ALTER TABLE community_settings ADD COLUMN video_full_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE community_settings DROP COLUMN video_full_at;
DROP INDEX posts_plaza_video;
ALTER TABLE videos DROP COLUMN small_at, DROP COLUMN small_object, DROP COLUMN small_size;
