-- +goose Up
-- The rota (docs/STAFF_REQUEST_DESIGN.md §6.2, Q4), the second batch: one
-- week a sheet, a person a row, a day a cell. Every store has it; the
-- service staff's weekly hours (staff_hours) and own days (staff_days) are
-- folded in, and bookings read the people's hours from here. The project is
-- not live: the old tables go, nothing is moved over.
--
-- A person is a staff account in the store (user_id), or someone who serves
-- guests without an account (staff_id, service_staff): one of the two.
-- Times are minutes from the store's midnight of the day the shift belongs
-- to; a shift may run past midnight (end_min up to a day after start_min).

DROP TABLE staff_days;
DROP TABLE staff_hours;

-- a store's rota rules (§6.2, §6.9)
CREATE TABLE rota_settings (
    branch_id      BIGINT PRIMARY KEY REFERENCES branches(id) ON DELETE CASCADE,
    -- a week over this many hours is pointed out
    week_hours_max INT NOT NULL DEFAULT 48 CHECK (week_hours_max BETWEEN 1 AND 168),
    updated_by     BIGINT REFERENCES users(id),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- the week as it usually is: what makes a new week, and the hours of a week
-- nobody has made yet (bookings far ahead)
CREATE TABLE rota_templates (
    id         BIGSERIAL PRIMARY KEY,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    user_id    BIGINT REFERENCES users(id) ON DELETE CASCADE,
    staff_id   BIGINT REFERENCES service_staff(id) ON DELETE CASCADE,
    CHECK ((user_id IS NULL) <> (staff_id IS NULL)),
    weekday    SMALLINT NOT NULL CHECK (weekday BETWEEN 0 AND 6), -- Sunday 0
    start_min  INT NOT NULL CHECK (start_min BETWEEN 0 AND 2879),
    end_min    INT NOT NULL CHECK (end_min > start_min AND end_min <= start_min + 1440),
    -- the shift's name (早班, 全天), empty for plain hours; the post worked
    label      TEXT NOT NULL DEFAULT '' CHECK (length(label) <= 20),
    post       TEXT NOT NULL DEFAULT '' CHECK (length(post) <= 40)
);
CREATE INDEX rota_templates_branch ON rota_templates (branch_id, weekday);

-- a week someone has made (from the template, by copying, by hand), and what
-- the people were last sent: published is {"u12": ["2026-12-07|600|960|早班|station:3"], "open": [...]}
CREATE TABLE rota_weeks (
    branch_id    BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    monday       DATE NOT NULL CHECK (extract(isodow FROM monday) = 1),
    made_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    made_by      BIGINT REFERENCES users(id),
    published    JSONB,
    published_at TIMESTAMPTZ,
    published_by BIGINT REFERENCES users(id),
    version      INT NOT NULL DEFAULT 0,
    PRIMARY KEY (branch_id, monday)
);

-- one shift of a made week. open: nobody has it (given up for a leave, or
-- let go), for someone of the post to take; from_user_id: whose it was.
-- leave_request_id: the leave that moved it (opened, given to someone) or
-- that it was kept under ("排班以后再改").
CREATE TABLE rota_shifts (
    id               BIGSERIAL PRIMARY KEY,
    branch_id        BIGINT NOT NULL,
    monday           DATE NOT NULL,
    FOREIGN KEY (branch_id, monday) REFERENCES rota_weeks (branch_id, monday) ON DELETE CASCADE,
    day              DATE NOT NULL CHECK (day >= monday AND day < monday + 7),
    user_id          BIGINT REFERENCES users(id) ON DELETE CASCADE,
    staff_id         BIGINT REFERENCES service_staff(id) ON DELETE CASCADE,
    CHECK (user_id IS NULL OR staff_id IS NULL),
    open             BOOLEAN NOT NULL DEFAULT false,
    CHECK (open = (user_id IS NULL AND staff_id IS NULL)),
    from_user_id     BIGINT REFERENCES users(id) ON DELETE SET NULL,
    start_min        INT NOT NULL CHECK (start_min BETWEEN 0 AND 2879),
    end_min          INT NOT NULL CHECK (end_min > start_min AND end_min <= start_min + 1440),
    starts_at        TIMESTAMPTZ NOT NULL,
    ends_at          TIMESTAMPTZ NOT NULL CHECK (ends_at > starts_at),
    label            TEXT NOT NULL DEFAULT '' CHECK (length(label) <= 20),
    post             TEXT NOT NULL DEFAULT '' CHECK (length(post) <= 40),
    -- template, copy, manual, leave (given for a leave), swap, pickup (later)
    source           TEXT NOT NULL DEFAULT 'manual' CHECK (source IN ('template', 'copy', 'manual', 'leave', 'swap', 'pickup')),
    leave_request_id BIGINT REFERENCES staff_requests(id) ON DELETE SET NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX rota_shifts_week ON rota_shifts (branch_id, monday);
CREATE INDEX rota_shifts_user ON rota_shifts (user_id, starts_at) WHERE user_id IS NOT NULL;
CREATE INDEX rota_shifts_staff ON rota_shifts (staff_id, day) WHERE staff_id IS NOT NULL;
CREATE INDEX rota_shifts_from ON rota_shifts (from_user_id, day) WHERE from_user_id IS NOT NULL;

-- at least so many people of a post (empty: anyone) over a stretch of the
-- day (a shift's times) on some days of the week (bit 0 Sunday … bit 6 Saturday)
CREATE TABLE rota_min_staff (
    id         BIGSERIAL PRIMARY KEY,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    post       TEXT NOT NULL DEFAULT '' CHECK (length(post) <= 40),
    days       SMALLINT NOT NULL DEFAULT 127 CHECK (days BETWEEN 1 AND 127),
    start_min  INT NOT NULL CHECK (start_min BETWEEN 0 AND 2879),
    end_min    INT NOT NULL CHECK (end_min > start_min AND end_min <= start_min + 1440),
    label      TEXT NOT NULL DEFAULT '' CHECK (length(label) <= 20),
    min_people INT NOT NULL CHECK (min_people BETWEEN 1 AND 50)
);
CREATE INDEX rota_min_staff_branch ON rota_min_staff (branch_id);

-- +goose Down
DROP TABLE rota_min_staff;
DROP TABLE rota_shifts;
DROP TABLE rota_weeks;
DROP TABLE rota_templates;
DROP TABLE rota_settings;
CREATE TABLE staff_hours (
    staff_id   BIGINT NOT NULL REFERENCES service_staff(id) ON DELETE CASCADE,
    weekday    SMALLINT NOT NULL CHECK (weekday BETWEEN 0 AND 6),
    hours      JSONB NOT NULL DEFAULT '[]',
    PRIMARY KEY (staff_id, weekday)
);
CREATE TABLE staff_days (
    staff_id   BIGINT NOT NULL REFERENCES service_staff(id) ON DELETE CASCADE,
    day        DATE NOT NULL,
    hours      JSONB NOT NULL DEFAULT '[]',
    note       TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 60),
    PRIMARY KEY (staff_id, day)
);
