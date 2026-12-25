-- +goose Up
-- 关注 第二批下②：商家后台“粉丝” (docs/FOLLOW_DESIGN.md §14). No one's money
-- is here.

-- who saw a post on the page "关注" (GS76), beside who saw it in the plaza
ALTER TABLE post_stats_daily ADD COLUMN fo_views INT NOT NULL DEFAULT 0 CHECK (fo_views >= 0);

-- when the store last opened its list of followers: the dot on the tab (GS63)
ALTER TABLE branches ADD COLUMN fans_seen_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE branches DROP COLUMN fans_seen_at;
ALTER TABLE post_stats_daily DROP COLUMN fo_views;
