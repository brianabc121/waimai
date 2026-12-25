-- +goose Up
-- Fixes of the review of main d70f746, batch 1 (docs/reviews/R12-d70f746.md §7.1).

-- B35+B41-2: a customer staff made (change kept, a top-up, a pack) never signed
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

-- M3-5 (docs/PLATFORM_FEE_DESIGN.md §4.4, FW2; brian 2026-12-25): when a
-- merchant's rate for a while runs out, its own from before counts again,
-- and only without one the country's or the platform's. A row without a rate
-- (the wider one counts again) still ends the ones before it.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION fee_rate_at(p_merchant BIGINT, p_country TEXT, p_kind TEXT, p_source TEXT, p_at TIMESTAMPTZ)
    RETURNS SETOF fee_rates LANGUAGE sql STABLE AS $$
    SELECT r.* FROM (VALUES (1, 'merchant'), (2, 'country'), (3, 'default')) s(n, scope)
    CROSS JOIN LATERAL (SELECT f.* FROM fee_rates f
        WHERE f.scope = s.scope AND f.kind = p_kind AND f.source = p_source AND f.cancelled_at IS NULL AND f.starts_at <= p_at
            AND (f.ends_at IS NULL OR f.ends_at > p_at)
            AND CASE s.scope WHEN 'merchant' THEN f.merchant_id = p_merchant WHEN 'country' THEN f.country = upper(p_country)
                ELSE true END
        ORDER BY f.starts_at DESC, f.id DESC LIMIT 1) r
    WHERE r.rate_bp IS NOT NULL
    ORDER BY s.n LIMIT 1
$$;
-- +goose StatementEnd

-- B44-8: a rate to come that a lower one saved later puts below it becomes a
-- higher one from its first day, told to the stores (fee_rates.raise). What
-- the rate is stays as it was set.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION fee_rates_keep() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'a platform fee rate is never deleted';
    END IF;
    IF (to_jsonb(NEW) - 'cancelled_at' - 'cancelled_by' - 'raise') <> (to_jsonb(OLD) - 'cancelled_at' - 'cancelled_by' - 'raise')
        OR (OLD.raise AND NOT NEW.raise) OR OLD.cancelled_at IS NOT NULL OR OLD.starts_at <= now() THEN
        RAISE EXCEPTION 'a platform fee rate is only called off before it begins';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION fee_rates_keep() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'a platform fee rate is never deleted';
    END IF;
    IF (to_jsonb(NEW) - 'cancelled_at' - 'cancelled_by') <> (to_jsonb(OLD) - 'cancelled_at' - 'cancelled_by')
        OR OLD.cancelled_at IS NOT NULL OR OLD.starts_at <= now() THEN
        RAISE EXCEPTION 'a platform fee rate is only called off before it begins';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
UPDATE orders SET group_cart_id = NULL WHERE group_cart_id IN (SELECT id FROM group_carts WHERE group_id IS NOT NULL AND msg_id IS NULL);
DELETE FROM group_carts WHERE group_id IS NOT NULL AND msg_id IS NULL;
ALTER TABLE group_carts DROP CONSTRAINT group_carts_msg_id_fkey, DROP CONSTRAINT group_carts_in_group;
ALTER TABLE group_carts
    ADD CONSTRAINT group_carts_msg_id_fkey FOREIGN KEY (msg_id) REFERENCES chat_group_messages(id) ON DELETE CASCADE,
    ADD CONSTRAINT group_carts_in_group CHECK ((group_id IS NULL) = (msg_id IS NULL));
UPDATE customers SET last_login_at = created_at WHERE last_login_at IS NULL;
ALTER TABLE customers ALTER COLUMN last_login_at SET DEFAULT now(), ALTER COLUMN last_login_at SET NOT NULL;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION fee_rate_at(p_merchant BIGINT, p_country TEXT, p_kind TEXT, p_source TEXT, p_at TIMESTAMPTZ)
    RETURNS SETOF fee_rates LANGUAGE sql STABLE AS $$
    SELECT r.* FROM (VALUES (1, 'merchant'), (2, 'country'), (3, 'default')) s(n, scope)
    CROSS JOIN LATERAL (SELECT f.* FROM fee_rates f
        WHERE f.scope = s.scope AND f.kind = p_kind AND f.source = p_source AND f.cancelled_at IS NULL AND f.starts_at <= p_at
            AND CASE s.scope WHEN 'merchant' THEN f.merchant_id = p_merchant WHEN 'country' THEN f.country = upper(p_country)
                ELSE true END
        ORDER BY f.starts_at DESC, f.id DESC LIMIT 1) r
    WHERE r.rate_bp IS NOT NULL AND (r.ends_at IS NULL OR r.ends_at > p_at)
    ORDER BY s.n LIMIT 1
$$;
-- +goose StatementEnd
