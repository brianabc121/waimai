-- +goose Up

-- Code review R12 (main d70f746), batch 4: group orders, delivery, the
-- staff's order pages and the open API (docs/reviews/R12-d70f746.md §7.4).

-- a pushed line's choices and note as the platform gave them (PushLine.asked):
-- what a later change of the order is told apart by (B34-4, B34-11)
ALTER TABLE platform_push_lines ADD COLUMN asked TEXT NOT NULL DEFAULT '';

-- group orders (B42). next_pos: the number the next one of it gets, never one
-- somebody had (B42-1). apart: started on a store's page, its message gone
-- from its group: it goes on by its link and takes no place of the group's
-- (B42-5).
ALTER TABLE group_carts
    ADD COLUMN next_pos INT NOT NULL DEFAULT 1,
    ADD COLUMN apart BOOLEAN NOT NULL DEFAULT false;
UPDATE group_carts c SET next_pos = (SELECT coalesce(max(pos), 0) + 1 FROM group_cart_payers p WHERE p.cart_id = c.id);
DROP INDEX group_carts_one_open;
CREATE UNIQUE INDEX group_carts_one_open ON group_carts (group_id) WHERE status = 'open' AND NOT apart;

-- +goose Down

UPDATE group_carts SET status = 'cancelled', ended_at = now() WHERE status = 'open' AND apart;
DROP INDEX group_carts_one_open;
CREATE UNIQUE INDEX group_carts_one_open ON group_carts (group_id) WHERE status = 'open';
ALTER TABLE group_carts DROP COLUMN apart, DROP COLUMN next_pos;

ALTER TABLE platform_push_lines DROP COLUMN asked;
