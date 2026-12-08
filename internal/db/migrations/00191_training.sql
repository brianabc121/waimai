-- +goose Up
-- Training manuals, the first batch (docs/TRAINING_DESIGN.md §5, §6, §8, §12,
-- §13, §16): a merchant's manuals of steps (a PDF's pages, a video, pictures
-- and words), who may read them, what each person has read, and the files.
-- A manual belongs to the merchant and applies to some or all of its stores.

-- the merchant's settings: the watermark on what staff read (Q14), and its
-- space for videos and documents (Q4; NULL is the platform's default, 10 GB)
ALTER TABLE merchants ADD COLUMN training_watermark BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN training_quota_bytes BIGINT CHECK (training_quota_bytes IS NULL OR training_quota_bytes >= 0);

-- the merchant's own shelves; branch_id is the store it was written in, whose
-- language its name is in (§11)
CREATE TABLE training_categories (
    id          BIGSERIAL PRIMARY KEY,
    merchant_id BIGINT NOT NULL REFERENCES merchants(id),
    branch_id   BIGINT NOT NULL REFERENCES branches(id),
    name        TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 20),
    sort        INT NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX training_categories_name ON training_categories (merchant_id, lower(name));

-- the ids of steps: a step keeps its id from draft to publication, so that
-- its translations and what people have read of it stay with it
CREATE SEQUENCE training_step_ids;

-- the files of manuals: pictures, videos (turned into 720p MP4s), PDFs and
-- their pages, the stills of videos. Bytes in data while no object store is
-- set up, else the token of the file there (uploads) in object. A video's or
-- a PDF's original waits in src_* until it is turned; a PDF's stays (the
-- owner may download it).
CREATE TABLE training_files (
    id          BIGSERIAL PRIMARY KEY,
    merchant_id BIGINT NOT NULL REFERENCES merchants(id),
    branch_id   BIGINT NOT NULL REFERENCES branches(id),
    kind        TEXT NOT NULL CHECK (kind IN ('image', 'gif', 'video', 'pdf', 'page', 'poster')),
    name        TEXT NOT NULL DEFAULT '' CHECK (length(name) <= 120),
    mime        TEXT NOT NULL,
    size        BIGINT NOT NULL DEFAULT 0 CHECK (size >= 0),
    data        BYTEA,
    object      TEXT,
    src_mime    TEXT NOT NULL DEFAULT '',
    src_size    BIGINT NOT NULL DEFAULT 0 CHECK (src_size >= 0),
    src_data    BYTEA,
    src_object  TEXT,
    state       TEXT NOT NULL DEFAULT 'ready' CHECK (state IN ('processing', 'ready', 'failed')),
    error       TEXT NOT NULL DEFAULT '',
    width       INT,
    height      INT,
    seconds     INT,
    pages       INT,
    -- a page of a PDF and the still of a video belong to it
    parent_id   BIGINT REFERENCES training_files(id) ON DELETE CASCADE,
    page_no     INT,
    created_by  BIGINT REFERENCES users(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX training_files_merchant ON training_files (merchant_id);
CREATE INDEX training_files_parent ON training_files (parent_id) WHERE parent_id IS NOT NULL;

-- a manual. draft is what the editor shows (§6.8: a published manual is
-- changed in its draft), published what staff read, both
-- {"steps": [{"id", "title", "body", "points", "timer", "media": {"file", "kind"}}]}.
-- branch_id is the store it was written in: its language, and where its
-- translations are kept (§11).
CREATE TABLE training_manuals (
    id            BIGSERIAL PRIMARY KEY,
    merchant_id   BIGINT NOT NULL REFERENCES merchants(id),
    branch_id     BIGINT NOT NULL REFERENCES branches(id),
    category_id   BIGINT REFERENCES training_categories(id) ON DELETE SET NULL,
    title         TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 60),
    -- how it was begun (§5.1) and its template (§7, the second batch)
    start         TEXT NOT NULL CHECK (start IN ('doc', 'video', 'steps')),
    template      TEXT NOT NULL DEFAULT 'none' CHECK (template IN ('none', 'recipe', 'goods', 'service')),
    status        TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published', 'off')),
    version       INT NOT NULL DEFAULT 0,
    draft         JSONB NOT NULL DEFAULT '{"steps": []}',
    published     JSONB,
    published_at  TIMESTAMPTZ,
    -- the draft differs from what was published
    draft_changed BOOLEAN NOT NULL DEFAULT false,
    -- the stores it applies to (§10): all of the merchant's, or those listed
    all_branches  BOOLEAN NOT NULL DEFAULT true,
    -- who may read it (§6.3): all staff of those stores, or those training_rules name
    see_all       BOOLEAN NOT NULL DEFAULT true,
    owner_id      BIGINT REFERENCES users(id),
    created_by    BIGINT REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- deleted (only when switched off): in the trash for 30 days
    deleted_at    TIMESTAMPTZ,
    CHECK (status = 'draft' OR published IS NOT NULL),
    CHECK (deleted_at IS NULL OR status = 'off')
);
CREATE INDEX training_manuals_merchant ON training_manuals (merchant_id) WHERE deleted_at IS NULL;

CREATE TABLE training_manual_branches (
    manual_id BIGINT NOT NULL REFERENCES training_manuals(id) ON DELETE CASCADE,
    branch_id BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    PRIMARY KEY (manual_id, branch_id)
);

-- who a manual is for (§6.3): everyone, a post (ref: station:<id>, packing,
-- rider, warehouse, pickup_point, service), a back-office role (manager,
-- cashier), a person (ref: their user id) or new staff. must: they have to
-- read it by the due (the third batch); else they may read it.
CREATE TABLE training_rules (
    id        BIGSERIAL PRIMARY KEY,
    manual_id BIGINT NOT NULL REFERENCES training_manuals(id) ON DELETE CASCADE,
    target    TEXT NOT NULL CHECK (target IN ('all', 'post', 'role', 'user', 'new_hire')),
    ref       TEXT NOT NULL DEFAULT '' CHECK (length(ref) <= 40),
    must      BOOLEAN NOT NULL DEFAULT false,
    due_days  INT CHECK (due_days IS NULL OR due_days BETWEEN 1 AND 365),
    due_date  DATE
);
CREATE INDEX training_rules_manual ON training_rules (manual_id);

-- what a person has read of a manual (§8): the steps seen, where they are,
-- what of each video they watched ({"file id": [[from, to], ...]} in
-- seconds) and when they said "I have learned it"
CREATE TABLE training_progress (
    user_id      BIGINT NOT NULL REFERENCES users(id),
    manual_id    BIGINT NOT NULL REFERENCES training_manuals(id) ON DELETE CASCADE,
    version      INT NOT NULL,
    seen         BIGINT[] NOT NULL DEFAULT '{}',
    at_step      BIGINT,
    watched      JSONB NOT NULL DEFAULT '{}',
    started_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    done_at      TIMESTAMPTZ,
    done_version INT,
    PRIMARY KEY (user_id, manual_id)
);
CREATE INDEX training_progress_manual ON training_progress (manual_id);

-- who read what, when (§6.5): one row a person, a manual and a day; kept a year
CREATE TABLE training_views (
    user_id   BIGINT NOT NULL REFERENCES users(id),
    manual_id BIGINT NOT NULL REFERENCES training_manuals(id) ON DELETE CASCADE,
    day       DATE NOT NULL,
    seen      BIGINT[] NOT NULL DEFAULT '{}',
    seconds   INT NOT NULL DEFAULT 0 CHECK (seconds >= 0),
    first_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, manual_id, day)
);
CREATE INDEX training_views_manual ON training_views (manual_id, day);

-- +goose Down
DROP TABLE training_views;
DROP TABLE training_progress;
DROP TABLE training_rules;
DROP TABLE training_manual_branches;
DROP TABLE training_manuals;
DROP TABLE training_files;
DROP SEQUENCE training_step_ids;
DROP TABLE training_categories;
ALTER TABLE merchants DROP COLUMN training_watermark, DROP COLUMN training_quota_bytes;
