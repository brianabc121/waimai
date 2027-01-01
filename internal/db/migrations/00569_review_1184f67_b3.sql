-- +goose Up
-- 审查 1184f67（R14）第 3 批（docs/reviews/R14-1184f67.md 第 7.3 节）：功能助手夜里学。

-- B57c-19: an answer shows several entries; which one 带我去 was pressed on,
-- known even when the page goes before the walk ends ('' not said).
ALTER TABLE helper_asks ADD COLUMN clicked_entry text NOT NULL DEFAULT '';

-- B57c-3: a night that failed halfway is tried again the same day, three
-- times at most.
ALTER TABLE helper_learn_runs ADD COLUMN tries int NOT NULL DEFAULT 1;

-- B57c-25: since when a thing is held: counted once in the weekly report,
-- not every night it is tried again; NULL once it is in use.
ALTER TABLE helper_learned ADD COLUMN held_at timestamptz;
UPDATE helper_learned SET held_at = updated_at WHERE status = 'hold';

-- +goose Down
ALTER TABLE helper_learned DROP COLUMN held_at;
ALTER TABLE helper_learn_runs DROP COLUMN tries;
ALTER TABLE helper_asks DROP COLUMN clicked_entry;
