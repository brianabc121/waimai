-- 订单分“商品订单 / 服务订单” (docs/ORDER_KIND_DESIGN.md, 第零批): every
-- order is of a kind that never changes; promotions get a third set, the
-- service offers; coupons say which orders they are for; a store can sell
-- services. Nothing is moved: every order so far is a goods order, every
-- coupon one for goods orders (the project is not live, §13).

-- +goose Up

-- K1: goods or service, fixed when the order is made.
ALTER TABLE orders ADD COLUMN kind TEXT NOT NULL DEFAULT 'goods' CHECK (kind IN ('goods', 'service'));
CREATE INDEX orders_kind_branch ON orders (branch_id, kind, created_at);

-- +goose StatementBegin
CREATE FUNCTION orders_kind_fixed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.kind <> OLD.kind THEN
        RAISE EXCEPTION 'an order''s kind never changes (order %)', OLD.id USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER orders_kind_fixed BEFORE UPDATE OF kind ON orders FOR EACH ROW EXECUTE FUNCTION orders_kind_fixed();

-- K2: service offers, only for service orders. They know the customer, so a
-- limit per customer holds; there is no delivery fee to take off.
ALTER TABLE promotions DROP CONSTRAINT promotions_scope_check,
    ADD CONSTRAINT promotions_scope_check CHECK (scope IN ('delivery', 'dine_in', 'service'));
ALTER TABLE promotions DROP CONSTRAINT promotions_dine_kind,
    ADD CONSTRAINT promotions_dine_kind CHECK (scope = 'delivery'
        OR (kind <> 'free_delivery' AND (scope = 'service' OR per_phone_limit IS NULL)));

-- K3: which orders a coupon is for. A coupon a customer holds keeps what its
-- batch said when it was given. The repurchase gift is for goods orders only.
ALTER TABLE coupon_batches ADD COLUMN order_kinds TEXT[] NOT NULL DEFAULT '{goods}'
    CHECK (cardinality(order_kinds) > 0 AND order_kinds <@ ARRAY['goods', 'service']);
ALTER TABLE coupon_batches ADD CONSTRAINT coupon_batches_repurchase_goods
    CHECK (source <> 'repurchase' OR order_kinds = '{goods}');
ALTER TABLE customer_coupons ADD COLUMN order_kinds TEXT[] NOT NULL DEFAULT '{goods}';

-- +goose StatementBegin
CREATE FUNCTION customer_coupons_kinds() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    SELECT b.order_kinds INTO NEW.order_kinds FROM coupon_batches b WHERE b.id = NEW.batch_id;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER customer_coupons_kinds BEFORE INSERT ON customer_coupons FOR EACH ROW EXECUTE FUNCTION customer_coupons_kinds();

-- §9: a store sells goods (delivery, pickup, dine-in), services at the store
-- (visit), or both; a merchant that only hires sells neither.
ALTER TABLE branches DROP CONSTRAINT branches_service_modes_check,
    ADD CONSTRAINT branches_service_modes_check CHECK (service_modes <@ ARRAY['delivery', 'pickup', 'dine_in', 'visit', 'hire']
        AND (NOT 'hire' = ANY (service_modes) OR service_modes = ARRAY['hire']));

-- +goose Down
ALTER TABLE branches DROP CONSTRAINT branches_service_modes_check;
UPDATE branches SET service_modes = array_remove(service_modes, 'visit');
ALTER TABLE branches ADD CONSTRAINT branches_service_modes_check CHECK (service_modes <@ ARRAY['delivery', 'pickup', 'dine_in', 'hire']
    AND (NOT 'hire' = ANY (service_modes) OR service_modes = ARRAY['hire']));
DROP TRIGGER customer_coupons_kinds ON customer_coupons;
DROP FUNCTION customer_coupons_kinds();
ALTER TABLE customer_coupons DROP COLUMN order_kinds;
ALTER TABLE coupon_batches DROP CONSTRAINT coupon_batches_repurchase_goods;
ALTER TABLE coupon_batches DROP COLUMN order_kinds;
ALTER TABLE promotions DROP CONSTRAINT promotions_dine_kind;
DELETE FROM promotion_items WHERE promotion_id IN (SELECT id FROM promotions WHERE scope = 'service');
DELETE FROM promotion_redemptions WHERE promotion_id IN (SELECT id FROM promotions WHERE scope = 'service');
UPDATE orders SET promotion_id = NULL WHERE promotion_id IN (SELECT id FROM promotions WHERE scope = 'service');
DELETE FROM promotions WHERE scope = 'service';
ALTER TABLE promotions ADD CONSTRAINT promotions_dine_kind
    CHECK (scope = 'delivery' OR (kind <> 'free_delivery' AND per_phone_limit IS NULL));
ALTER TABLE promotions DROP CONSTRAINT promotions_scope_check,
    ADD CONSTRAINT promotions_scope_check CHECK (scope IN ('delivery', 'dine_in'));
DROP TRIGGER orders_kind_fixed ON orders;
DROP FUNCTION orders_kind_fixed();
DROP INDEX orders_kind_branch;
ALTER TABLE orders DROP COLUMN kind;
