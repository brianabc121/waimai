-- +goose Up
-- The dispatch desk (docs/DISPATCH_DESIGN.md): how many orders a trip may
-- have before the desk warns (§7.1, Q6), and the permission to use it (Q1).
ALTER TABLE branches ADD COLUMN trip_max_orders INT NOT NULL DEFAULT 3
    CHECK (trip_max_orders BETWEEN 1 AND 20);

-- delivery.dispatch: managers and order takers have it by default, so a
-- store whose owner saved its roles before it existed gives it to those who
-- handle orders now.
UPDATE branch_role_perms SET perms = array_append(perms, 'delivery.dispatch')
WHERE role IN ('manager', 'cashier') AND NOT 'delivery.dispatch' = ANY (perms) AND 'order.handle' = ANY (perms);
UPDATE hq_role_perms SET perms = array_append(perms, 'delivery.dispatch')
WHERE role IN ('manager', 'cashier') AND NOT 'delivery.dispatch' = ANY (perms) AND 'order.handle' = ANY (perms);

-- +goose Down
UPDATE hq_role_perms SET perms = array_remove(perms, 'delivery.dispatch');
UPDATE branch_role_perms SET perms = array_remove(perms, 'delivery.dispatch');
ALTER TABLE branches DROP COLUMN trip_max_orders;
