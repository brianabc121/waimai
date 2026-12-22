-- +goose Up
-- Code review R11 (main 21f1e0c), batch 4: delivery, dispatch and the order desk.

-- B02+B03+B04-8: why a store's balances are frozen is kept with the store,
-- not only on the accounts frozen with it: an account frozen on its own
-- too, then freed on its own, is still frozen as the store's and says the
-- store's reason again (its note was emptied).
ALTER TABLE branches ADD COLUMN credit_frozen_note TEXT NOT NULL DEFAULT '';
UPDATE branches b SET credit_frozen_note = COALESCE((SELECT l.detail->>'note' FROM admin_audit_logs l
    WHERE l.action = 'wallet.freeze_store' AND l.target_type = 'branch' AND l.target_id = b.id ORDER BY l.id DESC LIMIT 1), '')
WHERE b.credit_frozen;

-- +goose Down
ALTER TABLE branches DROP COLUMN credit_frozen_note;
