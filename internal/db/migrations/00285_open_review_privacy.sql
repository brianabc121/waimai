-- +goose Up
-- Review a8647ba of the open API, second batch: permissions and privacy
-- (docs/OPEN_API_DESIGN.md §14.1 “审查 a8647ba 第 2 批”).

-- C2-4, B-8: reading a customer's full phone through a top-up or the
-- balances leaves a trace too, under the customer.
ALTER TABLE api_pii_reads DROP CONSTRAINT api_pii_reads_kind_check;
ALTER TABLE api_pii_reads ADD CONSTRAINT api_pii_reads_kind_check CHECK (kind IN ('order', 'member', 'customer'));

-- A-7: a key, or an owner's webhook address, set to “every store” reaches
-- the stores the person who set it owns (now and later), not the stores
-- someone else owns. scope_by is who last set what it reaches (a key's
-- new value made by another owner does not change it).
ALTER TABLE api_keys ADD COLUMN scope_by BIGINT REFERENCES users(id);
UPDATE api_keys SET scope_by = COALESCE(updated_by, created_by);
ALTER TABLE api_keys ALTER COLUMN scope_by SET NOT NULL;
ALTER TABLE webhook_endpoints ADD COLUMN scope_by BIGINT REFERENCES users(id);
UPDATE webhook_endpoints SET scope_by = created_by;
ALTER TABLE webhook_endpoints ALTER COLUMN scope_by SET NOT NULL;
-- made without saying: whoever made it
-- +goose StatementBegin
CREATE FUNCTION open_scope_by_default() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.scope_by IS NULL THEN
        NEW.scope_by := NEW.created_by;
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER api_keys_scope_by BEFORE INSERT ON api_keys FOR EACH ROW EXECUTE FUNCTION open_scope_by_default();
CREATE TRIGGER webhook_endpoints_scope_by BEFORE INSERT ON webhook_endpoints FOR EACH ROW EXECUTE FUNCTION open_scope_by_default();

-- +goose StatementBegin
CREATE FUNCTION open_owner_of(p_user BIGINT, p_branch BIGINT) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM user_branch_roles r WHERE r.user_id = p_user AND r.branch_id = p_branch AND r.role = 'owner')
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION open_owned_stores(p_user BIGINT, p_merchant BIGINT) RETURNS BIGINT[] LANGUAGE sql STABLE AS $$
    SELECT COALESCE(array_agg(b.id ORDER BY b.id), '{}') FROM branches b
    WHERE b.merchant_id = p_merchant AND b.deleted_at IS NULL AND open_owner_of(p_user, b.id)
$$;
-- +goose StatementEnd

-- D-2: a key's events go out while the key works (not revoked, paused or
-- expired) and only of the stores it reaches now.
-- +goose StatementBegin
CREATE FUNCTION open_key_reaches(p_key BIGINT, p_branch BIGINT) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM api_keys k WHERE k.id = p_key AND k.revoked_at IS NULL AND k.paused_at IS NULL
        AND (k.expires_at IS NULL OR k.expires_at > now())
        AND CASE WHEN k.all_branches THEN open_owner_of(k.scope_by, p_branch) ELSE p_branch = ANY(k.branch_ids) END)
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION IF EXISTS open_key_reaches(BIGINT, BIGINT);
DROP FUNCTION IF EXISTS open_owned_stores(BIGINT, BIGINT);
DROP FUNCTION IF EXISTS open_owner_of(BIGINT, BIGINT);
DROP TRIGGER IF EXISTS webhook_endpoints_scope_by ON webhook_endpoints;
DROP TRIGGER IF EXISTS api_keys_scope_by ON api_keys;
DROP FUNCTION IF EXISTS open_scope_by_default();
ALTER TABLE webhook_endpoints DROP COLUMN IF EXISTS scope_by;
ALTER TABLE api_keys DROP COLUMN IF EXISTS scope_by;
DELETE FROM api_pii_reads WHERE kind = 'customer';
ALTER TABLE api_pii_reads DROP CONSTRAINT api_pii_reads_kind_check;
ALTER TABLE api_pii_reads ADD CONSTRAINT api_pii_reads_kind_check CHECK (kind IN ('order', 'member'));
