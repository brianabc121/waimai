-- +goose NO TRANSACTION
-- +goose Up
-- 00453 wrote every order anew. Until the table is vacuumed, counting a
-- store's orders by an index reads the orders themselves, and is priced so:
-- the platform's lists of stores were compiled for a second at each opening
-- (docs/PERFORMANCE_DESIGN.md P18). Autovacuum does not see that it is due.
VACUUM (ANALYZE) orders;

-- +goose Down
SELECT 1;
