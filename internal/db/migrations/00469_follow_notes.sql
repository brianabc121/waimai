-- +goose Up
-- "发布了…" on the page 关注 (docs/FOLLOW_DESIGN.md GS32, §23.8): one line
-- for what an account one follows put up in the plaza's other channels.
-- A person's things in the market are on their page already (在卖); their
-- jobs, homes and yellow pages are not tied to their page anywhere, and say
-- a phone number, so followers are told of those only when the person
-- says so: off until they turn it on (隐私设置).
ALTER TABLE community_profiles ADD COLUMN tell_posted BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE community_profiles DROP COLUMN tell_posted;
