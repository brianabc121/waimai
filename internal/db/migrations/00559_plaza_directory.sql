-- +goose Up
-- 广场子页面提速第二批下（docs/PLAZA_CHANNELS_PERF_DESIGN.md SP11、SP13、SP14）。

-- SP11 黄页：按分类找，主分类用 yp_entries_country，另外挂的分类用这个
CREATE INDEX yp_entries_extra ON yp_entries USING gin (extra_cats) WHERE status = 'live' AND extra_cats <> '{}';
-- “全部”按远近（线上的排在最后，另外取）
CREATE INDEX yp_entries_near ON yp_entries USING gist (point(lng, lat)) WHERE status = 'live' AND place_mode <> 'online';
-- “全部”按最新
CREATE INDEX yp_entries_new ON yp_entries (country_code, created_at DESC) WHERE status = 'live';
-- 搜索要看的几段字小写好存成一段：每次打开都把五段字各转一遍小写，占了搜索的大半时间
ALTER TABLE yp_entries ADD COLUMN words text NOT NULL GENERATED ALWAYS AS (lower(name || E'\n' || tagline || E'\n' || intro || E'\n' || address || E'\n' || price_note)) STORED;
-- 没放出来的黄页动态很少，列表先问出这几条再去掉
CREATE INDEX posts_yp_not_out ON posts (id) WHERE yp_id IS NOT NULL AND status <> 'published';

-- 推荐多少（HY6：最近 365 天，老号算 1，新号算半个）记在条目上，不再每次打开都数一遍：
-- 有人推荐或取消时当场改（ypRecount），每天再数一次（ypRecsDue，rec_at 是上次数的时候）。
ALTER TABLE yp_entries ADD COLUMN rec real NOT NULL DEFAULT 0, ADD COLUMN rec_at timestamptz;
UPDATE yp_entries e SET rec_at = '-infinity' WHERE EXISTS (SELECT 1 FROM post_likes l WHERE l.post_id = e.post_id);
CREATE INDEX yp_entries_rec_due ON yp_entries (rec_at) WHERE rec_at IS NOT NULL;
-- 一样多时有标记的在前（yp_read.go 的 ypMarkedSQL）
ALTER TABLE yp_entries ADD COLUMN rec_rank real NOT NULL GENERATED ALWAYS AS (rec * 2 + CASE WHEN verified OR branch_id IS NOT NULL
	OR claimed_at IS NOT NULL OR jsonb_path_exists(phones, '$[*].ok ? (@ != null)') THEN 1 ELSE 0 END) STORED;
CREATE INDEX yp_entries_rec ON yp_entries (country_code, rec_rank DESC) WHERE status = 'live';

-- +goose Down
DROP INDEX yp_entries_rec;
ALTER TABLE yp_entries DROP COLUMN rec_rank;
DROP INDEX yp_entries_rec_due;
ALTER TABLE yp_entries DROP COLUMN rec_at, DROP COLUMN rec;
DROP INDEX posts_yp_not_out;
ALTER TABLE yp_entries DROP COLUMN words;
DROP INDEX yp_entries_new, yp_entries_near, yp_entries_extra;
