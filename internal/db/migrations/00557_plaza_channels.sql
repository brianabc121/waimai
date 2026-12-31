-- +goose Up
-- The plaza's other channels (docs/PLAZA_CHANNELS_PERF_DESIGN.md).
-- SP6: the answers of those who signed up, still to be forgotten.
CREATE INDEX meetup_people_answers ON meetup_people (meetup_id) WHERE answers IS NOT NULL;

-- +goose Down
DROP INDEX meetup_people_answers;
