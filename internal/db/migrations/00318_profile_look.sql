-- +goose Up
-- Tapping a picture shows who it is (docs/PROFILE_MOMENTS_DESIGN.md §5, §6;
-- first batch): a customer's page gets a cover and a line about themselves,
-- public as their name and picture are.
--
-- bio      the line (at most 30 characters), through the word list and the model
-- bio_at   when the first change of the 7 days that count began
-- bio_n    how many changes since bio_at: 3 in 7 days (§6.2)
-- cover    the picture, as the address of a customer's uploaded picture
--          (/api/v1/images/<token>, post_photos); '' shows the warm pattern
ALTER TABLE community_profiles
    ADD COLUMN bio    TEXT NOT NULL DEFAULT '' CHECK (char_length(bio) <= 30),
    ADD COLUMN bio_at TIMESTAMPTZ,
    ADD COLUMN bio_n  INT NOT NULL DEFAULT 0 CHECK (bio_n >= 0),
    ADD COLUMN cover  TEXT NOT NULL DEFAULT '' CHECK (length(cover) <= 200);

-- +goose Down
ALTER TABLE community_profiles DROP COLUMN bio, DROP COLUMN bio_at, DROP COLUMN bio_n, DROP COLUMN cover;
