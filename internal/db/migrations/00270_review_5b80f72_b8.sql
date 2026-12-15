-- +goose Up
-- Review 5b80f72, batch 8.

-- B13-10: a place on a class's waitlist keeps the brand the guest joined it
-- at and their language, so the order made when a seat comes free is that
-- brand's and the message is in their language.
ALTER TABLE class_seats ADD COLUMN brand_id BIGINT REFERENCES brands(id) ON DELETE SET NULL;
ALTER TABLE class_seats ADD COLUMN lang TEXT NOT NULL DEFAULT '' CHECK (length(lang) <= 20);

-- B14-11: the second person of a service that takes two is on the line too,
-- so they see the work in their day, are told of it, and keep it when a
-- missed booking is taken back.
ALTER TABLE order_items ADD COLUMN staff2_id BIGINT REFERENCES service_staff(id) ON DELETE SET NULL;

-- B14-19: the note of a person's own day ("请假"), shown on the calendar.
CREATE TABLE service_staff_day_notes (
    staff_id BIGINT NOT NULL REFERENCES service_staff(id) ON DELETE CASCADE,
    day      DATE NOT NULL,
    note     TEXT NOT NULL CHECK (length(note) BETWEEN 1 AND 50),
    PRIMARY KEY (staff_id, day)
);

-- B15a-9: when the last "kept 2 more days" reminder went out: a parcel is
-- let go only 2 days after it, so a store that keeps parcels for less time
-- than before does not let go of parcels nobody was told about.
ALTER TABLE parcels ADD COLUMN expiry_reminded_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE parcels DROP COLUMN expiry_reminded_at;
DROP TABLE service_staff_day_notes;
ALTER TABLE order_items DROP COLUMN staff2_id;
ALTER TABLE class_seats DROP COLUMN lang;
ALTER TABLE class_seats DROP COLUMN brand_id;
