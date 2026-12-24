-- +goose Up
-- 用户等级, the customers' side (docs/USER_LEVEL_DESIGN.md §9, second part).

-- Others may see the level's badge beside the name (DJ38); the customer's
-- own page and their perks do not depend on it.
ALTER TABLE customers ADD COLUMN level_shown BOOLEAN NOT NULL DEFAULT true;

-- The level the customer was last shown the "升级了" card for (DJ36): a
-- level above it is cheered once, the next time they open the app.
ALTER TABLE customer_levels ADD COLUMN cheered INT NOT NULL DEFAULT 1;

-- The customer was told that this line took points away (content taken
-- down, DJ36). What happened before the customers' side is not told again.
ALTER TABLE growth_facts ADD COLUMN told_at TIMESTAMPTZ;
UPDATE growth_facts SET told_at = now() WHERE kind IN ('removed', 'strike');

-- +goose Down
ALTER TABLE growth_facts DROP COLUMN told_at;
ALTER TABLE customer_levels DROP COLUMN cheered;
ALTER TABLE customers DROP COLUMN level_shown;
