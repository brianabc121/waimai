-- Review 5b80f72, batch 11 (the plaza, second-hand, jobs, news, the mall,
-- SEO and addresses).

-- +goose Up

-- B24-20: a comment's "回复了你" goes once; one put back after an appeal,
-- or kept by the platform after it was folded, was told of already.
ALTER TABLE post_comments ADD COLUMN noticed_at TIMESTAMPTZ;
ALTER TABLE news_comments ADD COLUMN noticed_at TIMESTAMPTZ;
UPDATE post_comments SET noticed_at = created_at WHERE status IN ('published', 'folded');
UPDATE news_comments SET noticed_at = created_at WHERE status IN ('published', 'folded');

-- B25-7: an application the applicant took back while the store had said no
-- or the job had closed keeps that status, and never comes back with it.
ALTER TABLE hire_applications ADD COLUMN withdrawn_at TIMESTAMPTZ;
UPDATE hire_applications SET withdrawn_at = updated_at WHERE status = 'withdrawn';

-- B28a-4: an own domain the platform put to use by hand (a root domain
-- with an A or ALIAS record cannot have a CNAME) is not taken out again by
-- the hourly look at its CNAME.
ALTER TABLE branch_domains ADD COLUMN by_hand BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE branch_domains DROP COLUMN by_hand;
ALTER TABLE hire_applications DROP COLUMN withdrawn_at;
ALTER TABLE news_comments DROP COLUMN noticed_at;
ALTER TABLE post_comments DROP COLUMN noticed_at;
