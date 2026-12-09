-- +goose Up
-- Training manuals, the fourth batch (docs/TRAINING_DESIGN.md §6.6–§6.9):
-- a quiz and the trainer's check live in the manual's draft and published
-- copies (they change with a version); each publish is kept as a version,
-- minor or important; a manual may ask its person in charge to review it
-- every few months; the trainers of a store and what they may check.

ALTER TABLE training_manuals
    -- remind the person in charge every 3, 6 or 12 months (§5.5); NULL: never
    ADD COLUMN review_months INT CHECK (review_months IS NULL OR review_months IN (3, 6, 12)),
    ADD COLUMN review_due    DATE;
CREATE INDEX training_manuals_review ON training_manuals (review_due) WHERE review_due IS NOT NULL AND deleted_at IS NULL;

CREATE TABLE training_versions (
    manual_id    BIGINT NOT NULL REFERENCES training_manuals(id) ON DELETE CASCADE,
    version      INT NOT NULL CHECK (version > 0),
    published_by BIGINT REFERENCES users(id),
    published_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- an important update asks those who learned it to read the steps changed again (§6.8, Q13)
    major        BOOLEAN NOT NULL DEFAULT false,
    note         TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 100),
    doc          JSONB NOT NULL,
    -- the steps new or changed since the version before
    changed      BIGINT[] NOT NULL DEFAULT '{}',
    PRIMARY KEY (manual_id, version)
);

ALTER TABLE training_progress
    -- the quiz (§6.6): the best score in percent, the tries, passed the quiz now asked
    ADD COLUMN quiz_best  INT CHECK (quiz_best IS NULL OR quiz_best BETWEEN 0 AND 100),
    ADD COLUMN quiz_tries INT NOT NULL DEFAULT 0 CHECK (quiz_tries >= 0),
    ADD COLUMN quiz_ok    BOOLEAN NOT NULL DEFAULT false,
    -- the trainer's check (§6.7): ok, or not yet with why; NULL waits
    ADD COLUMN signoff        TEXT CHECK (signoff IN ('ok', 'not_yet')),
    ADD COLUMN signoff_by     BIGINT REFERENCES users(id),
    ADD COLUMN signoff_at     TIMESTAMPTZ,
    ADD COLUMN signoff_note   TEXT NOT NULL DEFAULT '' CHECK (length(signoff_note) <= 200),
    ADD COLUMN signoff_checks TEXT[] NOT NULL DEFAULT '{}',
    -- after an important update: the steps to read again, and what changed
    ADD COLUMN again      BIGINT[] NOT NULL DEFAULT '{}',
    ADD COLUMN again_note TEXT NOT NULL DEFAULT '',
    ADD COLUMN again_at   TIMESTAMPTZ;
CREATE INDEX training_progress_signoff ON training_progress (manual_id) WHERE done_at IS NOT NULL AND signoff IS NULL;

-- how often each question of a quiz was answered wrong, for the store to see
-- which one its manual did not make clear (§6.4 "按手册")
CREATE TABLE training_quiz_misses (
    manual_id   BIGINT NOT NULL REFERENCES training_manuals(id) ON DELETE CASCADE,
    question_id BIGINT NOT NULL,
    tries       INT NOT NULL DEFAULT 0,
    misses      INT NOT NULL DEFAULT 0,
    PRIMARY KEY (manual_id, question_id)
);

-- after an important update a must is read again within a week, when its rule had a due
ALTER TABLE training_assignments ADD COLUMN again_due DATE;

-- the people who check others in a store (§6.7, Q11), with the posts whose
-- manuals they may check (NULL: all); the owner and those with
-- training.signoff check every manual without being listed
CREATE TABLE training_trainers (
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    user_id    BIGINT NOT NULL REFERENCES users(id),
    posts      TEXT[],
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, user_id)
);

-- +goose Down
DROP TABLE training_trainers;
ALTER TABLE training_assignments DROP COLUMN again_due;
DROP TABLE training_quiz_misses;
DROP INDEX training_progress_signoff;
ALTER TABLE training_progress DROP COLUMN quiz_best, DROP COLUMN quiz_tries, DROP COLUMN quiz_ok,
    DROP COLUMN signoff, DROP COLUMN signoff_by, DROP COLUMN signoff_at, DROP COLUMN signoff_note, DROP COLUMN signoff_checks,
    DROP COLUMN again, DROP COLUMN again_note, DROP COLUMN again_at;
DROP TABLE training_versions;
DROP INDEX training_manuals_review;
ALTER TABLE training_manuals DROP COLUMN review_months, DROP COLUMN review_due;
