-- +goose Up
-- 广场长视频 (docs/PLAZA_VIDEO_DESIGN.md, first part: the stores' posts). A
-- video of up to half an hour is made to one format on the phone and sent a
-- minute at a time, straight to the object store; the server joins the
-- pieces, looks at a frame every ten seconds, and only then does the post go
-- out. No money, no balance.

-- One video on its way or made. Only with an object store: without one a
-- store sends at most a minute through this server (store_media, as before).
CREATE TABLE videos (
    id         BIGSERIAL PRIMARY KEY,
    -- its address: /api/v1/videos/<token>
    token      TEXT NOT NULL UNIQUE,
    actor_type TEXT NOT NULL CHECK (actor_type IN ('staff', 'customer')),
    actor_id   BIGINT NOT NULL,
    branch_id  BIGINT REFERENCES branches(id) ON DELETE CASCADE,
    -- local: made on the phone, a piece a minute; copy: to the format as it
    -- is, sent in slices; raw: the phone cannot make it, sent as it is
    route      TEXT NOT NULL CHECK (route IN ('local', 'copy', 'raw')),
    -- uploading: pieces are coming; joining: put together (or waiting for
    -- it); rendering: made to the format by the server (or waiting); checking:
    -- the model looks at it; ready; failed: error says why
    state      TEXT NOT NULL DEFAULT 'uploading'
        CHECK (state IN ('uploading', 'joining', 'rendering', 'checking', 'ready', 'failed')),
    error      TEXT NOT NULL DEFAULT ''
        CHECK (error IN ('', 'bad', 'short', 'long', 'server', 'expired', 'cancelled')),
    detail     TEXT NOT NULL DEFAULT '',
    -- the file picked: name, size, secs, w, h, codec, audio, fps, hdr, print
    -- (what tells the same file when it is picked again)
    source     JSONB NOT NULL DEFAULT '{}',
    trim_start DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (trim_start >= 0),
    trim_end   DOUBLE PRECISION NOT NULL CHECK (trim_end > trim_start),
    secs       DOUBLE PRECISION NOT NULL CHECK (secs > 0),
    parts      INT NOT NULL CHECK (parts BETWEEN 1 AND 128),
    -- the format it is made to: side, fps, kbps, as the rules were then
    format     JSONB NOT NULL DEFAULT '{}',
    -- all that was sent for it, what was sent again too
    sent_bytes BIGINT NOT NULL DEFAULT 0,
    -- how the phone did: browser, speed, bytes, ms
    client     JSONB NOT NULL DEFAULT '{}',
    -- what came out: the file, its cover, and what its sheets of frames hold
    object        TEXT,
    size          BIGINT NOT NULL DEFAULT 0,
    width         INT NOT NULL DEFAULT 0,
    height        INT NOT NULL DEFAULT 0,
    poster_object TEXT,
    sheet_grid    JSONB NOT NULL DEFAULT '{}',
    rendered      BOOLEAN NOT NULL DEFAULT false,
    -- what the model says of the frames: off when nothing reads them, error
    -- when it could not; marks: [{t, rule, note}] at which second
    ai_verdict TEXT NOT NULL DEFAULT '' CHECK (ai_verdict IN ('', 'off', 'pass', 'suspect', 'violation', 'error')),
    ai_rule    INT NOT NULL DEFAULT 0,
    ai_reason  TEXT NOT NULL DEFAULT '',
    ai_marks   JSONB NOT NULL DEFAULT '[]',
    -- a person at the platform looked at it and let it out
    cleared_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    sent_at    TIMESTAMPTZ,
    started_at TIMESTAMPTZ,
    made_at    TIMESTAMPTZ,
    ready_at   TIMESTAMPTZ,
    touched_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- a person sends one at a time
CREATE UNIQUE INDEX videos_one_at_a_time ON videos (actor_type, actor_id) WHERE state = 'uploading';
CREATE INDEX videos_branch ON videos (branch_id, created_at) WHERE branch_id IS NOT NULL;
CREATE INDEX videos_actor ON videos (actor_type, actor_id, created_at);
CREATE INDEX videos_created ON videos (created_at);

-- The pieces of a video on their way (tmp/v<token>/<n> in the private bucket).
CREATE TABLE video_parts (
    video_id BIGINT NOT NULL REFERENCES videos(id) ON DELETE CASCADE,
    n        INT NOT NULL CHECK (n >= 1),
    size     BIGINT NOT NULL CHECK (size > 0),
    tries    INT NOT NULL DEFAULT 1,
    done_at  TIMESTAMPTZ,
    PRIMARY KEY (video_id, n)
);

-- Sheets of frames, twelve a sheet, one frame every ten seconds.
CREATE TABLE video_sheets (
    video_id BIGINT NOT NULL REFERENCES videos(id) ON DELETE CASCADE,
    n        INT NOT NULL,
    object   TEXT NOT NULL,
    PRIMARY KEY (video_id, n)
);

-- A post written while its video is on its way: it goes out by itself when
-- the video is ready.
ALTER TABLE posts DROP CONSTRAINT posts_status_check;
ALTER TABLE posts ADD CONSTRAINT posts_status_check
    CHECK (status IN ('scheduled', 'preparing', 'checking', 'pending', 'published', 'folded', 'removed', 'deleted'));
CREATE INDEX posts_preparing ON posts (id) WHERE status = 'preparing';

-- The platform's numbers of the videos, as JSON over the defaults in the
-- code (videos.go).
ALTER TABLE community_settings ADD COLUMN video_rules JSONB NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE community_settings DROP COLUMN video_rules;
DROP INDEX posts_preparing;
UPDATE posts SET status = 'pending', held = true WHERE status = 'preparing';
ALTER TABLE posts DROP CONSTRAINT posts_status_check;
ALTER TABLE posts ADD CONSTRAINT posts_status_check
    CHECK (status IN ('scheduled', 'checking', 'pending', 'published', 'folded', 'removed', 'deleted'));
DROP TABLE video_sheets;
DROP TABLE video_parts;
DROP TABLE videos;
