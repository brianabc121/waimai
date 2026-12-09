-- +goose Up
-- Training exams, the second batch (docs/TRAINING_EXAM_DESIGN.md §7, §8):
-- an exam drawn from the question bank, sent to people like a must manual;
-- each person's paper drawn when they start, timed on the server, marked on
-- the server; two tries a round, a new round the next day; a certificate.

-- an exam (§7.1). scope: the questions drawn, [{"manual": id, "n": 10}]
-- (manual 0: the merchant's questions of no manual); empty with all_bank:
-- the whole bank, questions at random. branch_id: the store it was written
-- in (its language).
CREATE TABLE training_exams (
    id            BIGSERIAL PRIMARY KEY,
    merchant_id   BIGINT NOT NULL REFERENCES merchants(id),
    branch_id     BIGINT NOT NULL REFERENCES branches(id),
    title         TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 60),
    scope         JSONB NOT NULL DEFAULT '[]',
    all_bank      BOOLEAN NOT NULL DEFAULT false,
    questions     INT NOT NULL DEFAULT 30 CHECK (questions BETWEEN 1 AND 100),
    minutes       INT NOT NULL DEFAULT 20 CHECK (minutes BETWEEN 0 AND 120), -- 0: no limit
    pass          INT NOT NULL DEFAULT 90 CHECK (pass BETWEEN 60 AND 100),
    tries         INT NOT NULL DEFAULT 2 CHECK (tries BETWEEN 1 AND 5),
    -- after handing in: the score, the questions wrong, the right answers and why (all), or the score only
    review        TEXT NOT NULL DEFAULT 'all' CHECK (review IN ('all', 'score')),
    all_branches  BOOLEAN NOT NULL DEFAULT true,
    due_days      INT CHECK (due_days IS NULL OR due_days BETWEEN 1 AND 365),
    due_date      DATE,
    -- a pass holds this many months (the third batch sends it again before it runs out)
    valid_months  INT CHECK (valid_months IS NULL OR valid_months IN (3, 6, 12, 24)),
    -- the manuals it draws from that are musts of the person, learned first (a nudge, not a gate)
    learn_first   BOOLEAN NOT NULL DEFAULT false,
    status        TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'live', 'ended')),
    created_by    BIGINT REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at  TIMESTAMPTZ,
    ended_at      TIMESTAMPTZ,
    deleted_at    TIMESTAMPTZ
);
CREATE INDEX training_exams_merchant ON training_exams (merchant_id) WHERE deleted_at IS NULL;

CREATE TABLE training_exam_branches (
    exam_id   BIGINT NOT NULL REFERENCES training_exams(id) ON DELETE CASCADE,
    branch_id BIGINT NOT NULL REFERENCES branches(id),
    PRIMARY KEY (exam_id, branch_id)
);

-- who takes it (§7.1, as training_rules): everyone, a post, a role, a
-- person, new staff (who joined after the rule was made)
CREATE TABLE training_exam_rules (
    id         BIGSERIAL PRIMARY KEY,
    exam_id    BIGINT NOT NULL REFERENCES training_exams(id) ON DELETE CASCADE,
    target     TEXT NOT NULL CHECK (target IN ('all', 'post', 'role', 'user', 'new_hire')),
    ref        TEXT NOT NULL DEFAULT '' CHECK (length(ref) <= 40),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX training_exam_rules_exam ON training_exam_rules (exam_id);

-- a person and an exam (§7.3): the round they are in and its tries left,
-- the day it is due, the best score, the day they passed (a certificate
-- until valid_to). Someone the rules no longer name is no longer asked
-- (active false); their scores stay.
CREATE TABLE training_exam_takers (
    exam_id      BIGINT NOT NULL REFERENCES training_exams(id) ON DELETE CASCADE,
    user_id      BIGINT NOT NULL REFERENCES users(id),
    branch_id    BIGINT NOT NULL REFERENCES branches(id),
    active       BOOLEAN NOT NULL DEFAULT true,
    since        TIMESTAMPTZ NOT NULL DEFAULT now(),
    due_on       DATE,
    round        INT NOT NULL DEFAULT 1 CHECK (round >= 1),
    tries_left   INT NOT NULL CHECK (tries_left >= 0),
    best         INT CHECK (best BETWEEN 0 AND 100),
    passed_at    TIMESTAMPTZ,
    valid_to     DATE,
    told_at      TIMESTAMPTZ,
    reminded_on  DATE,
    -- the store's "提醒没考的人", once a day
    nudged_on    DATE,
    -- the round whose tries all failed was told to the managers
    failed_told  INT NOT NULL DEFAULT 0,
    PRIMARY KEY (exam_id, user_id)
);
CREATE INDEX training_exam_takers_user ON training_exam_takers (user_id);

-- one try (§7.2, §7.4): the paper drawn (the questions as they were, their
-- options in the order shown, the answers), what was picked, the deadline
-- kept on the server, the score.
CREATE TABLE training_exam_tries (
    id           BIGSERIAL PRIMARY KEY,
    exam_id      BIGINT NOT NULL REFERENCES training_exams(id) ON DELETE CASCADE,
    user_id      BIGINT NOT NULL REFERENCES users(id),
    round        INT NOT NULL,
    started_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    deadline     TIMESTAMPTZ,
    submitted_at TIMESTAMPTZ,
    paper        JSONB NOT NULL,
    picked       JSONB NOT NULL DEFAULT '{}',
    marked       JSONB NOT NULL DEFAULT '[]',
    saved_at     TIMESTAMPTZ,
    -- too many wrong to pass any more: told once, the answers given so far
    -- stay as they are (telling it must not tell which one was wrong)
    hopeless_at  TIMESTAMPTZ,
    pass         INT NOT NULL,
    total        INT NOT NULL,
    rights       INT,
    score        INT CHECK (score BETWEEN 0 AND 100),
    passed       BOOLEAN
);
CREATE INDEX training_exam_tries_taker ON training_exam_tries (exam_id, user_id);
CREATE INDEX training_exam_tries_open ON training_exam_tries (deadline) WHERE submitted_at IS NULL;

-- +goose Down
DROP TABLE training_exam_tries;
DROP TABLE training_exam_takers;
DROP TABLE training_exam_rules;
DROP TABLE training_exam_branches;
DROP TABLE training_exams;
