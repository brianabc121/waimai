-- +goose Up
-- Training exams, the third batch (docs/TRAINING_EXAM_DESIGN.md §6.4, §6.5,
-- §7.3, §10): a pass running out is taken again, mock exams, three questions
-- a day, leaving the exam page counted, one phone at a time.

-- three questions a day after clocking in (§6.4), the owner's switch
ALTER TABLE merchants ADD COLUMN training_daily BOOLEAN NOT NULL DEFAULT true;

-- the three questions of a person's day, drawn once so that they stay the
-- same all day; closed: done, or closed by hand (it does not come back today)
CREATE TABLE training_daily (
    user_id     BIGINT NOT NULL REFERENCES users(id),
    day         DATE NOT NULL,
    merchant_id BIGINT NOT NULL REFERENCES merchants(id),
    keys        TEXT[] NOT NULL,
    closed      BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (user_id, day)
);

-- a mock exam (§6.5): no tries used, no score kept for the store, the last
-- ten for the person; the owner sees how many and the best
CREATE TABLE training_mocks (
    id          BIGSERIAL PRIMARY KEY,
    user_id     BIGINT NOT NULL REFERENCES users(id),
    merchant_id BIGINT NOT NULL REFERENCES merchants(id),
    exam_id     BIGINT REFERENCES training_exams(id) ON DELETE SET NULL,
    total       INT NOT NULL CHECK (total BETWEEN 1 AND 100),
    rights      INT NOT NULL CHECK (rights >= 0),
    score       INT NOT NULL CHECK (score BETWEEN 0 AND 100),
    pass        INT NOT NULL,
    seconds     INT NOT NULL DEFAULT 0 CHECK (seconds >= 0),
    at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX training_mocks_user ON training_mocks (user_id, at DESC);

-- a pass running out (§7.3): 14 days before, the exam is asked again (a new
-- round); the pass held so far is kept here until the new one, and still
-- counts until it runs out
ALTER TABLE training_exam_takers ADD COLUMN kept_at TIMESTAMPTZ;
ALTER TABLE training_exam_takers ADD COLUMN kept_to DATE;
ALTER TABLE training_exam_takers ADD COLUMN kept_best INT CHECK (kept_best BETWEEN 0 AND 100);

-- leaving the exam page, counted (§10: marked, never failed for it); the
-- phone the exam is taken on (one at a time)
ALTER TABLE training_exam_tries ADD COLUMN leaves INT NOT NULL DEFAULT 0 CHECK (leaves >= 0);
ALTER TABLE training_exam_tries ADD COLUMN device TEXT NOT NULL DEFAULT '' CHECK (length(device) <= 64);

-- +goose Down
ALTER TABLE training_exam_tries DROP COLUMN device;
ALTER TABLE training_exam_tries DROP COLUMN leaves;
ALTER TABLE training_exam_takers DROP COLUMN kept_best;
ALTER TABLE training_exam_takers DROP COLUMN kept_to;
ALTER TABLE training_exam_takers DROP COLUMN kept_at;
DROP TABLE training_mocks;
DROP TABLE training_daily;
ALTER TABLE merchants DROP COLUMN training_daily;
