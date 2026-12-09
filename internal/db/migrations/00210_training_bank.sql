-- +goose Up
-- Training exams, the first batch (docs/TRAINING_EXAM_DESIGN.md §5, §6): the
-- question bank and practice. The bank is the published manuals' quiz
-- questions and the questions written in it; staff practise the questions of
-- the manuals they may read, like a driving-test app.

-- how many right answers in a row take a question out of a person's wrong
-- book (§6.3, Q6)
ALTER TABLE merchants ADD COLUMN training_wrong_clear INT NOT NULL DEFAULT 2 CHECK (training_wrong_clear BETWEEN 1 AND 3);

-- a question written in the bank (§5.1): of a manual (its chapter) or of
-- none ("其他"). branch_id is the store it was written in: its language and
-- where its translations are kept. A question of a manual goes with it when
-- the manual is deleted.
CREATE TABLE training_bank_questions (
    id          BIGSERIAL PRIMARY KEY,
    merchant_id BIGINT NOT NULL REFERENCES merchants(id),
    branch_id   BIGINT NOT NULL REFERENCES branches(id),
    manual_id   BIGINT REFERENCES training_manuals(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('one', 'many', 'yesno')),
    text        TEXT NOT NULL DEFAULT '' CHECK (length(text) <= 200),
    options     JSONB NOT NULL DEFAULT '[]',
    answer      JSONB NOT NULL DEFAULT '[]',
    picture     BIGINT REFERENCES training_files(id) ON DELETE SET NULL,
    explain     TEXT NOT NULL DEFAULT '' CHECK (length(explain) <= 300),
    -- the step of the manual that tells it ("去看手册这一步")
    step_id     BIGINT,
    -- asked in exams only, never in practice (§5.2, Q4)
    exam_only   BOOLEAN NOT NULL DEFAULT false,
    source      TEXT NOT NULL DEFAULT 'hand' CHECK (source IN ('hand', 'excel', 'ai')),
    -- an AI draft waits for "收进题库" (the third batch)
    status      TEXT NOT NULL DEFAULT 'live' CHECK (status IN ('draft', 'live')),
    created_by  BIGINT REFERENCES users(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ
);
CREATE INDEX training_bank_questions_merchant ON training_bank_questions (merchant_id) WHERE deleted_at IS NULL;

-- how often a question was answered, and right, a day (§5.3: the share right
-- over 90 days). qkey: q<id> for a quiz question (its id is the manual's
-- step id, unique), b<id> for a question of the bank.
CREATE TABLE training_question_stats (
    merchant_id BIGINT NOT NULL REFERENCES merchants(id),
    qkey        TEXT NOT NULL CHECK (qkey ~ '^[qb][0-9]+$'),
    day         DATE NOT NULL,
    tries       INT NOT NULL DEFAULT 0 CHECK (tries >= 0),
    rights      INT NOT NULL DEFAULT 0 CHECK (rights >= 0),
    PRIMARY KEY (merchant_id, qkey, day)
);

-- a person and a question (§6.3): answered how often and right how often,
-- in the wrong book (wrong, and not yet right streak times in a row since),
-- starred. Only the person sees it question by question (§12).
CREATE TABLE training_person_questions (
    user_id     BIGINT NOT NULL REFERENCES users(id),
    merchant_id BIGINT NOT NULL REFERENCES merchants(id),
    qkey        TEXT NOT NULL CHECK (qkey ~ '^[qb][0-9]+$'),
    answered    INT NOT NULL DEFAULT 0 CHECK (answered >= 0),
    rights      INT NOT NULL DEFAULT 0 CHECK (rights >= 0),
    last_right  BOOLEAN,
    last_at     TIMESTAMPTZ,
    in_book     BOOLEAN NOT NULL DEFAULT false,
    misses      INT NOT NULL DEFAULT 0 CHECK (misses >= 0),
    streak      INT NOT NULL DEFAULT 0 CHECK (streak >= 0),
    wrong_at    TIMESTAMPTZ,
    starred     BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (user_id, qkey)
);
CREATE INDEX training_person_questions_merchant ON training_person_questions (merchant_id);

-- what a person practised a day (§6.4: the owner sees days and the share
-- right, never the questions)
CREATE TABLE training_practice_days (
    user_id     BIGINT NOT NULL REFERENCES users(id),
    merchant_id BIGINT NOT NULL REFERENCES merchants(id),
    day         DATE NOT NULL,
    answered    INT NOT NULL DEFAULT 0 CHECK (answered >= 0),
    rights      INT NOT NULL DEFAULT 0 CHECK (rights >= 0),
    PRIMARY KEY (user_id, merchant_id, day)
);

-- +goose Down
DROP TABLE training_practice_days;
DROP TABLE training_person_questions;
DROP TABLE training_question_stats;
DROP TABLE training_bank_questions;
ALTER TABLE merchants DROP COLUMN training_wrong_clear;
