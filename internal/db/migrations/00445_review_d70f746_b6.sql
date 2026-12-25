-- +goose Up
-- Code review R12 (main d70f746), the sixth part: 用户等级, 群聊, 私聊, 广场.

-- taken down with its writer's 清理 while its video was on the way: nobody
-- saw it, and it costs them no 成长值 (B46-20)
-- (and a store's post taken down while it waited takes none of the day's room
-- of its groups, B38…-8)
ALTER TABLE posts ADD COLUMN never_out BOOLEAN NOT NULL DEFAULT false;
UPDATE posts SET never_out = true WHERE author = 'brand' AND status IN ('deleted', 'removed') AND gone_at < publish_at;

-- a reminder in the chat as the store asked for it, apart from whether the
-- day the post goes out has one left (B38…-7)
ALTER TABLE post_groups ADD COLUMN want_ping BOOLEAN NOT NULL DEFAULT false;
UPDATE post_groups SET want_ping = ping;

-- a number kept stopped: the rules it was stopped by, for the record of the
-- account that signs up with it next (B24-12)
ALTER TABLE phone_stops ADD COLUMN market_rule INT NOT NULL DEFAULT 0, ADD COLUMN hire_rule INT NOT NULL DEFAULT 0;

-- down with a level the rules no longer have (B46-15)
ALTER TABLE level_changes DROP CONSTRAINT level_changes_reason_check,
    ADD CONSTRAINT level_changes_reason_check CHECK (reason IN ('up', 'review', 'spam', 'top', 'rules'));

-- a refund, a review: the order's customer, and for a group order everyone
-- who put something in the cart (B46-7)
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION order_level_mark() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE oid BIGINT;
BEGIN
    IF TG_OP = 'DELETE' THEN oid := OLD.order_id; ELSE oid := NEW.order_id; END IF;
    PERFORM level_mark((SELECT customer_id FROM orders WHERE id = oid));
    IF TG_TABLE_NAME = 'order_refunds' THEN
        INSERT INTO level_dirty (customer_id)
            SELECT p.customer_id FROM orders o JOIN group_cart_payers p ON p.cart_id = o.group_cart_id WHERE o.id = oid
            ORDER BY p.customer_id ON CONFLICT DO NOTHING;
    END IF;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION order_level_mark() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE oid BIGINT;
BEGIN
    IF TG_OP = 'DELETE' THEN oid := OLD.order_id; ELSE oid := NEW.order_id; END IF;
    PERFORM level_mark((SELECT customer_id FROM orders WHERE id = oid));
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
UPDATE level_changes SET reason = 'review' WHERE reason = 'rules';
ALTER TABLE level_changes DROP CONSTRAINT level_changes_reason_check,
    ADD CONSTRAINT level_changes_reason_check CHECK (reason IN ('up', 'review', 'spam', 'top'));
ALTER TABLE post_groups DROP COLUMN want_ping;
ALTER TABLE phone_stops DROP COLUMN hire_rule, DROP COLUMN market_rule;
ALTER TABLE posts DROP COLUMN never_out;
