-- +goose Up

-- 代码审查 R13（docs/reviews/R13-bea0966.md）第 9 批：功能助手、视频、缓存。

-- 房源按视频找（B49-14）：看房源的视频和封面、每晚清理视频，都要问“哪套房源用了
-- 这条视频”，原来每问一次把房源全表扫一遍。动态那边早有 posts_video。
CREATE INDEX house_listings_videos ON house_listings USING gin (videos jsonb_path_ops);

-- 功能助手：平台写的答案、提示、节日问候里，哪些语言是自动翻译的（“title:en”）。
-- 改了中文，这些语言跟着重翻；手写的不动（B57b-8）。
ALTER TABLE helper_cards ADD COLUMN made TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE helper_tips ADD COLUMN made TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE helper_holidays ADD COLUMN made TEXT[] NOT NULL DEFAULT '{}';

-- 恢复一条自动停掉的提示：当天恢复以前的次数要减掉，不然马上又被停（B57b-3）
ALTER TABLE helper_tip_counted ADD COLUMN shown_before INT NOT NULL DEFAULT 0;
ALTER TABLE helper_tip_counted ADD COLUMN ignored_before INT NOT NULL DEFAULT 0;

-- 模型评测一次只跑一个（B57b-4）。更新的时候在跑的本来就断了。
UPDATE helper_evals SET status = 'failed', error = 'stopped', finished_at = now() WHERE status = 'running';
CREATE UNIQUE INDEX helper_evals_running ON helper_evals ((true)) WHERE status = 'running';

-- 模型调用明细 180 天后折进月合计，按“哪次评测、哪场试用”加的花费原来会跟着变小：
-- 折掉的那部分记在各自身上（B58-10）
ALTER TABLE helper_evals ADD COLUMN old_cost_usd NUMERIC(16,6) NOT NULL DEFAULT 0;
ALTER TABLE helper_evals ADD COLUMN old_calls INT NOT NULL DEFAULT 0;
ALTER TABLE assist_model_trials ADD COLUMN old_cost_trial NUMERIC(16,6) NOT NULL DEFAULT 0;
ALTER TABLE assist_model_trials ADD COLUMN old_cost_others NUMERIC(16,6) NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE assist_model_trials DROP COLUMN old_cost_others;
ALTER TABLE assist_model_trials DROP COLUMN old_cost_trial;
ALTER TABLE helper_evals DROP COLUMN old_calls;
ALTER TABLE helper_evals DROP COLUMN old_cost_usd;
DROP INDEX helper_evals_running;
ALTER TABLE helper_tip_counted DROP COLUMN ignored_before;
ALTER TABLE helper_tip_counted DROP COLUMN shown_before;
ALTER TABLE helper_holidays DROP COLUMN made;
ALTER TABLE helper_tips DROP COLUMN made;
ALTER TABLE helper_cards DROP COLUMN made;
DROP INDEX house_listings_videos;
