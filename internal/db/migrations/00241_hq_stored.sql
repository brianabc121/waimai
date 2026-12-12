-- +goose Up
-- Top-up offers set at the head office (连锁店第五批中①, docs/CHAIN_DESIGN.md
-- §9.2, §24.18; rule W52 of docs/BALANCE_CHECK.md).
--
-- While a merchant's stores of a currency share one wallet, a customer tops
-- up by the head office's offer only (Q16: otherwise customers go to the
-- store that gives the most). The head office's offer is a stored_campaigns
-- row of the merchant and the currency (no store); its tiers are shared, so
-- a tier's limits (per customer, how many in all, first top-up only) count
-- over every store. A top-up still names the store that took the money.
ALTER TABLE stored_campaigns ALTER COLUMN branch_id DROP NOT NULL;
ALTER TABLE stored_campaigns ADD COLUMN merchant_id BIGINT REFERENCES merchants(id);
ALTER TABLE stored_campaigns ADD COLUMN currency TEXT;
ALTER TABLE stored_campaigns ADD CONSTRAINT stored_campaigns_owner CHECK ((branch_id IS NULL) = (merchant_id IS NOT NULL)
    AND (merchant_id IS NULL OR (length(currency) = 3 AND brand_ids = '{}')));
CREATE INDEX stored_campaigns_merchant ON stored_campaigns (merchant_id, currency, id DESC) WHERE merchant_id IS NOT NULL;

-- the owner agreeing to the stored value terms for the shared wallet (the
-- head office's offers), as each store's owner does for its own
ALTER TABLE merchant_wallets ADD COLUMN stored_terms_at TIMESTAMPTZ;
ALTER TABLE merchant_wallets ADD COLUMN stored_terms_by BIGINT REFERENCES users(id);

-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN
    IF EXISTS (SELECT 1 FROM stored_campaigns WHERE merchant_id IS NOT NULL) THEN
        RAISE EXCEPTION 'head office top-up offers exist';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE merchant_wallets DROP COLUMN stored_terms_by;
ALTER TABLE merchant_wallets DROP COLUMN stored_terms_at;
DROP INDEX stored_campaigns_merchant;
ALTER TABLE stored_campaigns DROP CONSTRAINT stored_campaigns_owner;
ALTER TABLE stored_campaigns DROP COLUMN currency;
ALTER TABLE stored_campaigns DROP COLUMN merchant_id;
ALTER TABLE stored_campaigns ALTER COLUMN branch_id SET NOT NULL;
