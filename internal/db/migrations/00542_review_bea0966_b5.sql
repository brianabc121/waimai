-- Review R13 (main bea0966), batch 5: homes (docs/HOMES_DESIGN.md).

-- +goose Up

-- The day a home left the list: taken off, rented or sold, run out of days,
-- or deleted while up. Listed again within the days kept (FY48), a home
-- keeps the day it first went out; that was counted from when its old row
-- was deleted (B51a-3).
ALTER TABLE house_listings ADD COLUMN ended_at TIMESTAMPTZ;

-- One post of a home in the feed at a time; one its writer deleted does not
-- count, as a directory entry's (posts_one_a_yp), and it may be sent again
-- (M3-1, brian 2026-12-28).
DROP INDEX posts_house;
CREATE UNIQUE INDEX posts_house ON posts (house_id) WHERE house_id IS NOT NULL AND status <> 'deleted';

-- Up to which home a kept search and a want were looked through for new
-- ones: apart from when their owner last opened them (seen_at), so that the
-- list goes on saying how many are new after a reminder (B51c-17), and one
-- nothing fits is not read again every round, in the way of the rest (B51c-4).
ALTER TABLE house_alerts ADD COLUMN looked_at TIMESTAMPTZ NOT NULL DEFAULT now();
UPDATE house_alerts SET looked_at = seen_at;
ALTER TABLE house_wants ADD COLUMN looked_at TIMESTAMPTZ NOT NULL DEFAULT now();
UPDATE house_wants SET looked_at = seen_at;

-- What visitors said goes with their account or the conversation; the counts
-- on the home follow (B51c-26: a home kept its mark with nobody left who
-- had said it is as listed).
-- +goose StatementBegin
CREATE FUNCTION house_feedback_gone() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.answer = 'same' THEN
        UPDATE house_listings SET seen_same = greatest(seen_same - 1, 0) WHERE id = OLD.house_id;
    ELSIF OLD.answer IN ('fake', 'pay_first') THEN
        UPDATE house_listings SET seen_bad = greatest(seen_bad - 1, 0) WHERE id = OLD.house_id;
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER house_feedback_gone AFTER DELETE ON house_feedback FOR EACH ROW EXECUTE FUNCTION house_feedback_gone();
UPDATE house_listings h SET seen_same = f.same, seen_bad = f.bad
    FROM (SELECT l.id, count(*) FILTER (WHERE b.answer = 'same') AS same, count(*) FILTER (WHERE b.answer IN ('fake', 'pay_first')) AS bad
          FROM house_listings l LEFT JOIN house_feedback b ON b.house_id = l.id WHERE l.seen_same > 0 OR l.seen_bad > 0 GROUP BY l.id) f
    WHERE h.id = f.id AND (h.seen_same, h.seen_bad) <> (f.same, f.bad);

-- Rows that go with their parent are found by it (M3-10): each one deleted
-- read the whole table of the other.
CREATE INDEX house_viewings_thread ON house_viewings (thread_id);
CREATE INDEX house_want_answers_thread ON house_want_answers (thread_id) WHERE thread_id IS NOT NULL;
CREATE INDEX house_want_answers_house ON house_want_answers (house_id);
CREATE INDEX deal_threads_house_want ON deal_threads (house_want_id) WHERE house_want_id IS NOT NULL;
CREATE INDEX house_reveals_house ON house_reveals (house_id);
CREATE INDEX ops_yp_job ON ops_yp (job_id) WHERE job_id IS NOT NULL;
CREATE INDEX ops_yp_held_job ON ops_yp_held (job_id) WHERE job_id IS NOT NULL;
CREATE INDEX yp_entries_post ON yp_entries (post_id) WHERE post_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS house_viewings_thread, house_want_answers_thread, house_want_answers_house, deal_threads_house_want,
    house_reveals_house, ops_yp_job, ops_yp_held_job, yp_entries_post;
DROP TRIGGER house_feedback_gone ON house_feedback;
DROP FUNCTION house_feedback_gone();
ALTER TABLE house_wants DROP COLUMN looked_at;
ALTER TABLE house_alerts DROP COLUMN looked_at;
DROP INDEX posts_house;
-- a home's post that was deleted and sent again: the deleted one is no longer of the home (review 1184f67 M3-6)
UPDATE posts p SET house_id = NULL WHERE house_id IS NOT NULL AND status = 'deleted'
    AND EXISTS (SELECT 1 FROM posts q WHERE q.house_id = p.house_id AND q.id > p.id);
CREATE UNIQUE INDEX posts_house ON posts (house_id) WHERE house_id IS NOT NULL;
ALTER TABLE house_listings DROP COLUMN IF EXISTS ended_at;
