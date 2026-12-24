-- +goose Up
-- 商家拼单 in the brand's groups (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ10,
-- SJ13, Q8; batch 3c): a run is sent from 福利 as a perk of kind 'run', its
-- card reads the run as it is now; the pre-order relay (CUSTOMER_GROUP_DESIGN.md
-- §10.5) is a run to each one's address now and goes. Not launched: the
-- relays there are are dropped, not moved (brian 2026-12-02).
UPDATE orders SET relay_id = NULL WHERE relay_id IS NOT NULL;
DROP INDEX orders_relay;
ALTER TABLE orders DROP COLUMN relay_id;
DELETE FROM chat_group_messages WHERE perk_id IN (SELECT id FROM group_perks WHERE kind = 'relay');
DELETE FROM group_perks WHERE kind = 'relay';
ALTER TABLE group_perks DROP CONSTRAINT group_perks_relay, DROP COLUMN service, DROP COLUMN serve_at, DROP COLUMN cap;

ALTER TABLE group_perks ADD COLUMN run_id BIGINT REFERENCES group_runs(id) ON DELETE CASCADE;
ALTER TABLE group_perks DROP CONSTRAINT group_perks_kind_check;
ALTER TABLE group_perks ADD CONSTRAINT group_perks_kind_check CHECK (kind IN ('coupon', 'rush', 'poll', 'run'));
ALTER TABLE group_perks DROP CONSTRAINT group_perks_check;
ALTER TABLE group_perks ADD CONSTRAINT group_perks_check CHECK ((kind IN ('poll', 'run')) = (batch_id IS NULL));
ALTER TABLE group_perks DROP CONSTRAINT group_perks_check1;
ALTER TABLE group_perks ADD CONSTRAINT group_perks_check1 CHECK (kind <> 'poll' OR ends_at IS NOT NULL);
ALTER TABLE group_perks ADD CONSTRAINT group_perks_run CHECK ((kind = 'run') = (run_id IS NOT NULL));
CREATE INDEX group_perks_run ON group_perks (run_id) WHERE run_id IS NOT NULL;

-- +goose Down
DELETE FROM chat_group_messages WHERE perk_id IN (SELECT id FROM group_perks WHERE kind = 'run');
DELETE FROM group_perks WHERE kind = 'run';
DROP INDEX group_perks_run;
ALTER TABLE group_perks DROP CONSTRAINT group_perks_run, DROP COLUMN run_id;
ALTER TABLE group_perks DROP CONSTRAINT group_perks_check1;
ALTER TABLE group_perks ADD CONSTRAINT group_perks_check1 CHECK (kind NOT IN ('poll', 'relay') OR ends_at IS NOT NULL);
ALTER TABLE group_perks DROP CONSTRAINT group_perks_check;
ALTER TABLE group_perks ADD CONSTRAINT group_perks_check CHECK ((kind IN ('poll', 'relay')) = (batch_id IS NULL));
ALTER TABLE group_perks DROP CONSTRAINT group_perks_kind_check;
ALTER TABLE group_perks ADD CONSTRAINT group_perks_kind_check CHECK (kind IN ('coupon', 'rush', 'poll', 'relay'));
ALTER TABLE group_perks
    ADD COLUMN service  TEXT NOT NULL DEFAULT '' CHECK (service IN ('', 'delivery', 'pickup')),
    ADD COLUMN serve_at TIMESTAMPTZ,
    ADD COLUMN cap      INT CHECK (cap BETWEEN 1 AND 999),
    ADD CONSTRAINT group_perks_relay CHECK ((kind = 'relay') = (serve_at IS NOT NULL AND service <> ''));
ALTER TABLE orders ADD COLUMN relay_id BIGINT REFERENCES group_perks(id) ON DELETE SET NULL;
CREATE INDEX orders_relay ON orders (relay_id) WHERE relay_id IS NOT NULL;
