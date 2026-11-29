-- +goose Up
-- A store writes to the platform from its own chat account for that, s_<id>,
-- no longer from b_<id>, the account its staff answer customers with: only
-- those with the support permission get it (CODEX_REVIEW_979ad91 H2).
UPDATE support_threads SET party = 's_' || substr(party, 3) WHERE party LIKE 'b\_%';
UPDATE support_images SET party = 's_' || substr(party, 3) WHERE party LIKE 'b\_%';
UPDATE assist_cases SET party = 's_' || substr(party, 3) WHERE kind = 'support' AND party LIKE 'b\_%';

-- +goose Down
UPDATE support_threads SET party = 'b_' || substr(party, 3) WHERE party LIKE 's\_%';
UPDATE support_images SET party = 'b_' || substr(party, 3) WHERE party LIKE 's\_%';
UPDATE assist_cases SET party = 'b_' || substr(party, 3) WHERE kind = 'support' AND party LIKE 's\_%';
