-- +goose Up
-- 号码校验第二批 (docs/PHONE_CHECK_DESIGN.md §8–§10). A business number
-- (a store's, a supplier's, a parcel warehouse's or pick-up point's, a
-- merchant's contact) may have an extension, kept on its own beside the
-- number: "(02) 8123 4567 转 12" is +63281234567 and 12. A delivery platform's
-- order keeps the customer's number as the platform sent it (often masked or
-- a relay number): it is not a number to find anyone by.
ALTER TABLE branches ADD COLUMN phone_ext TEXT NOT NULL DEFAULT '' CHECK (phone_ext ~ '^[0-9]{0,8}$');
ALTER TABLE suppliers ADD COLUMN phone_ext TEXT NOT NULL DEFAULT '' CHECK (phone_ext ~ '^[0-9]{0,8}$');
ALTER TABLE parcel_warehouses ADD COLUMN phone_ext TEXT NOT NULL DEFAULT '' CHECK (phone_ext ~ '^[0-9]{0,8}$');
ALTER TABLE parcel_points ADD COLUMN phone_ext TEXT NOT NULL DEFAULT '' CHECK (phone_ext ~ '^[0-9]{0,8}$');
ALTER TABLE merchants ADD COLUMN contact_phone_ext TEXT NOT NULL DEFAULT '' CHECK (contact_phone_ext ~ '^[0-9]{0,8}$');
ALTER TABLE orders ADD COLUMN customer_phone_raw TEXT NOT NULL DEFAULT '' CHECK (char_length(customer_phone_raw) <= 40);

-- Every number column keeps a number whole (E.164, +639171234567) or
-- nothing (§9); a closed customer's phone is "closed:<id>". What was kept
-- before numbers were checked is tidied first: the demo data and test
-- databases (the system has not launched): spaces and brackets out, 00 as
-- +, a 0 after +63 out (+63 0917… was kept so), one written without its
-- code read as of the Philippines (a parcel warehouse's as of China), as
-- the old rule did; what is not a number at all is emptied.
-- +goose StatementBegin
CREATE FUNCTION phone_tidy_once(p text, dial text) RETURNS text LANGUAGE sql IMMUTABLE AS $$
  SELECT CASE
    WHEN d ~ '^\+630[1-9][0-9]{8,9}$' THEN '+63' || substr(d, 5)
    WHEN d ~ '^\+[1-9][0-9]{6,14}$' THEN d
    WHEN d ~ '^00[1-9][0-9]{6,14}$' THEN '+' || substr(d, 3)
    WHEN d ~ '^0*[1-9][0-9]{5,13}$' THEN '+' || dial || ltrim(d, '0')
    ELSE '' END
  FROM (SELECT regexp_replace(p, '[^0-9+]', '', 'g') AS d) x
$$;
-- +goose StatementEnd
UPDATE booking_trust SET phone = phone_tidy_once(phone, '63') WHERE (phone !~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^\+630');
UPDATE branches SET phone = phone_tidy_once(phone, '63') WHERE (phone !~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^\+630');
UPDATE class_seats SET phone = phone_tidy_once(phone, '63') WHERE (phone !~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^\+630');
UPDATE customer_addresses SET phone = phone_tidy_once(phone, '63') WHERE (phone !~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^\+630');
UPDATE customer_addresses SET whatsapp = phone_tidy_once(whatsapp, '63') WHERE (whatsapp !~ '^(\+[1-9][0-9]{6,14})?$' OR whatsapp ~ '^\+630');
UPDATE customer_sessions SET phone = phone_tidy_once(phone, '63') WHERE (phone !~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^\+630');
UPDATE customers SET phone = phone_tidy_once(phone, '63') WHERE (phone !~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^\+630') AND phone !~ '^closed:';
UPDATE hire_applications SET phone = phone_tidy_once(phone, '63') WHERE (phone !~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^\+630');
UPDATE merchant_applications SET phone = phone_tidy_once(phone, '63') WHERE (phone !~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^\+630');
UPDATE merchants SET contact_phone = phone_tidy_once(contact_phone, '63') WHERE (contact_phone !~ '^(\+[1-9][0-9]{6,14})?$' OR contact_phone ~ '^\+630');
UPDATE orders SET contact_phone = phone_tidy_once(contact_phone, '63') WHERE (contact_phone !~ '^(\+[1-9][0-9]{6,14})?$' OR contact_phone ~ '^\+630');
UPDATE orders SET contact_whatsapp = phone_tidy_once(contact_whatsapp, '63') WHERE (contact_whatsapp !~ '^(\+[1-9][0-9]{6,14})?$' OR contact_whatsapp ~ '^\+630');
UPDATE orders SET customer_phone = phone_tidy_once(customer_phone, '63') WHERE (customer_phone !~ '^(\+[1-9][0-9]{6,14})?$' OR customer_phone ~ '^\+630');
UPDATE parcel_points SET phone = phone_tidy_once(phone, '63') WHERE (phone !~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^\+630');
UPDATE parcel_warehouses SET phone = phone_tidy_once(phone, '86') WHERE (phone !~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^\+630');
UPDATE phone_verifications SET phone = phone_tidy_once(phone, '63') WHERE (phone !~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^\+630');
UPDATE profile_cards SET phone = phone_tidy_once(phone, '63') WHERE (phone !~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^\+630');
UPDATE promotion_redemptions SET phone = phone_tidy_once(phone, '63') WHERE (phone !~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^\+630');
UPDATE queue_tickets SET phone = phone_tidy_once(phone, '63') WHERE (phone !~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^\+630');
UPDATE service_records SET phone = phone_tidy_once(phone, '63') WHERE (phone !~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^\+630');
UPDATE signup_attempts SET phone = phone_tidy_once(phone, '63') WHERE (phone !~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^\+630');
UPDATE store_members SET phone = phone_tidy_once(phone, '63') WHERE (phone !~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^\+630');
UPDATE suppliers SET phone = phone_tidy_once(phone, '63') WHERE (phone !~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^\+630');
UPDATE users SET phone = phone_tidy_once(phone, '63') WHERE (phone !~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^\+630');
UPDATE wallet_verifications SET phone = phone_tidy_once(phone, '63') WHERE (phone !~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^\+630');
DROP FUNCTION phone_tidy_once(text, text);

ALTER TABLE booking_trust ADD CONSTRAINT booking_trust_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE branches ADD CONSTRAINT branches_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE class_seats ADD CONSTRAINT class_seats_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE customer_addresses ADD CONSTRAINT customer_addresses_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE customer_addresses ADD CONSTRAINT customer_addresses_whatsapp_e164 CHECK (whatsapp ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE customer_sessions ADD CONSTRAINT customer_sessions_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE customers ADD CONSTRAINT customers_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$' OR phone ~ '^closed:[0-9]+$');
ALTER TABLE hire_applications ADD CONSTRAINT hire_applications_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE merchant_applications ADD CONSTRAINT merchant_applications_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE merchants ADD CONSTRAINT merchants_contact_phone_e164 CHECK (contact_phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE orders ADD CONSTRAINT orders_contact_phone_e164 CHECK (contact_phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE orders ADD CONSTRAINT orders_contact_whatsapp_e164 CHECK (contact_whatsapp ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE orders ADD CONSTRAINT orders_customer_phone_e164 CHECK (customer_phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE parcel_points ADD CONSTRAINT parcel_points_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE parcel_warehouses ADD CONSTRAINT parcel_warehouses_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE phone_verifications ADD CONSTRAINT phone_verifications_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE profile_cards ADD CONSTRAINT profile_cards_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE promotion_redemptions ADD CONSTRAINT promotion_redemptions_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE queue_tickets ADD CONSTRAINT queue_tickets_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE service_records ADD CONSTRAINT service_records_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE signup_attempts ADD CONSTRAINT signup_attempts_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE store_members ADD CONSTRAINT store_members_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE suppliers ADD CONSTRAINT suppliers_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE users ADD CONSTRAINT users_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$');
ALTER TABLE wallet_verifications ADD CONSTRAINT wallet_verifications_phone_e164 CHECK (phone ~ '^(\+[1-9][0-9]{6,14})?$');

-- +goose Down
ALTER TABLE wallet_verifications DROP CONSTRAINT wallet_verifications_phone_e164;
ALTER TABLE users DROP CONSTRAINT users_phone_e164;
ALTER TABLE suppliers DROP CONSTRAINT suppliers_phone_e164;
ALTER TABLE store_members DROP CONSTRAINT store_members_phone_e164;
ALTER TABLE signup_attempts DROP CONSTRAINT signup_attempts_phone_e164;
ALTER TABLE service_records DROP CONSTRAINT service_records_phone_e164;
ALTER TABLE queue_tickets DROP CONSTRAINT queue_tickets_phone_e164;
ALTER TABLE promotion_redemptions DROP CONSTRAINT promotion_redemptions_phone_e164;
ALTER TABLE profile_cards DROP CONSTRAINT profile_cards_phone_e164;
ALTER TABLE phone_verifications DROP CONSTRAINT phone_verifications_phone_e164;
ALTER TABLE parcel_warehouses DROP CONSTRAINT parcel_warehouses_phone_e164;
ALTER TABLE parcel_points DROP CONSTRAINT parcel_points_phone_e164;
ALTER TABLE orders DROP CONSTRAINT orders_customer_phone_e164;
ALTER TABLE orders DROP CONSTRAINT orders_contact_whatsapp_e164;
ALTER TABLE orders DROP CONSTRAINT orders_contact_phone_e164;
ALTER TABLE merchants DROP CONSTRAINT merchants_contact_phone_e164;
ALTER TABLE merchant_applications DROP CONSTRAINT merchant_applications_phone_e164;
ALTER TABLE hire_applications DROP CONSTRAINT hire_applications_phone_e164;
ALTER TABLE customers DROP CONSTRAINT customers_phone_e164;
ALTER TABLE customer_sessions DROP CONSTRAINT customer_sessions_phone_e164;
ALTER TABLE customer_addresses DROP CONSTRAINT customer_addresses_whatsapp_e164;
ALTER TABLE customer_addresses DROP CONSTRAINT customer_addresses_phone_e164;
ALTER TABLE class_seats DROP CONSTRAINT class_seats_phone_e164;
ALTER TABLE branches DROP CONSTRAINT branches_phone_e164;
ALTER TABLE booking_trust DROP CONSTRAINT booking_trust_phone_e164;
ALTER TABLE orders DROP COLUMN customer_phone_raw;
ALTER TABLE merchants DROP COLUMN contact_phone_ext;
ALTER TABLE parcel_points DROP COLUMN phone_ext;
ALTER TABLE parcel_warehouses DROP COLUMN phone_ext;
ALTER TABLE suppliers DROP COLUMN phone_ext;
ALTER TABLE branches DROP COLUMN phone_ext;
