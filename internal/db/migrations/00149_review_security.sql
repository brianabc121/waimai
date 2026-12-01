-- +goose Up
-- A retired (deleted) staff account lets its verified number go, so that its
-- owner can open a store or be added elsewhere with it again (review 58fcf7d
-- M9). DeleteStaff does this from now on; these are the ones retired before.
UPDATE users SET phone_verified_at = NULL WHERE deleted_at IS NOT NULL AND phone_verified_at IS NOT NULL;

-- +goose Down
SELECT 1;
