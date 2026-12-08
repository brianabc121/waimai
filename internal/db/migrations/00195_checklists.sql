-- +goose Up
-- Daily checklists (docs/CHECKLIST_DESIGN.md): the owner writes what the
-- staff do each day, down to the minute; the staff tick, photograph or write
-- each thing on the workbench; the system keeps who did what and when, and
-- reminds those at work of what is not done.

-- "other posts" (section 5.3, Q6): names the owner gives (waiter, cleaner),
-- used to send checklists and training to; they take no order tasks
CREATE TABLE staff_post_names (
    id         BIGSERIAL PRIMARY KEY,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    name       TEXT NOT NULL CHECK (name <> '' AND length(name) <= 20),
    sort       INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (id, branch_id)
);
CREATE UNIQUE INDEX staff_post_names_name ON staff_post_names (branch_id, lower(name));

ALTER TABLE staff_posts DROP CONSTRAINT staff_posts_kind_check,
    ADD CONSTRAINT staff_posts_kind_check CHECK (kind IN ('station', 'packing', 'rider', 'warehouse', 'pickup_point', 'custom')),
    ADD COLUMN custom_post_id BIGINT,
    ADD CONSTRAINT staff_posts_custom_fk FOREIGN KEY (custom_post_id, branch_id) REFERENCES staff_post_names (id, branch_id) ON DELETE CASCADE,
    ADD CONSTRAINT staff_posts_custom_check CHECK ((kind = 'custom') = (custom_post_id IS NOT NULL));
DROP INDEX staff_posts_unique;
CREATE UNIQUE INDEX staff_posts_unique ON staff_posts (user_id, branch_id, kind, COALESCE(station_id, 0), COALESCE(custom_post_id, 0));

-- a checklist belongs to the merchant (section 12) and applies to some of its
-- stores; branch_id is the store it was written in: its language and its
-- translations (content_translations, entity checklist / checklist_item)
CREATE TABLE checklists (
    id            BIGSERIAL PRIMARY KEY,
    merchant_id   BIGINT NOT NULL REFERENCES merchants(id),
    branch_id     BIGINT NOT NULL REFERENCES branches(id),
    name          TEXT NOT NULL CHECK (name <> '' AND length(name) <= 40),
    icon          TEXT NOT NULL DEFAULT '' CHECK (length(icon) <= 16),
    status        TEXT NOT NULL DEFAULT 'on' CHECK (status IN ('on', 'off')),
    -- shared: one for everyone it is sent to; each: one per person at work
    split         TEXT NOT NULL DEFAULT 'shared' CHECK (split IN ('shared', 'each')),
    -- which days (section 5.2)
    days_kind     TEXT NOT NULL DEFAULT 'daily' CHECK (days_kind IN ('daily', 'weekly', 'monthly', 'once')),
    weekdays      INT[] NOT NULL DEFAULT '{}', -- 0 Sunday .. 6 Saturday
    monthdays     INT[] NOT NULL DEFAULT '{}', -- 1 .. 31
    once_day      DATE,
    -- when it starts: a clock time, or minutes after (before) the store's
    -- opening or closing time, or the start or end of a work shift
    start_anchor  TEXT NOT NULL DEFAULT 'fixed' CHECK (start_anchor IN ('fixed', 'open', 'close', 'shift_start', 'shift_end')),
    start_at      TEXT NOT NULL DEFAULT '09:00' CHECK (start_at ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
    start_offset  INT NOT NULL DEFAULT 0 CHECK (start_offset BETWEEN -720 AND 720),
    start_shift   TEXT NOT NULL DEFAULT '',
    -- several times a day: these clock times (fixed only), or every so many
    -- minutes from the start until a clock time
    times         TEXT[] NOT NULL DEFAULT '{}',
    every_min     INT NOT NULL DEFAULT 0 CHECK (every_min = 0 OR every_min BETWEEN 15 AND 720),
    every_until   TEXT NOT NULL DEFAULT '' CHECK (every_until = '' OR every_until ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
    -- due: minutes after the start, or the opening / closing time itself
    -- ("开门时截止"); closed: minutes after due it can still be done late
    due_min       INT NOT NULL DEFAULT 30 CHECK (due_min BETWEEN 1 AND 1440),
    due_anchor    BOOLEAN NOT NULL DEFAULT false,
    close_min     INT NOT NULL DEFAULT 120 CHECK (close_min BETWEEN 0 AND 1440),
    -- an item with its own clock time is due this long after it
    grace_min     INT NOT NULL DEFAULT 10 CHECK (grace_min BETWEEN 0 AND 240),
    -- reminders (section 8)
    remind_start  BOOLEAN NOT NULL DEFAULT false,
    remind_at     BOOLEAN NOT NULL DEFAULT true,
    remind_before INT NOT NULL DEFAULT 10 CHECK (remind_before BETWEEN 0 AND 240),
    remind_late   BOOLEAN NOT NULL DEFAULT true,
    escalate_min  INT NOT NULL DEFAULT 15 CHECK (escalate_min BETWEEN 0 AND 720),
    created_by    BIGINT REFERENCES users(id),
    updated_by    BIGINT REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    off_at        TIMESTAMPTZ
);
CREATE INDEX checklists_merchant ON checklists (merchant_id);

CREATE TABLE checklist_branches (
    checklist_id BIGINT NOT NULL REFERENCES checklists(id) ON DELETE CASCADE,
    branch_id    BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    PRIMARY KEY (checklist_id, branch_id)
);
CREATE INDEX checklist_branches_branch ON checklist_branches (branch_id);

-- who does it (section 5.3), the union of the rows: everyone, a person, the
-- holders of a post (a station or an other post by its name, so that the
-- same checklist finds them in every store), or a back-office role
CREATE TABLE checklist_targets (
    checklist_id BIGINT NOT NULL REFERENCES checklists(id) ON DELETE CASCADE,
    kind         TEXT NOT NULL CHECK (kind IN ('all', 'user', 'station', 'packing', 'rider', 'warehouse', 'pickup_point', 'custom', 'manager', 'cashier')),
    user_id      BIGINT REFERENCES users(id),
    name         TEXT NOT NULL DEFAULT '',
    CHECK ((kind = 'user') = (user_id IS NOT NULL)),
    CHECK ((kind IN ('station', 'custom')) = (name <> ''))
);
CREATE INDEX checklist_targets_list ON checklist_targets (checklist_id);

CREATE TABLE checklist_items (
    id           BIGSERIAL PRIMARY KEY,
    checklist_id BIGINT NOT NULL REFERENCES checklists(id) ON DELETE CASCADE,
    sort         INT NOT NULL DEFAULT 0,
    name         TEXT NOT NULL CHECK (name <> '' AND length(name) <= 60),
    note         TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 300),
    -- its own clock time, as minutes after the checklist's start; NULL: due
    -- with the checklist
    at_min       INT CHECK (at_min BETWEEN 0 AND 1440),
    method       TEXT NOT NULL DEFAULT 'tick' CHECK (method IN ('tick', 'photo', 'text', 'number', 'okfail', 'scan')),
    min_photos   INT NOT NULL DEFAULT 1 CHECK (min_photos BETWEEN 1 AND 3),
    max_photos   INT NOT NULL DEFAULT 3 CHECK (max_photos BETWEEN 1 AND 3 AND max_photos >= min_photos),
    -- pictures from the phone's album are allowed (Q8: off)
    album        BOOLEAN NOT NULL DEFAULT false,
    -- the photo shows the person themself: only owner and managers see it
    selfie       BOOLEAN NOT NULL DEFAULT false,
    deleted_at   TIMESTAMPTZ
);
CREATE INDEX checklist_items_list ON checklist_items (checklist_id, sort) WHERE deleted_at IS NULL;

-- the reference photos of an item: "this is how done looks" (section 5.4)
CREATE TABLE checklist_refs (
    id         BIGSERIAL PRIMARY KEY,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    item_id    BIGINT REFERENCES checklist_items(id) ON DELETE CASCADE,
    sort       INT NOT NULL DEFAULT 0,
    image      BYTEA,
    object     TEXT,
    created_by BIGINT REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((image IS NULL) <> (object IS NULL))
);
CREATE INDEX checklist_refs_item ON checklist_refs (item_id, sort);

-- one time of a checklist in a store on a day (section 6). A shared one has
-- no user; an "each" one is that person's. The times are worked out when it
-- is made; a time not yet started follows changes of the checklist.
CREATE TABLE checklist_runs (
    id           BIGSERIAL PRIMARY KEY,
    checklist_id BIGINT NOT NULL REFERENCES checklists(id) ON DELETE CASCADE,
    branch_id    BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    day          DATE NOT NULL,
    seq          INT NOT NULL,
    user_id      BIGINT REFERENCES users(id),
    name         TEXT NOT NULL,
    icon         TEXT NOT NULL DEFAULT '',
    starts_at    TIMESTAMPTZ NOT NULL,
    due_at       TIMESTAMPTZ NOT NULL,
    closes_at    TIMESTAMPTZ NOT NULL,
    -- open; done (all on time), late (all done, some late), missed (some not
    -- done when it closed), skipped
    status       TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'done', 'late', 'missed', 'skipped')),
    done_at      TIMESTAMPTZ,
    skip_by      BIGINT REFERENCES users(id),
    skip_reason  TEXT NOT NULL DEFAULT '',
    -- who it was sent to when it started
    assignees    BIGINT[] NOT NULL DEFAULT '{}',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (starts_at <= due_at AND due_at <= closes_at)
);
CREATE UNIQUE INDEX checklist_runs_one ON checklist_runs (checklist_id, branch_id, day, seq, COALESCE(user_id, 0));
CREATE INDEX checklist_runs_branch_day ON checklist_runs (branch_id, day);
CREATE INDEX checklist_runs_open ON checklist_runs (closes_at) WHERE status = 'open';
CREATE INDEX checklist_runs_user ON checklist_runs (user_id, day) WHERE user_id IS NOT NULL;

-- one item of a run, copied from the checklist when the run was made
CREATE TABLE checklist_marks (
    id          BIGSERIAL PRIMARY KEY,
    run_id      BIGINT NOT NULL REFERENCES checklist_runs(id) ON DELETE CASCADE,
    item_id     BIGINT REFERENCES checklist_items(id) ON DELETE SET NULL,
    sort        INT NOT NULL DEFAULT 0,
    name        TEXT NOT NULL,
    method      TEXT NOT NULL,
    min_photos  INT NOT NULL DEFAULT 1,
    max_photos  INT NOT NULL DEFAULT 3,
    album       BOOLEAN NOT NULL DEFAULT false,
    selfie      BOOLEAN NOT NULL DEFAULT false,
    at_time     TIMESTAMPTZ, -- its own clock time, when it has one
    due_at      TIMESTAMPTZ NOT NULL,
    status      TEXT NOT NULL DEFAULT 'todo' CHECK (status IN ('todo', 'done', 'skipped', 'redo', 'missed')),
    done_by     BIGINT REFERENCES users(id),
    done_at     TIMESTAMPTZ,
    late_min    INT NOT NULL DEFAULT 0,
    text        TEXT NOT NULL DEFAULT '',
    -- metres from the store when it was done on a phone that gave its
    -- position (never the position itself), and where it was done
    distance_m  INT,
    via         TEXT NOT NULL DEFAULT '' CHECK (via IN ('', 'work', 'desk')),
    flags       TEXT[] NOT NULL DEFAULT '{}',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX checklist_marks_run ON checklist_marks (run_id, sort);

-- the photos of a mark, watermarked on the phone; purged after the store's
-- keeping time (the row stays, without the file)
CREATE TABLE checklist_photos (
    id         BIGSERIAL PRIMARY KEY,
    mark_id    BIGINT NOT NULL REFERENCES checklist_marks(id) ON DELETE CASCADE,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    user_id    BIGINT REFERENCES users(id),
    image      BYTEA,
    object     TEXT,
    -- the phone's clock when it was taken, and whether it came from the album
    taken_at   TIMESTAMPTZ,
    album      BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    purged_at  TIMESTAMPTZ
);
CREATE INDEX checklist_photos_mark ON checklist_photos (mark_id);
CREATE INDEX checklist_photos_keep ON checklist_photos (branch_id, created_at) WHERE purged_at IS NULL;

-- the reminders sent, so that each goes once (section 8)
CREATE TABLE checklist_alerts (
    run_id   BIGINT NOT NULL REFERENCES checklist_runs(id) ON DELETE CASCADE,
    mark_id  BIGINT NOT NULL DEFAULT 0,
    kind     TEXT NOT NULL CHECK (kind IN ('start', 'at', 'before', 'late', 'escalate', 'manual')),
    user_id  BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (run_id, mark_id, kind, user_id)
);

-- a store's own settings (sections 10, 14)
CREATE TABLE checklist_settings (
    branch_id  BIGINT PRIMARY KEY REFERENCES branches(id) ON DELETE CASCADE,
    photo_days INT NOT NULL DEFAULT 90 CHECK (photo_days IN (30, 90, 180, 365)),
    updated_by BIGINT REFERENCES users(id),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE checklist_settings;
DROP TABLE checklist_alerts;
DROP TABLE checklist_photos;
DROP TABLE checklist_marks;
DROP TABLE checklist_runs;
DROP TABLE checklist_refs;
DROP TABLE checklist_items;
DROP TABLE checklist_targets;
DROP TABLE checklist_branches;
DROP TABLE checklists;
DELETE FROM staff_posts WHERE kind = 'custom';
DROP INDEX staff_posts_unique;
CREATE UNIQUE INDEX staff_posts_unique ON staff_posts (user_id, branch_id, kind, COALESCE(station_id, 0));
ALTER TABLE staff_posts DROP CONSTRAINT staff_posts_custom_check, DROP CONSTRAINT staff_posts_custom_fk,
    DROP COLUMN custom_post_id, DROP CONSTRAINT staff_posts_kind_check,
    ADD CONSTRAINT staff_posts_kind_check CHECK (kind IN ('station', 'packing', 'rider', 'warehouse', 'pickup_point'));
DROP TABLE staff_post_names;
