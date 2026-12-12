-- +goose Up
-- Chain stores, second batch, second half (docs/CHAIN_DESIGN.md §7.5, Q10):
-- a hand-down set for a time ahead (定时下发) and going back to the version
-- before (退回上一版).
--
-- Every hand-down keeps the version of each good it gave the stores
-- (hq_publish_items.spec: the good as the head office wrote it, the prices
-- written for it in price plans, stopped or not). A scheduled hand-down keeps
-- the version of the moment it was set and hands that down when it is due,
-- worked out against the stores as they are then, so a store's price still
-- follows rule LS1 of docs/PRICING_CHECK.md §2.2h; one not yet due changes
-- nothing at the stores; a good handed down again by a hand-down done after
-- it was set is left out when it is due (the later one stands, skipped).
-- Going back writes the version of the hand-down done before back into the
-- head office's good and hands it down again. for_branch marks the hand-down
-- that gave a store just opened the goods (§6.3): it is no version of
-- anything for the other stores. A scheduled one that cannot go down is
-- tried again 5 minutes later, three times in all (tries), then failed and
-- whoever set it is told.
ALTER TABLE hq_publishes
    ADD COLUMN status      TEXT NOT NULL DEFAULT 'done' CHECK (status IN ('scheduled', 'done', 'cancelled', 'failed')),
    ADD COLUMN run_at      TIMESTAMPTZ,
    ADD COLUMN done_at     TIMESTAMPTZ DEFAULT now(),
    ADD COLUMN overrides   JSONB NOT NULL DEFAULT '[]',
    ADD COLUMN rollback_of BIGINT REFERENCES hq_publishes(id),
    ADD COLUMN note        TEXT NOT NULL DEFAULT '',
    ADD COLUMN skipped     JSONB NOT NULL DEFAULT '[]',
    ADD COLUMN tries       INT NOT NULL DEFAULT 0,
    ADD COLUMN for_branch  BIGINT REFERENCES branches(id),
    ADD CONSTRAINT hq_publishes_when CHECK (status <> 'scheduled' OR run_at IS NOT NULL);
UPDATE hq_publishes SET done_at = created_at;
CREATE INDEX hq_publishes_due ON hq_publishes (run_at) WHERE status = 'scheduled';

CREATE TABLE hq_publish_items (
    publish_id  BIGINT NOT NULL REFERENCES hq_publishes(id) ON DELETE CASCADE,
    hq_item_id  BIGINT NOT NULL REFERENCES hq_items(id),
    spec        JSONB NOT NULL,
    PRIMARY KEY (publish_id, hq_item_id)
);
CREATE INDEX hq_publish_items_item ON hq_publish_items (hq_item_id, publish_id DESC);

-- +goose Down
DROP TABLE hq_publish_items;
DROP INDEX hq_publishes_due;
ALTER TABLE hq_publishes DROP CONSTRAINT hq_publishes_when, DROP COLUMN status, DROP COLUMN run_at, DROP COLUMN done_at,
    DROP COLUMN overrides, DROP COLUMN rollback_of, DROP COLUMN note, DROP COLUMN skipped, DROP COLUMN tries, DROP COLUMN for_branch;
