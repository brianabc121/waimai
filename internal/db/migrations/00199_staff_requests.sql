-- +goose Up
-- Staff requests (docs/STAFF_REQUEST_DESIGN.md), the first batch: the
-- request centre (leave, a missed clock-in or clock-out, anything else),
-- the kinds of leave and what each person has left, and the hire date.
-- Nothing here is money: leave is counted in days or hours, not in the
-- balance ledger (section 6.3).

-- the day the person started in this store (section 6.3): leave is due
-- after so many months
ALTER TABLE user_branch_roles ADD COLUMN hired_on DATE;

-- a store's own rules for requests (sections 5.3, 6.3, 6.8, 14)
CREATE TABLE request_settings (
    branch_id   BIGINT PRIMARY KEY REFERENCES branches(id) ON DELETE CASCADE,
    -- per kind: {"leave": {"on": true, "approver": "any"}, ...}; a kind left
    -- out is on, approved by a manager or the owner
    kinds       JSONB NOT NULL DEFAULT '{}',
    -- leave asked so many days ahead (a warning, not a stop)
    notice_days INT NOT NULL DEFAULT 3 CHECK (notice_days BETWEEN 0 AND 60),
    -- days no leave may be asked for: [{"from": "2027-02-10", "to": "2027-02-17", "note": "春节"}]
    blackout    JSONB NOT NULL DEFAULT '[]',
    -- a month with more missed clockings than this is pointed out
    punch_flag  INT NOT NULL DEFAULT 3 CHECK (punch_flag BETWEEN 0 AND 31),
    -- how long the photos of a leave (a doctor's note) are kept once decided
    proof_days  INT NOT NULL DEFAULT 90 CHECK (proof_days IN (30, 90, 180, 365)),
    -- hours in a working day: leave asked by the hour against days
    day_hours   NUMERIC(4,2) NOT NULL DEFAULT 8 CHECK (day_hours BETWEEN 1 AND 24),
    updated_by  BIGINT REFERENCES users(id),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- the merchant's kinds of leave (section 6.3). A kind the platform gives
-- (code annual, sick ...) shows the system's name in every language; one
-- the merchant adds has a name written in the store branch_id, translated
-- as content leave_type.name.
CREATE TABLE leave_types (
    id            BIGSERIAL PRIMARY KEY,
    merchant_id   BIGINT NOT NULL REFERENCES merchants(id),
    branch_id     BIGINT NOT NULL REFERENCES branches(id),
    code          TEXT NOT NULL DEFAULT '' CHECK (code IN ('', 'annual', 'sick', 'personal', 'comp', 'maternity',
                      'paternity', 'solo_parent', 'bereavement', 'marriage')),
    name          TEXT NOT NULL DEFAULT '' CHECK (length(name) <= 20),
    color         TEXT NOT NULL DEFAULT '' CHECK (color = '' OR color ~ '^#[0-9a-fA-F]{6}$'),
    paid          BOOLEAN NOT NULL DEFAULT false,
    -- what the balance counts: days, or hours (time off for overtime)
    unit          TEXT NOT NULL DEFAULT 'day' CHECK (unit IN ('day', 'hour')),
    -- a kind counted in days may also be asked for by the hour
    hours_ok      BOOLEAN NOT NULL DEFAULT false,
    -- given each year; NULL: no limit
    yearly        NUMERIC(6,2) CHECK (yearly IS NULL OR yearly BETWEEN 0 AND 400),
    after_months  INT NOT NULL DEFAULT 0 CHECK (after_months BETWEEN 0 AND 120),
    -- at most so many days each time (maternity 105): over it is marked,
    -- like going over the yearly days; NULL: no such limit
    each_max      NUMERIC(6,2) CHECK (each_max IS NULL OR each_max BETWEEN 0 AND 400),
    -- a proof is wanted for more than so many days; NULL: never
    proof_over    NUMERIC(5,2) CHECK (proof_over IS NULL OR proof_over >= 0),
    -- what is left at the next grant is kept up to so much
    carry_max     NUMERIC(6,2) NOT NULL DEFAULT 0 CHECK (carry_max BETWEEN 0 AND 400),
    -- given on 1 January, or on the day the person was hired
    grant_on      TEXT NOT NULL DEFAULT 'jan1' CHECK (grant_on IN ('jan1', 'hired')),
    -- earned by overtime (the second batch), not given each year
    from_overtime BOOLEAN NOT NULL DEFAULT false,
    sort          INT NOT NULL DEFAULT 0,
    active        BOOLEAN NOT NULL DEFAULT true,
    updated_by    BIGINT REFERENCES users(id),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (code <> '' OR name <> '')
);
CREATE UNIQUE INDEX leave_types_code ON leave_types (merchant_id, code) WHERE code <> '';
CREATE INDEX leave_types_merchant ON leave_types (merchant_id, sort, id);

-- a request (sections 5, 17.1); its number counts on in the store for each
-- kind (QJ-0031, BK-0012, SQ-0004)
CREATE TABLE staff_requests (
    id              BIGSERIAL PRIMARY KEY,
    merchant_id     BIGINT NOT NULL REFERENCES merchants(id),
    branch_id       BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    kind            TEXT NOT NULL CHECK (kind IN ('leave', 'punch', 'other')),
    no              INT NOT NULL CHECK (no > 0),
    user_id         BIGINT NOT NULL REFERENCES users(id),
    status          TEXT NOT NULL DEFAULT 'pending'
                        CHECK (status IN ('pending', 'returned', 'approved', 'rejected', 'withdrawn', 'revoked')),
    -- who may approve: a manager with the permission or the owner (any), or
    -- the owner only (a manager's own request, the store's setting, or
    -- handed on to the owner)
    approver        TEXT NOT NULL DEFAULT 'any' CHECK (approver IN ('any', 'owner')),
    title           TEXT NOT NULL DEFAULT '' CHECK (length(title) <= 60),
    body            TEXT NOT NULL DEFAULT '' CHECK (length(body) <= 1000),
    -- the kind's own fields: a missed clocking's day and times, who the
    -- person asked to cover a leave
    detail          JSONB NOT NULL DEFAULT '{}',
    -- an approved leave the person asks to call off, or to come back early
    -- from (revoke_from: the first day back)
    revoke_asked_at TIMESTAMPTZ,
    revoke_from     DATE,
    revoke_note     TEXT NOT NULL DEFAULT '' CHECK (length(revoke_note) <= 200),
    -- a manager wrote it down for the person (the person phoned in sick)
    filed_by        BIGINT REFERENCES users(id),
    decided_by      BIGINT REFERENCES users(id),
    decided_at      TIMESTAMPTZ,
    submitted_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- the reminder after a day nobody decided, sent once
    reminded_at     TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (branch_id, kind, no)
);
CREATE INDEX staff_requests_box ON staff_requests (branch_id, status, submitted_at);
CREATE INDEX staff_requests_user ON staff_requests (user_id, submitted_at DESC);

-- what happened to a request, in order: never changed (section 5.2)
CREATE TABLE staff_request_steps (
    id         BIGSERIAL PRIMARY KEY,
    request_id BIGINT NOT NULL REFERENCES staff_requests(id) ON DELETE CASCADE,
    user_id    BIGINT REFERENCES users(id),
    action     TEXT NOT NULL CHECK (action IN ('submit', 'resubmit', 'filed', 'approve', 'reject', 'return', 'forward',
                   'comment', 'withdraw', 'revoke_ask', 'revoke', 'revoke_no', 'file')),
    note       TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 500),
    at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX staff_request_steps_request ON staff_request_steps (request_id, id);

-- photos with a request: a doctor's note, a screenshot (section 14); a
-- leave's are deleted request_settings.proof_days after it is decided
CREATE TABLE staff_request_files (
    id         BIGSERIAL PRIMARY KEY,
    request_id BIGINT NOT NULL REFERENCES staff_requests(id) ON DELETE CASCADE,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    user_id    BIGINT REFERENCES users(id),
    image      BYTEA,
    object     TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    purged_at  TIMESTAMPTZ
);
CREATE INDEX staff_request_files_request ON staff_request_files (request_id);

-- the time a leave takes (section 6). Days run from the store's midnight to
-- midnight; half a day is the morning (to noon) or the afternoon. amount is
-- in the kind's unit, counted when asked: with a service schedule only the
-- days the person works. Coming back early moves ends_at and keeps the old.
CREATE TABLE staff_leaves (
    id           BIGSERIAL PRIMARY KEY,
    request_id   BIGINT NOT NULL UNIQUE REFERENCES staff_requests(id) ON DELETE CASCADE,
    merchant_id  BIGINT NOT NULL REFERENCES merchants(id),
    branch_id    BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    user_id      BIGINT NOT NULL REFERENCES users(id),
    type_id      BIGINT NOT NULL REFERENCES leave_types(id),
    unit         TEXT NOT NULL CHECK (unit IN ('day', 'half', 'hour')),
    half         TEXT NOT NULL DEFAULT '' CHECK (half IN ('', 'am', 'pm')),
    first_day    DATE NOT NULL,
    last_day     DATE NOT NULL CHECK (last_day >= first_day),
    starts_at    TIMESTAMPTZ NOT NULL,
    ends_at      TIMESTAMPTZ NOT NULL CHECK (ends_at > starts_at),
    amount       NUMERIC(7,2) NOT NULL CHECK (amount >= 0),
    -- asked: waiting; approved: off; revoked / dropped: not taken
    status       TEXT NOT NULL DEFAULT 'asked' CHECK (status IN ('asked', 'approved', 'revoked', 'dropped')),
    orig_ends_at TIMESTAMPTZ,
    back_on      DATE
);
CREATE INDEX staff_leaves_user ON staff_leaves (merchant_id, user_id, starts_at) WHERE status IN ('asked', 'approved');
CREATE INDEX staff_leaves_when ON staff_leaves (merchant_id, starts_at, ends_at) WHERE status = 'approved';

-- every change to what a person has of a kind of leave (section 6.3): only
-- added to, never changed; what is left is the sum. grant_key names a grant
-- (Y2027, H2027-03-01) and the expiry made just before it, so each is made once.
CREATE TABLE leave_ledger (
    id          BIGSERIAL PRIMARY KEY,
    merchant_id BIGINT NOT NULL REFERENCES merchants(id),
    user_id     BIGINT NOT NULL REFERENCES users(id),
    type_id     BIGINT NOT NULL REFERENCES leave_types(id),
    kind        TEXT NOT NULL CHECK (kind IN ('grant', 'use', 'return', 'adjust', 'expire', 'overtime')),
    amount      NUMERIC(7,2) NOT NULL CHECK (amount <> 0),
    grant_key   TEXT NOT NULL DEFAULT '',
    request_id  BIGINT REFERENCES staff_requests(id),
    by_user     BIGINT REFERENCES users(id),
    note        TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 200),
    at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX leave_ledger_grant ON leave_ledger (merchant_id, user_id, type_id, kind, grant_key)
    WHERE kind IN ('grant', 'expire');
CREATE INDEX leave_ledger_user ON leave_ledger (merchant_id, user_id, type_id);

-- +goose StatementBegin
CREATE FUNCTION staff_request_append_only() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION '% is only added to', TG_TABLE_NAME;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd
CREATE TRIGGER leave_ledger_append_only BEFORE UPDATE ON leave_ledger
    FOR EACH ROW EXECUTE FUNCTION staff_request_append_only();
CREATE TRIGGER staff_request_steps_append_only BEFORE UPDATE ON staff_request_steps
    FOR EACH ROW EXECUTE FUNCTION staff_request_append_only();

-- +goose Down
DROP TABLE leave_ledger;
DROP TABLE staff_leaves;
DROP TABLE staff_request_files;
DROP TABLE staff_request_steps;
DROP TABLE staff_requests;
DROP TABLE leave_types;
DROP TABLE request_settings;
DROP FUNCTION staff_request_append_only();
ALTER TABLE user_branch_roles DROP COLUMN hired_on;
