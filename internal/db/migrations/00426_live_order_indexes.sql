-- +goose Up
-- The screens a store keeps open all day read what is going on now, a few
-- dozen orders among all the store ever had (docs/PERFORMANCE_DESIGN.md P6).
-- These indexes hold only those, or lead straight to the day asked for.

-- orders being worked on (app.liveOrder has the same words)
CREATE INDEX orders_live ON orders (branch_id, created_at)
    WHERE acceptance_status = 'pending'
        OR (acceptance_status = 'accepted' AND fulfillment_status NOT IN ('delivered', 'picked_up'));
-- orders just cancelled, which the kitchen still shows for ten minutes
CREATE INDEX orders_cancelled ON orders (branch_id, closed_at) WHERE acceptance_status = 'cancelled';
-- what was delivered today
CREATE INDEX orders_completed ON orders (branch_id, completed_at) WHERE completed_at IS NOT NULL;
-- items still to be made, by station
CREATE INDEX order_items_live ON order_items (branch_id, station_id) WHERE prep_status IN ('pending', 'preparing');
-- what was made on a day: the index of what somebody marked made held only
-- part of it
DROP INDEX order_items_ready_idx;
CREATE INDEX order_items_ready_idx ON order_items (branch_id, ready_at) WHERE ready_at IS NOT NULL;

-- +goose Down
DROP INDEX order_items_ready_idx;
CREATE INDEX order_items_ready_idx ON order_items (branch_id, ready_at) WHERE ready_by IS NOT NULL;
DROP INDEX order_items_live;
DROP INDEX orders_completed;
DROP INDEX orders_cancelled;
DROP INDEX orders_live;
