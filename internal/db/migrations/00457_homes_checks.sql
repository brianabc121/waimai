-- 广场“房屋”第三批③上 (docs/HOMES_DESIGN.md §23.10): 产权核验 (FY59) and
-- 执照核对 (FY56, FY60).
-- +goose Up

-- a lister asks the platform to look at the papers of a home (FY59): the
-- title and the owner's ID (title), a lease and the owner's yes for a
-- sublet (lease), an agent's exclusive mandate (mandate). The papers come
-- one photo at a time into a draft, then it is sent (pending); one draft or
-- one waiting at a time for a home; ok, the home carries the mark for 180
-- days (house_listings.papers_ok_at, of papers_kind: 产权已核验, 转租已核验,
-- 委托已核验), till where it is changes. The papers are sealed
-- (house_check_files) and deleted 30 days after the platform decides
-- (files_gone_at), a draft left a day with them.
CREATE TABLE house_checks (
    id           BIGSERIAL PRIMARY KEY,
    house_id     BIGINT NOT NULL REFERENCES house_listings(id) ON DELETE CASCADE,
    -- who asked: the customer who listed it, or the store and its member of staff
    customer_id  BIGINT REFERENCES customers(id) ON DELETE CASCADE,
    branch_id    BIGINT REFERENCES branches(id) ON DELETE CASCADE,
    user_id      BIGINT REFERENCES users(id) ON DELETE SET NULL,
    kind         TEXT NOT NULL CHECK (kind IN ('title', 'lease', 'mandate')),
    note         TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 300),
    status       TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'pending', 'ok', 'refused')),
    -- why not, for the lister
    reason       TEXT NOT NULL DEFAULT '' CHECK (char_length(reason) <= 300),
    decided_by   BIGINT REFERENCES users(id) ON DELETE SET NULL,
    decided_at   TIMESTAMPTZ,
    files_gone_at TIMESTAMPTZ,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    sent_at      TIMESTAMPTZ,
    CHECK (num_nonnulls(customer_id, branch_id) = 1),
    CHECK ((status IN ('draft', 'pending')) = (decided_at IS NULL)),
    CHECK ((status = 'draft') = (sent_at IS NULL))
);
CREATE UNIQUE INDEX house_checks_open ON house_checks (house_id) WHERE status IN ('draft', 'pending');
CREATE INDEX house_checks_queue ON house_checks (sent_at) WHERE status = 'pending';
CREATE INDEX house_checks_house ON house_checks (house_id, id DESC);
CREATE INDEX house_checks_files ON house_checks (decided_at) WHERE decided_at IS NOT NULL AND files_gone_at IS NULL;

-- the papers, each a photo sealed with its own key (vault purpose
-- house_doc), in the database or the private bucket (object)
CREATE TABLE house_check_files (
    token    TEXT PRIMARY KEY,
    check_id BIGINT NOT NULL REFERENCES house_checks(id) ON DELETE CASCADE,
    n        SMALLINT NOT NULL CHECK (n BETWEEN 1 AND 8),
    image    BYTEA,
    object   TEXT,
    UNIQUE (check_id, n),
    CHECK (image IS NOT NULL OR object IS NOT NULL)
);

ALTER TABLE house_listings ADD COLUMN papers_ok_at TIMESTAMPTZ,
    ADD COLUMN papers_kind TEXT NOT NULL DEFAULT '' CHECK (papers_kind IN ('', 'title', 'lease', 'mandate'));

-- +goose Down
ALTER TABLE house_listings DROP COLUMN IF EXISTS papers_ok_at, DROP COLUMN IF EXISTS papers_kind;
DROP TABLE IF EXISTS house_check_files;
DROP TABLE IF EXISTS house_checks;
