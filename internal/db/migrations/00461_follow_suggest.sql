-- +goose Up
-- 推荐关注 (docs/FOLLOW_DESIGN.md §11, second batch): the accounts a customer
-- said "不感兴趣" to are not suggested to them again for 90 days (GS58).
-- kind: person (target_id a customer) or brand (a store's brand). The nightly
-- check of the kept numbers of following clears what is older. No one's
-- money is here.
CREATE TABLE follow_skips (
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('person', 'brand')),
    target_id   BIGINT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, kind, target_id)
);

-- +goose Down
DROP TABLE follow_skips;
