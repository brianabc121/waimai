-- +goose Up
-- 招聘页新设计 (docs/JOBS_RESEARCH_DESIGN.md): the jobs someone keeps, the
-- new jobs they want to hear of, how soon a poster answers, and a word
-- asked before applying.

-- the jobs a customer keeps (the heart)
CREATE TABLE hire_favs (
    post_id     BIGINT NOT NULL REFERENCES hire_posts(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (post_id, customer_id)
);
CREATE INDEX hire_favs_customer ON hire_favs (customer_id, created_at DESC);

-- 有新的告诉我: the city it is for (none: off), what was looked through up
-- to when, and how many times the customer was told that day
ALTER TABLE seeker_cards
    ADD COLUMN alert_plaza_id BIGINT REFERENCES plazas(id) ON DELETE SET NULL,
    ADD COLUMN looked_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    ADD COLUMN sent_day       DATE,
    ADD COLUMN sent_n         INT NOT NULL DEFAULT 0;
CREATE INDEX seeker_cards_alert ON seeker_cards (alert_plaza_id) WHERE alert_plaza_id IS NOT NULL;

-- when the poster first answered: a message, an interview, a no, a hire
ALTER TABLE hire_applications ADD COLUMN answered_at TIMESTAMPTZ;
UPDATE hire_applications x SET answered_at = m.at
FROM (SELECT t.application_id, min(d.sent_at) AS at FROM deal_threads t JOIN deal_messages d ON d.thread_id = t.id
      WHERE t.application_id IS NOT NULL AND d.sender = 'other' GROUP BY t.application_id) m
WHERE m.application_id = x.id;

-- 先问一句: asked about a job, not applied for it (yet)
ALTER TABLE hire_applications DROP CONSTRAINT hire_applications_status_check;
ALTER TABLE hire_applications ADD CONSTRAINT hire_applications_status_check
    CHECK (status IN ('asking', 'new', 'seen', 'talking', 'interview', 'hired', 'rejected', 'withdrawn', 'closed'));

-- +goose Down
DELETE FROM hire_applications WHERE status = 'asking';
ALTER TABLE hire_applications DROP CONSTRAINT hire_applications_status_check;
ALTER TABLE hire_applications ADD CONSTRAINT hire_applications_status_check
    CHECK (status IN ('new', 'seen', 'talking', 'interview', 'hired', 'rejected', 'withdrawn', 'closed'));
ALTER TABLE hire_applications DROP COLUMN answered_at;
ALTER TABLE seeker_cards DROP COLUMN alert_plaza_id, DROP COLUMN looked_at, DROP COLUMN sent_day, DROP COLUMN sent_n;
DROP TABLE hire_favs;
