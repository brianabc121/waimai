-- +goose Up
-- A store tapping a customer's picture (docs/PROFILE_MOMENTS_DESIGN.md §8,
-- second batch): the customer may keep their posts from stores (§6.3, on
-- unless switched off); a store opens at most 500 customers' posts a day.
ALTER TABLE community_profiles ADD COLUMN shops_see BOOLEAN NOT NULL DEFAULT true;

-- whom a store opened today, only to count each customer once: gone the
-- day after (communityCleanup); nobody is shown who looked at them
CREATE TABLE merchant_profile_seen (
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    day         DATE NOT NULL,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    PRIMARY KEY (branch_id, day, customer_id)
);

-- how many a store opened a day, for the platform (kept 90 days)
CREATE TABLE merchant_profile_views (
    branch_id BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    day       DATE NOT NULL,
    n         INT NOT NULL DEFAULT 0 CHECK (n >= 0),
    -- tried past the day's limit
    refused   INT NOT NULL DEFAULT 0 CHECK (refused >= 0),
    PRIMARY KEY (branch_id, day)
);
CREATE INDEX merchant_profile_views_day ON merchant_profile_views (day, n DESC);

-- +goose Down
DROP TABLE merchant_profile_views;
DROP TABLE merchant_profile_seen;
ALTER TABLE community_profiles DROP COLUMN shops_see;
