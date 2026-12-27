-- +goose Up
-- 广场推荐 第三批下 (docs/PLAZA_RECO_DESIGN.md §12.5): what the platform does
-- to one post from "查一查". No money, no balance.

-- reco_off_at: the platform keeps the post out of "推荐" and "更多推荐" (it
-- stays where it is otherwise: "附近", "热门", its writer's page, "关注").
-- tags_by_admin, life_by_admin: the platform set its tags, or how long it
-- stays useful, by hand: working it out again leaves those as they are
-- (as travel_by = 'admin' does for how far it travels, RC7).
ALTER TABLE posts
    ADD COLUMN reco_off_at   TIMESTAMPTZ,
    ADD COLUMN tags_by_admin BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN life_by_admin BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE posts DROP COLUMN reco_off_at, DROP COLUMN tags_by_admin, DROP COLUMN life_by_admin;
