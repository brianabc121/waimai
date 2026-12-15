-- +goose Up
-- Review 5b80f72, batch 5.

-- B03-7: why a drop failed is kept on the trip. The delivery task has one
-- row per order and is reset when the order is sent out again, so a trip
-- read the reason of a later attempt, or none.
ALTER TABLE rider_trip_orders ADD COLUMN fail_reason TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE rider_trip_orders DROP COLUMN fail_reason;
