-- +goose Up
-- Work shifts (docs/SHIFT_DESIGN.md): the owner cuts the store's day into
-- named stretches (morning, evening, night ...). Orders, takings and
-- attendance are then told apart by shift. Off unless the owner turns it on.
--
-- Not to be confused with staff_shifts, which is attendance: one person's
-- stretch from clocking on to clocking off.

ALTER TABLE branches ADD COLUMN work_shifts_on BOOLEAN NOT NULL DEFAULT false;

-- Every save is a new version that is in force from a shift day on; older
-- versions stay, so that the past keeps the shifts it had. A version with
-- enabled = false switches shifts off from that day.
-- A shift day starts day_start_min minutes after local midnight and lasts
-- until the same time the next day.
CREATE TABLE work_shift_plans (
    id            BIGSERIAL PRIMARY KEY,
    branch_id     BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    effective_day DATE NOT NULL,
    day_start_min INT NOT NULL CHECK (day_start_min BETWEEN 0 AND 1439),
    enabled       BOOLEAN NOT NULL DEFAULT true,
    created_by    BIGINT REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (branch_id, effective_day)
);

-- The shifts of a version: from start_off to end_off, in minutes after the
-- start of the shift day. They do not overlap; minutes no shift covers are
-- "outside the shifts".
CREATE TABLE work_shift_defs (
    id        BIGSERIAL PRIMARY KEY,
    plan_id   BIGINT NOT NULL REFERENCES work_shift_plans(id) ON DELETE CASCADE,
    seq       INT NOT NULL,
    name      TEXT NOT NULL,
    color     TEXT NOT NULL DEFAULT '',
    start_off INT NOT NULL CHECK (start_off BETWEEN 0 AND 1439),
    end_off   INT NOT NULL CHECK (end_off BETWEEN 1 AND 1440),
    CHECK (end_off > start_off),
    UNIQUE (plan_id, seq)
);

-- work_shift_at says which shift day and shift a moment belongs to. Every
-- place that sorts something into shifts asks this one function.
--   shift_day NULL:               shifts were not on at that time
--   shift_day set, def_id NULL:   outside the shifts
-- A version is in force from the start of its first shift day. Where the next
-- version starts its day later than this one, the minutes in between belong
-- to the next version's first day, outside the shifts.
-- +goose StatementBegin
CREATE FUNCTION work_shift_at(p_branch BIGINT, p_ts TIMESTAMPTZ, OUT shift_day DATE, OUT def_id BIGINT)
LANGUAGE plpgsql STABLE AS $$
DECLARE
    lt  TIMESTAMP;
    p   work_shift_plans%ROWTYPE;
    nx  work_shift_plans%ROWTYPE;
    off INT;
BEGIN
    SELECT p_ts AT TIME ZONE b.timezone INTO lt FROM branches b WHERE b.id = p_branch;
    IF lt IS NULL THEN
        RETURN;
    END IF;
    SELECT * INTO p FROM work_shift_plans w
        WHERE w.branch_id = p_branch AND w.effective_day + make_interval(mins => w.day_start_min) <= lt
        ORDER BY w.effective_day DESC LIMIT 1;
    IF NOT FOUND OR NOT p.enabled THEN
        RETURN;
    END IF;
    shift_day := (lt - make_interval(mins => p.day_start_min))::date;
    SELECT * INTO nx FROM work_shift_plans w
        WHERE w.branch_id = p_branch AND w.effective_day > p.effective_day
        ORDER BY w.effective_day LIMIT 1;
    IF FOUND AND shift_day >= nx.effective_day THEN
        IF nx.enabled THEN
            shift_day := nx.effective_day;
        ELSE
            shift_day := NULL;
        END IF;
        RETURN;
    END IF;
    off := floor(extract(epoch FROM lt - (shift_day + make_interval(mins => p.day_start_min))) / 60);
    SELECT d.id INTO def_id FROM work_shift_defs d
        WHERE d.plan_id = p.id AND d.start_off <= off AND off < d.end_off;
END $$;
-- +goose StatementEnd

-- An order keeps the shift it was placed in.
ALTER TABLE orders
    ADD COLUMN shift_day    DATE,
    ADD COLUMN shift_def_id BIGINT REFERENCES work_shift_defs(id) ON DELETE SET NULL;
CREATE INDEX orders_shift ON orders (branch_id, shift_day) WHERE shift_day IS NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION orders_work_shift() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    SELECT s.shift_day, s.def_id INTO NEW.shift_day, NEW.shift_def_id
        FROM work_shift_at(NEW.branch_id, COALESCE(NEW.created_at, now())) s;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER orders_work_shift BEFORE INSERT OR UPDATE OF created_at ON orders
    FOR EACH ROW EXECUTE FUNCTION orders_work_shift();

-- +goose Down
DROP TRIGGER orders_work_shift ON orders;
DROP FUNCTION orders_work_shift();
ALTER TABLE orders DROP COLUMN shift_def_id, DROP COLUMN shift_day;
DROP FUNCTION work_shift_at(BIGINT, TIMESTAMPTZ);
DROP TABLE work_shift_defs;
DROP TABLE work_shift_plans;
ALTER TABLE branches DROP COLUMN work_shifts_on;
