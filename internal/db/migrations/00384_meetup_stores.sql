-- +goose Up
-- 活动召集, the third part: a store's meetups (docs/MEETUP_DESIGN.md §9,
-- HZ43–HZ53, HZ64–HZ66). A brand holds them as a customer does, with what
-- only a store has: its goods shown on the page, one of its coupons given
-- at check-in, a class's session whose seats are the sign-ups, the way to
-- its fans' group. Still no money in a meetup (HZ66): a seat is a service
-- order as any class's, a coupon is the store's own as it is.

ALTER TABLE meetups
    -- 报名就是约名额 (HZ50): the class's session; its seats are the sign-ups
    ADD COLUMN class_id BIGINT REFERENCES class_sessions(id) ON DELETE CASCADE,
    -- 签到送券 (HZ47): a claimable coupon of the store's, given at check-in
    ADD COLUMN coupon_batch_id BIGINT REFERENCES coupon_batches(id) ON DELETE SET NULL,
    -- 本店推荐 (HZ46): goods of the store shown on its page
    ADD COLUMN items BIGINT[] NOT NULL DEFAULT '{}',
    -- 挂拼单 (HZ53): a group order's or a store's run's link, /go/<code>
    ADD COLUMN go_code TEXT NOT NULL DEFAULT '',
    -- 报名成功页给“进店铺粉丝群” (HZ43)
    ADD COLUMN fan_group BOOLEAN NOT NULL DEFAULT false,
    ADD CONSTRAINT meetups_items CHECK (cardinality(items) <= 6),
    ADD CONSTRAINT meetups_go_code CHECK (go_code ~ '^[a-z0-9]{0,16}$'),
    ADD CONSTRAINT meetups_class CHECK ((fee_kind = 'class') = (class_id IS NOT NULL)),
    ADD CONSTRAINT meetups_store_only CHECK (host_kind = 'brand'
        OR (class_id IS NULL AND coupon_batch_id IS NULL AND cardinality(items) = 0 AND NOT fan_group));
-- one meetup a session at a time
CREATE UNIQUE INDEX meetups_one_a_class ON meetups (class_id) WHERE class_id IS NOT NULL AND status IN ('open', 'on');

ALTER TABLE meetup_people
    -- the class's seat a sign-up is (HZ51): its state is the seat's
    ADD COLUMN seat_id BIGINT REFERENCES class_seats(id) ON DELETE SET NULL,
    -- the coupon checking in gave (HZ47), once a meetup: when it was tried,
    -- and the coupon when one was given
    ADD COLUMN coupon_at TIMESTAMPTZ,
    ADD COLUMN coupon_id BIGINT REFERENCES customer_coupons(id) ON DELETE SET NULL;
CREATE INDEX meetup_people_seat ON meetup_people (seat_id) WHERE seat_id IS NOT NULL;
CREATE INDEX meetup_people_coupons ON meetup_people (customer_id, coupon_at) WHERE coupon_id IS NOT NULL;
-- checked in at the class's desk (HZ51)
ALTER TABLE meetup_people DROP CONSTRAINT meetup_people_arrived_how_check,
    ADD CONSTRAINT meetup_people_arrived_how_check CHECK (arrived_how IN ('', 'scan', 'pass', 'list', 'class'));

-- a class's sign-up is its seat (HZ51): as the seat goes, the sign-up goes,
-- whoever moved it (the guest, the store's desk, the waitlist moving up,
-- the clock closing it), and those going are counted again. A store holds
-- a class's meetup, so nobody is counted for its host.
-- +goose StatementBegin
CREATE FUNCTION meetup_seat_moved() RETURNS trigger LANGUAGE plpgsql AS $$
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
CREATE TRIGGER class_seats_meetup AFTER UPDATE OF status ON class_seats FOR EACH ROW
    WHEN (OLD.status IS DISTINCT FROM NEW.status) EXECUTE FUNCTION meetup_seat_moved();

-- 在本店办的 (HZ49): when the store last looked, for the dot on its menu
ALTER TABLE branches ADD COLUMN meetups_seen_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE branches DROP COLUMN meetups_seen_at;
DROP TRIGGER class_seats_meetup ON class_seats;
DROP FUNCTION meetup_seat_moved();
ALTER TABLE meetup_people DROP CONSTRAINT meetup_people_arrived_how_check,
    ADD CONSTRAINT meetup_people_arrived_how_check CHECK (arrived_how IN ('', 'scan', 'pass', 'list'));
DROP INDEX meetup_people_coupons;
DROP INDEX meetup_people_seat;
ALTER TABLE meetup_people DROP COLUMN coupon_id, DROP COLUMN coupon_at, DROP COLUMN seat_id;
DROP INDEX meetups_one_a_class;
ALTER TABLE meetups DROP CONSTRAINT meetups_store_only, DROP CONSTRAINT meetups_class, DROP CONSTRAINT meetups_go_code,
    DROP CONSTRAINT meetups_items, DROP COLUMN fan_group, DROP COLUMN go_code, DROP COLUMN items, DROP COLUMN coupon_batch_id,
    DROP COLUMN class_id;
