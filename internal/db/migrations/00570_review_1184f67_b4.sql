-- +goose Up
-- 审查 1184f67（R14）第 4 批（docs/reviews/R14-1184f67.md 第 7.4 节）：功能助手写答案、每周体检。

-- B57d-1: since when an answer is in this trial: the questions of an earlier
-- one do not count in it.
ALTER TABLE helper_learned ADD COLUMN trial_from timestamptz;
UPDATE helper_learned SET trial_from = updated_at WHERE status = 'trial';

-- B57d-10: since when a weekly check stopped the learning: what is in trial
-- has so much longer once the platform says to go on.
-- B57d-18: how often this week's evaluation was begun (one cut off is begun
-- again, three times at most).
ALTER TABLE helper_learn_runs ADD COLUMN frozen_at timestamptz;
ALTER TABLE helper_learn_runs ADD COLUMN eval_tries int NOT NULL DEFAULT 0;
UPDATE helper_learn_runs SET frozen_at = started_at WHERE frozen;

-- +goose Down
ALTER TABLE helper_learn_runs DROP COLUMN eval_tries;
ALTER TABLE helper_learn_runs DROP COLUMN frozen_at;
ALTER TABLE helper_learned DROP COLUMN trial_from;
