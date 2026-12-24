-- +goose Up
-- Fixes of the review of main d70f746, batch 1 (docs/reviews/R12-d70f746.md §7.1).

-- B35-2: a customer staff made (change kept, a top-up, a pack) never signed
-- in yet, so the first time they do they are new, and the new customers'
-- platform coupon is theirs (docs/COUPON_DESIGN.md §13.2). Null: never.
ALTER TABLE customers ALTER COLUMN last_login_at DROP DEFAULT, ALTER COLUMN last_login_at DROP NOT NULL;

-- B42-6: a group order that was placed stays when the daily clean-up takes
-- its message away with the group's old words: the order, who added what,
-- what each one owes and who paid (docs/USER_GROUP_DESIGN.md §12). One not
-- placed goes with its message still (groupCleanup).
ALTER TABLE group_carts DROP CONSTRAINT group_carts_msg_id_fkey, DROP CONSTRAINT group_carts_in_group;
ALTER TABLE group_carts
    ADD CONSTRAINT group_carts_msg_id_fkey FOREIGN KEY (msg_id) REFERENCES chat_group_messages(id) ON DELETE SET NULL,
    ADD CONSTRAINT group_carts_in_group CHECK (msg_id IS NULL OR group_id IS NOT NULL);

-- +goose Down
UPDATE orders SET group_cart_id = NULL WHERE group_cart_id IN (SELECT id FROM group_carts WHERE group_id IS NOT NULL AND msg_id IS NULL);
DELETE FROM group_carts WHERE group_id IS NOT NULL AND msg_id IS NULL;
ALTER TABLE group_carts DROP CONSTRAINT group_carts_msg_id_fkey, DROP CONSTRAINT group_carts_in_group;
ALTER TABLE group_carts
    ADD CONSTRAINT group_carts_msg_id_fkey FOREIGN KEY (msg_id) REFERENCES chat_group_messages(id) ON DELETE CASCADE,
    ADD CONSTRAINT group_carts_in_group CHECK ((group_id IS NULL) = (msg_id IS NULL));
UPDATE customers SET last_login_at = created_at WHERE last_login_at IS NULL;
ALTER TABLE customers ALTER COLUMN last_login_at SET DEFAULT now(), ALTER COLUMN last_login_at SET NOT NULL;
