-- +goose Up
-- The merchant's desk on a busy store (docs/MERCHANT_PERF_DESIGN.md SD2):
-- only the rows still wanted, so the indexes stay small as the year goes by.

-- cash a rider still holds: the rider queue, the dispatch desk, the cash page
CREATE INDEX cash_collections_pending ON cash_collections (branch_id, rider_id) WHERE reconcile_status = 'pending';
-- when a rider last came back
CREATE INDEX rider_trips_ended ON rider_trips (rider_id, ended_at) WHERE status = 'done';
-- what a customer ordered from one store: the numbers of a customer group
CREATE INDEX orders_customer_branch ON orders (customer_id, branch_id, created_at) WHERE customer_id IS NOT NULL;

-- +goose Down
DROP INDEX orders_customer_branch;
DROP INDEX rider_trips_ended;
DROP INDEX cash_collections_pending;
