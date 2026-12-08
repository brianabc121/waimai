-- +goose Up
-- Daily checklists, the second batch (docs/CHECKLIST_DESIGN.md §20): numbers
-- with a normal range and ok / abnormal answers, what was done about one out
-- of range and its retest; the manager's look (fine / do it again); items
-- that may be skipped, a time not done this once, a day the store is shut;
-- the kitchen screen's line and the owner's evening summary.

-- an item's number (a fridge's °C, portions left) and its normal range; what
-- can be done about one out of it (picked from these or written); a retest
-- so many minutes after; whether the manager hears of it at once; whether it
-- may be skipped, and the reasons offered
ALTER TABLE checklist_items
    ADD COLUMN unit         TEXT NOT NULL DEFAULT '' CHECK (length(unit) <= 10),
    ADD COLUMN low          DOUBLE PRECISION,
    ADD COLUMN high         DOUBLE PRECISION,
    ADD COLUMN fixes        TEXT[] NOT NULL DEFAULT '{}',
    ADD COLUMN retest_min   INT NOT NULL DEFAULT 0 CHECK (retest_min BETWEEN 0 AND 240),
    ADD COLUMN tell_boss    BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN skippable    BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN skip_reasons TEXT[] NOT NULL DEFAULT '{}',
    ADD CONSTRAINT checklist_items_range CHECK (low IS NULL OR high IS NULL OR low <= high);

-- the same, copied into each item of a time when it is made; and what was
-- answered: the number, ok or not, whether it was abnormal and what was done.
-- A retest and a "do it again" are items of their own in the same time,
-- pointing at the one they follow. The manager's look: fine or do it again,
-- or a line on one missed.
ALTER TABLE checklist_marks
    ADD COLUMN unit         TEXT NOT NULL DEFAULT '',
    ADD COLUMN low          DOUBLE PRECISION,
    ADD COLUMN high         DOUBLE PRECISION,
    ADD COLUMN fixes        TEXT[] NOT NULL DEFAULT '{}',
    ADD COLUMN retest_min   INT NOT NULL DEFAULT 0,
    ADD COLUMN tell_boss    BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN skippable    BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN skip_reasons TEXT[] NOT NULL DEFAULT '{}',
    ADD COLUMN value        DOUBLE PRECISION,
    ADD COLUMN ok           BOOLEAN,
    ADD COLUMN abnormal     BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN fix          TEXT NOT NULL DEFAULT '' CHECK (length(fix) <= 100),
    ADD COLUMN retest_of    BIGINT REFERENCES checklist_marks(id) ON DELETE CASCADE,
    ADD COLUMN redo_of      BIGINT REFERENCES checklist_marks(id) ON DELETE CASCADE,
    ADD COLUMN review       TEXT NOT NULL DEFAULT '' CHECK (review IN ('', 'ok', 'redo')),
    ADD COLUMN review_by    BIGINT REFERENCES users(id),
    ADD COLUMN review_at    TIMESTAMPTZ,
    ADD COLUMN review_note  TEXT NOT NULL DEFAULT '' CHECK (length(review_note) <= 200);
CREATE INDEX checklist_marks_abnormal ON checklist_marks (run_id) WHERE abnormal AND review = '';

-- a time not done: this once (run), or the whole day the store is shut (day)
ALTER TABLE checklist_runs
    ADD COLUMN skip_kind TEXT NOT NULL DEFAULT '' CHECK (skip_kind IN ('', 'run', 'day'));

-- the days a store is shut (§6.3): its times not started are not done
CREATE TABLE checklist_days_off (
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    day        DATE NOT NULL,
    reason     TEXT NOT NULL DEFAULT '' CHECK (length(reason) <= 100),
    created_by BIGINT REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, day)
);

ALTER TABLE checklist_alerts DROP CONSTRAINT checklist_alerts_kind_check,
    ADD CONSTRAINT checklist_alerts_kind_check CHECK (kind IN ('start', 'at', 'before', 'late', 'escalate', 'manual', 'abnormal', 'redo'));

-- the owner's evening summary (§8.2), once a day a store
CREATE TABLE checklist_summaries (
    branch_id BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    day       DATE NOT NULL,
    sent_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, day)
);

ALTER TABLE checklist_settings
    ADD COLUMN kitchen_bar BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN summary     BOOLEAN NOT NULL DEFAULT true;

-- +goose Down
ALTER TABLE checklist_settings DROP COLUMN summary, DROP COLUMN kitchen_bar;
DROP TABLE checklist_summaries;
DELETE FROM checklist_alerts WHERE kind IN ('abnormal', 'redo');
ALTER TABLE checklist_alerts DROP CONSTRAINT checklist_alerts_kind_check,
    ADD CONSTRAINT checklist_alerts_kind_check CHECK (kind IN ('start', 'at', 'before', 'late', 'escalate', 'manual'));
DROP TABLE checklist_days_off;
ALTER TABLE checklist_runs DROP COLUMN skip_kind;
DELETE FROM checklist_marks WHERE retest_of IS NOT NULL OR redo_of IS NOT NULL;
DROP INDEX checklist_marks_abnormal;
ALTER TABLE checklist_marks DROP COLUMN review_note, DROP COLUMN review_at, DROP COLUMN review_by, DROP COLUMN review,
    DROP COLUMN redo_of, DROP COLUMN retest_of, DROP COLUMN fix, DROP COLUMN abnormal, DROP COLUMN ok, DROP COLUMN value,
    DROP COLUMN skip_reasons, DROP COLUMN skippable, DROP COLUMN tell_boss, DROP COLUMN retest_min, DROP COLUMN fixes,
    DROP COLUMN high, DROP COLUMN low, DROP COLUMN unit;
ALTER TABLE checklist_items DROP CONSTRAINT checklist_items_range, DROP COLUMN skip_reasons, DROP COLUMN skippable,
    DROP COLUMN tell_boss, DROP COLUMN retest_min, DROP COLUMN fixes, DROP COLUMN high, DROP COLUMN low, DROP COLUMN unit;
