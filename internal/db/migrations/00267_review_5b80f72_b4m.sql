-- +goose Up
-- Review 5b80f72, batch 4, middle part (docs/SECURITY_DESIGN.md §13).

-- B22a-11: an inquiry opened only to answer "忘掉我的信息" is not counted in
-- the day's inquiries of the conversation or the store.
ALTER TABLE assist_cases ADD COLUMN only_forget BOOLEAN NOT NULL DEFAULT false;

-- B22b-22: a hard case the platform deleted is not taken again from the same
-- inquiry (the nightly collection looks two days back).
CREATE TABLE assist_hard_gone (
    key TEXT PRIMARY KEY,
    at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- B22b-13: the learning's work (the conversation's lines, other customers'
-- questions for its trials) is sealed with the month's chat key, as the chat
-- is; so are the customers' questions in the weekly report. Not launched:
-- the work under way and the reports so far go.
DELETE FROM assist_learn_work;
ALTER TABLE assist_learn_work DROP COLUMN state;
ALTER TABLE assist_learn_work ADD COLUMN state BYTEA;
DELETE FROM assist_weekly;
ALTER TABLE assist_weekly ADD COLUMN gaps BYTEA;

-- +goose Down
ALTER TABLE assist_weekly DROP COLUMN gaps;
ALTER TABLE assist_learn_work DROP COLUMN state;
ALTER TABLE assist_learn_work ADD COLUMN state JSONB NOT NULL DEFAULT '{}';
DROP TABLE assist_hard_gone;
ALTER TABLE assist_cases DROP COLUMN only_forget;
