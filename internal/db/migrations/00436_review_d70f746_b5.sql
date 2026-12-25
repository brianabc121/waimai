-- +goose Up
-- Code review R12 (main d70f746), the fifth part: 活动召集.

ALTER TABLE meetups
    -- the fewest its host asked for, when "就这些人，去！" lowered min_people to
    -- those going (HZ21): the next week of a series, or one held again, asks
    -- for this (B47a-27)
    ADD COLUMN min_own INT CHECK (min_own IS NULL OR min_own >= 3);
-- its deadline came while the platform had not looked at it: said so to
-- those going too, not "nobody signed up" (B47a-15)
ALTER TABLE meetups DROP CONSTRAINT meetups_end_why_check,
    ADD CONSTRAINT meetups_end_why_check CHECK (end_why IN ('', 'host', 'few', 'nobody', 'review', 'platform'));

ALTER TABLE meetup_people
    -- signed up when the host is asked of them, whatever the meetup asks of
    -- others (missed many, or many sign-ups in an hour: HZ36, HZ63): so too
    -- when a place comes free (B47a-20)
    ADD COLUMN must_ask BOOLEAN NOT NULL DEFAULT false,
    -- a class's seat moved the sign-up: its group follows (B47b-2)
    ADD COLUMN group_due BOOLEAN NOT NULL DEFAULT false;
CREATE INDEX meetup_people_group_due ON meetup_people (meetup_id) WHERE group_due;

-- as migration 00384 wrote it, marking the sign-up group_due
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION meetup_seat_moved() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE meetup_people SET status = CASE NEW.status WHEN 'waitlist' THEN 'wait' WHEN 'wait_expired' THEN 'missed'
            WHEN 'cancelled' THEN 'left' WHEN 'late_cancel' THEN 'left' ELSE 'going' END,
        late_leave = (NEW.status = 'late_cancel'), group_due = true, updated_at = now()
    WHERE seat_id = NEW.id AND status IN ('going', 'wait');
    IF FOUND THEN
        UPDATE meetups m SET going = coalesce((SELECT sum(1 + x.plus) FROM meetup_people x WHERE x.meetup_id = m.id AND x.status = 'going'), 0),
            updated_at = now()
        WHERE m.id IN (SELECT meetup_id FROM meetup_people WHERE seat_id = NEW.id);
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION meetup_seat_moved() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE meetup_people SET status = CASE NEW.status WHEN 'waitlist' THEN 'wait' WHEN 'wait_expired' THEN 'missed'
            WHEN 'cancelled' THEN 'left' WHEN 'late_cancel' THEN 'left' ELSE 'going' END,
        late_leave = (NEW.status = 'late_cancel'), updated_at = now()
    WHERE seat_id = NEW.id AND status IN ('going', 'wait');
    IF FOUND THEN
        UPDATE meetups m SET going = coalesce((SELECT sum(1 + x.plus) FROM meetup_people x WHERE x.meetup_id = m.id AND x.status = 'going'), 0),
            updated_at = now()
        WHERE m.id IN (SELECT meetup_id FROM meetup_people WHERE seat_id = NEW.id);
    END IF;
    RETURN NULL;
END $$;
-- +goose StatementEnd
DROP INDEX meetup_people_group_due;
ALTER TABLE meetup_people DROP COLUMN group_due, DROP COLUMN must_ask;
UPDATE meetups SET end_why='nobody' WHERE end_why='review';
ALTER TABLE meetups DROP CONSTRAINT meetups_end_why_check,
    ADD CONSTRAINT meetups_end_why_check CHECK (end_why IN ('', 'host', 'few', 'nobody', 'platform')),
    DROP COLUMN min_own;
