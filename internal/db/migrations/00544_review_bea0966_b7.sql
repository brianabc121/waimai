-- +goose Up
-- The code review of bea0966, batch 7: the platform's own accounts (docs/OPS_API_DESIGN.md).

-- The order comments come out in: one held for a person comes out after
-- later ones, and the keys' inbox goes on from the last one out, not from
-- the highest number (B54a-3). Set once, the first time a comment is out.
CREATE SEQUENCE post_comments_out_seq;
ALTER TABLE post_comments ADD COLUMN out_no BIGINT, ADD COLUMN out_at TIMESTAMPTZ;
UPDATE post_comments c SET out_no = x.n, out_at = coalesce(c.noticed_at, c.created_at)
    FROM (SELECT id, row_number() OVER (ORDER BY id) AS n FROM post_comments WHERE status = 'published') x WHERE x.id = c.id;
SELECT setval('post_comments_out_seq', (SELECT coalesce(max(out_no), 0) + 1 FROM post_comments), false);
CREATE INDEX post_comments_out ON post_comments (out_no) WHERE out_no IS NOT NULL;
-- +goose StatementBegin
CREATE FUNCTION post_comment_out() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.out_no := nextval('post_comments_out_seq');
    NEW.out_at := clock_timestamp();
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER post_comment_out BEFORE INSERT OR UPDATE OF status ON post_comments
    FOR EACH ROW WHEN (NEW.status = 'published' AND NEW.out_no IS NULL) EXECUTE FUNCTION post_comment_out();

-- a city's number of a day written before the day came (B54a-4)
DELETE FROM ops_caps WHERE at < (day::timestamp AT TIME ZONE 'Asia/Manila');

-- Which turn of the worker has a batch: a turn that lost it (stopped, or
-- another took it after its time) writes no more of it (B54b-1, B54b-6).
ALTER TABLE ops_jobs ADD COLUMN turn BIGINT NOT NULL DEFAULT 0;

-- let in from 黄页 › 导入: not of the key's day, nor of the first fifty of
-- its kind in a city (B54b-15)
ALTER TABLE ops_yp ADD COLUMN by_admin BOOLEAN NOT NULL DEFAULT false;

-- one sent again after the back office decided it (B54b-7), by its ref or,
-- without one, by what it says
CREATE INDEX ops_yp_held_ref_all_idx ON ops_yp_held (key_id, ref, id DESC) WHERE ref <> '';
CREATE INDEX ops_yp_held_input_idx ON ops_yp_held (key_id, md5(input::text)) WHERE ref = '';

-- +goose Down
DROP INDEX ops_yp_held_input_idx;
DROP INDEX ops_yp_held_ref_all_idx;
ALTER TABLE ops_yp DROP COLUMN by_admin;
ALTER TABLE ops_jobs DROP COLUMN turn;
DROP TRIGGER post_comment_out ON post_comments;
DROP FUNCTION post_comment_out();
DROP INDEX post_comments_out;
ALTER TABLE post_comments DROP COLUMN out_at, DROP COLUMN out_no;
DROP SEQUENCE post_comments_out_seq;
