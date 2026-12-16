-- +goose Up
-- 培训手册第三批：必学和进度 (docs/TRAINING_DESIGN.md §6.3, §6.4, §8.1)

-- when someone began working in a store: "new staff" (§6.3) are those who
-- join after the rule was set, and learn within days of joining
ALTER TABLE user_branch_roles ADD COLUMN created_at TIMESTAMPTZ NOT NULL DEFAULT now();
-- those working before are not new to a rule kept before: they joined when
-- their account was made, not now (review 5b80f72 M3-5)
UPDATE user_branch_roles r SET created_at = u.created_at FROM users u WHERE u.id = r.user_id AND u.created_at < r.created_at;

-- when a rule was first set; kept when the manual is saved again
ALTER TABLE training_rules ADD COLUMN created_at TIMESTAMPTZ NOT NULL DEFAULT now();
ALTER TABLE training_rules ADD CONSTRAINT training_rules_due CHECK (due_days IS NULL OR due_date IS NULL);

-- who has to learn a manual, and by when (§6.3, §16.1). Worked out again
-- whenever the rules, the manual or the staff change (syncTrainingDue), so
-- that since stays the day it was first sent. due_on is the last day, in the
-- store's time; none means no due. told_at: the reminder that it was sent;
-- reminded_on: the day of the last "due soon" reminder; nudged_on: the day
-- the store last pressed "提醒没学完的人" (§6.4: at most once a day).
CREATE TABLE training_assignments (
    manual_id   BIGINT NOT NULL REFERENCES training_manuals(id) ON DELETE CASCADE,
    user_id     BIGINT NOT NULL REFERENCES users(id),
    branch_id   BIGINT NOT NULL REFERENCES branches(id),
    since       TIMESTAMPTZ NOT NULL DEFAULT now(),
    due_on      DATE,
    told_at     TIMESTAMPTZ,
    reminded_on DATE,
    nudged_on   DATE,
    PRIMARY KEY (manual_id, user_id)
);
CREATE INDEX training_assignments_user ON training_assignments (user_id);
CREATE INDEX training_assignments_branch ON training_assignments (branch_id);

-- +goose Down
DROP TABLE training_assignments;
ALTER TABLE training_rules DROP CONSTRAINT training_rules_due;
ALTER TABLE training_rules DROP COLUMN created_at;
ALTER TABLE user_branch_roles DROP COLUMN created_at;
