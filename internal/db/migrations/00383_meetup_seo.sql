-- +goose Up
-- 活动召集, the second part's third piece (docs/MEETUP_DESIGN.md §8.5,
-- §11, §20.5): the map (HZ29) needs nothing kept; search engines (HZ67)
-- are told a meetup that moved was rescheduled, with the start it had
-- before (schema.org previousStartDate).

-- the starts it had before its host moved it, oldest first
ALTER TABLE meetups ADD COLUMN was_starts TIMESTAMPTZ[] NOT NULL DEFAULT '{}';

-- the city pages and the sitemap read the meetups search engines are
-- given by their start
CREATE INDEX meetups_seo ON meetups (starts_at) WHERE audience = 'public' AND NOT approve AND place_kind <> 'private';

-- +goose Down
DROP INDEX meetups_seo;
ALTER TABLE meetups DROP COLUMN was_starts;
