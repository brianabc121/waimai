-- +goose Up
-- The label "父母家" (parents' home) on a customer's address
-- (docs/ADDRESS_PICK_DESIGN.md Q10).
ALTER TABLE customer_addresses DROP CONSTRAINT IF EXISTS customer_addresses_label_check;
ALTER TABLE customer_addresses ADD CONSTRAINT customer_addresses_label_check
    CHECK (label IN ('', 'home', 'work', 'school', 'parents'));

-- +goose Down
UPDATE customer_addresses SET label = '' WHERE label = 'parents';
ALTER TABLE customer_addresses DROP CONSTRAINT IF EXISTS customer_addresses_label_check;
ALTER TABLE customer_addresses ADD CONSTRAINT customer_addresses_label_check
    CHECK (label IN ('', 'home', 'work', 'school'));
