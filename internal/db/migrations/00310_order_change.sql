-- +goose Up
-- Change for each order, batch 1 of docs/RIDER_FINISH_DESIGN.md (Q1, rules
-- PS8 and PS9): the store gives the rider the change of each order paid in
-- cash at the door when it is given to them, instead of one float a shift
-- (brian 2026-12-19, "全部按推荐落实"). A float is still the drawer's cash
-- lent to a rider (out the moment given, back the moment handed in, LQ8),
-- now always for one order. The project is not live: the floats of a shift
-- go, with the store's float settings and the country's suggested float.
DELETE FROM rider_floats;
ALTER TABLE rider_floats ADD COLUMN order_id BIGINT NOT NULL REFERENCES orders(id);
-- a rider holds the change of an order once
CREATE UNIQUE INDEX rider_floats_order_out ON rider_floats (order_id, rider_id) WHERE status = 'out';
CREATE INDEX rider_floats_order ON rider_floats (order_id);

ALTER TABLE branches DROP COLUMN rider_float_return, DROP COLUMN rider_float_mix, DROP COLUMN rider_float_default;
ALTER TABLE cash_rules DROP COLUMN float_suggest;

-- +goose Down
ALTER TABLE cash_rules ADD COLUMN float_suggest BIGINT NOT NULL DEFAULT 0 CHECK (float_suggest >= 0);
ALTER TABLE branches
    ADD COLUMN rider_float_default BIGINT CHECK (rider_float_default >= 0),
    ADD COLUMN rider_float_mix JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(rider_float_mix) = 'array'),
    ADD COLUMN rider_float_return TEXT NOT NULL DEFAULT 'shift' CHECK (rider_float_return IN ('shift', 'trip'));
DROP INDEX rider_floats_order;
DROP INDEX rider_floats_order_out;
ALTER TABLE rider_floats DROP COLUMN order_id;
