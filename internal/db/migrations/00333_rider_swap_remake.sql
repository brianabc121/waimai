-- +goose Up
-- 配送途中换骑手, batch 2 of docs/RIDER_SWAP_DESIGN.md (§4.9, rule JJ6):
-- an order whose food was spoiled on the way is made again at the store
-- (remake). The portion the rider who broke down carries is wasted, on a
-- waste (报损单) of the built-in reason 换骑手重做 (swap_remake), a store's
-- reason; the order's money does not change. remake_old: what the rider
-- does with that portion, brought back to the store (bring) or thrown away
-- there (toss); wasted either way.
ALTER TABLE rider_swaps ADD COLUMN remake_old TEXT NOT NULL DEFAULT ''
    CHECK (remake_old IN ('', 'bring', 'toss'));
ALTER TABLE rider_swaps ADD CONSTRAINT rider_swaps_remake_old CHECK ((mode = 'remake') = (remake_old <> ''));

ALTER TABLE waste_reasons DROP CONSTRAINT waste_reasons_code_check;
ALTER TABLE waste_reasons ADD CONSTRAINT waste_reasons_code_check CHECK (code IN ('expired', 'spoiled', 'botched', 'spilled',
    'staff_meal', 'tasting', 'use', 'other', 'failed_delivery', 'swap_remake'));
-- the merchants whose reasons were seeded already; the others get it with them
INSERT INTO waste_reasons (merchant_id, code, photo, wasted, sort)
    SELECT DISTINCT merchant_id, 'swap_remake', false, true, 10 FROM waste_reasons
    ON CONFLICT (merchant_id, code) DO NOTHING;

-- the change of rider a waste of 换骑手重做 was written for (one waste a
-- remake)
ALTER TABLE stock_docs ADD COLUMN swap_id BIGINT REFERENCES rider_swaps(id);
ALTER TABLE stock_docs ADD CONSTRAINT stock_docs_swap CHECK (swap_id IS NULL OR (kind = 'waste' AND fail_order_id IS NULL));
CREATE UNIQUE INDEX stock_docs_swap ON stock_docs (swap_id) WHERE swap_id IS NOT NULL;

-- order.rider_swapped (§7, Q14): an order changed hands on the road (taken
-- over), or was brought back or made again because its rider broke down;
-- previous names the rider who had it, the new one (none yet when brought
-- back or made again: whoever is sent next is an order.status_changed) and
-- when
-- +goose StatementBegin
CREATE FUNCTION open_swap_events() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NEW.status = 'done' AND (TG_OP = 'INSERT' OR OLD.status IS DISTINCT FROM 'done') THEN
        PERFORM open_event(NEW.branch_id, 'order.rider_swapped', 'order', NEW.order_id,
            jsonb_build_object('mode', NEW.mode,
                'from_rider_id', NEW.from_rider_id::text,
                'from_rider_name', (SELECT display_name FROM users WHERE id = NEW.from_rider_id),
                'to_rider_id', NEW.to_rider_id::text,
                'to_rider_name', (SELECT display_name FROM users WHERE id = NEW.to_rider_id),
                'at', COALESCE(NEW.taken_at, NEW.ended_at)));
    END IF;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER open_swap_events AFTER INSERT OR UPDATE OF status ON rider_swaps FOR EACH ROW EXECUTE FUNCTION open_swap_events();

-- +goose Down
DROP TRIGGER open_swap_events ON rider_swaps;
DROP FUNCTION open_swap_events();
DELETE FROM open_events WHERE type = 'order.rider_swapped';
DROP INDEX stock_docs_swap;
ALTER TABLE stock_docs DROP CONSTRAINT stock_docs_swap, DROP COLUMN swap_id;
UPDATE waste_reasons SET code = NULL, name = '换骑手重做' WHERE code = 'swap_remake';
ALTER TABLE waste_reasons DROP CONSTRAINT waste_reasons_code_check;
ALTER TABLE waste_reasons ADD CONSTRAINT waste_reasons_code_check CHECK (code IN ('expired', 'spoiled', 'botched', 'spilled',
    'staff_meal', 'tasting', 'use', 'other', 'failed_delivery'));
ALTER TABLE rider_swaps DROP CONSTRAINT rider_swaps_remake_old, DROP COLUMN remake_old;
