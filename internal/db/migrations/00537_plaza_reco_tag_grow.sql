-- +goose Up
-- 广场推荐：兴趣分类自己长 (docs/PLAZA_RECO_DESIGN.md §25.11).
--
-- brian 2026-12-28 picked "自动长，时事不分立场": the tags grow by themselves.
-- Once a day the worker looks at the last thirty days' posts that fit no
-- tag; with a model reading posts it is asked what kinds the tags miss, and
-- a kind enough different people write about becomes a tag (reco_grow.go).
--
-- made_by: seed (the 49 the platform starts with), platform (added on the
-- page "兴趣标签"), auto (grown). made_of: what an auto tag was made on (the
-- posts and writers that had its words, the model's reason). kept_at: the
-- platform saved an auto tag itself, so it is the platform's to switch off.
-- retired_at: switched off by the nightly look for being cold.
ALTER TABLE reco_tags
    ADD COLUMN made_by    TEXT NOT NULL DEFAULT 'platform' CHECK (made_by IN ('seed', 'platform', 'auto')),
    ADD COLUMN made_of    JSONB NOT NULL DEFAULT '{}',
    ADD COLUMN kept_at    TIMESTAMPTZ,
    ADD COLUMN retired_at TIMESTAMPTZ;
UPDATE reco_tags SET made_by = 'seed' WHERE id < 100;

-- One look a day, with what it found and did: the posts of the window and
-- those with no tag, whether the model was asked (note: why not, or what
-- went wrong), the tags made, the proposals turned down and why, the tags
-- switched off, and the keywords busy among posts with no tag.
CREATE TABLE reco_tag_grows (
    day     DATE PRIMARY KEY,
    ran_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    asked   BOOLEAN NOT NULL DEFAULT false,
    model   TEXT NOT NULL DEFAULT '',
    posts   INT NOT NULL DEFAULT 0,
    loose   INT NOT NULL DEFAULT 0,
    note    TEXT NOT NULL DEFAULT '',
    made    JSONB NOT NULL DEFAULT '[]',
    dropped JSONB NOT NULL DEFAULT '[]',
    retired JSONB NOT NULL DEFAULT '[]',
    hot     JSONB NOT NULL DEFAULT '[]'
);

-- +goose Down
DROP TABLE reco_tag_grows;
ALTER TABLE reco_tags DROP COLUMN retired_at, DROP COLUMN kept_at, DROP COLUMN made_of, DROP COLUMN made_by;
