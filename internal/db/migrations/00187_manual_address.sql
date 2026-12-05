-- +goose Up
-- The order desk's addresses (docs/MANUAL_ADDRESS_DESIGN.md, batch 1): who
-- put the pin where it is. pin_source is one of
--   mine   an address this phone number had before
--   book   a place of the platform's address book
--   store  an address this store delivered to before
--   google a Google suggestion
--   paste  a location or a map link the customer sent, pasted in by staff
--   chat   a location card the customer sent the store in its chat
--   link   the customer confirmed it on the location link (batch 2)
--   staff  staff put the pin on the map themselves
--   rider  where the rider was when the order was delivered (batch 2)
-- '' for an order taken before this, or one without a pin.
ALTER TABLE orders ADD COLUMN pin_source TEXT NOT NULL DEFAULT '';
ALTER TABLE store_members ADD COLUMN pin_source TEXT NOT NULL DEFAULT '';
ALTER TABLE store_member_addresses ADD COLUMN pin_source TEXT NOT NULL DEFAULT '';

-- How sure a pin is: one the customer confirmed or the rider stood at, one
-- the customer sent, one used before, then a guess (Google, staff). Saving
-- the same pin again never makes it less sure.
-- +goose StatementBegin
CREATE FUNCTION pin_rank(s TEXT) RETURNS INT LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE s WHEN 'link' THEN 4 WHEN 'rider' THEN 4 WHEN 'paste' THEN 3 WHEN 'chat' THEN 3
        WHEN 'mine' THEN 2 WHEN 'book' THEN 2 WHEN 'store' THEN 2 WHEN 'google' THEN 1 WHEN 'staff' THEN 1 ELSE 0 END
$$;
-- +goose StatementEnd

-- A location a customer sends a store in its chat names the store, so the
-- order desk can offer "use the location from the chat" (§6, Q6).
ALTER TABLE chat_locations ADD COLUMN branch_id BIGINT REFERENCES branches(id) ON DELETE CASCADE;
CREATE INDEX chat_locations_branch_idx ON chat_locations (branch_id, customer_id, created_at) WHERE branch_id IS NOT NULL;

-- +goose Down
DROP INDEX chat_locations_branch_idx;
ALTER TABLE chat_locations DROP COLUMN branch_id;
ALTER TABLE store_member_addresses DROP COLUMN pin_source;
ALTER TABLE store_members DROP COLUMN pin_source;
ALTER TABLE orders DROP COLUMN pin_source;
DROP FUNCTION pin_rank(TEXT);
