-- +goose Up
-- 免找零第二批：门口顾客当面同意后改成存余额、顾客说“不是我同意的”、核款前更正
-- (docs/CHANGE_TO_BALANCE_DESIGN.md §4.5, §4.9, §4.10; rule LQ13 of
-- docs/PRICING_CHECK.md, W61 of docs/BALANCE_CHECK.md).

-- change_agreed: the change was stored a way that stores more than the
-- customer chose when they ordered, because they said yes at the door (the
-- rider vouches, §4.5, Q6); it stays written down when the store corrects
-- the way afterwards, for the platform's count by rider. change_disputed_at: the customer said the change
-- stored for them is not right (§4.9); done once the store looked into it.
-- change_lost: what a correction before the cash was counted could not take
-- back, because the customer had spent it (§4.10): it stays in change_in (it
-- is in the books, and the rider still owes the store the cash for it), and
-- is no part of what the customer handed over:
--   amount_given + change_lost = amount_collected + change_in + change_cash.
ALTER TABLE cash_collections ADD COLUMN change_agreed BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN change_lost BIGINT NOT NULL DEFAULT 0 CHECK (change_lost >= 0),
    ADD COLUMN change_disputed_at TIMESTAMPTZ,
    ADD COLUMN change_dispute_done_at TIMESTAMPTZ,
    ADD COLUMN change_dispute_done_by BIGINT REFERENCES users(id),
    ADD COLUMN change_dispute_note TEXT NOT NULL DEFAULT '',
    DROP CONSTRAINT cash_collections_given, DROP CONSTRAINT cash_collections_stored,
    ADD CONSTRAINT cash_collections_given CHECK (CASE
        WHEN amount_given IS NULL THEN change_in = 0 AND change_cash = 0 AND change_lost = 0
        WHEN amount_given >= amount_due THEN amount_collected = amount_due
            AND amount_given + change_lost = amount_collected + change_in + change_cash
        ELSE amount_collected = amount_given AND change_in = 0 AND change_cash = 0 AND change_lost = 0 END),
    ADD CONSTRAINT cash_collections_stored CHECK (
        change_lost <= change_in
        AND (change_in = change_lost OR (COALESCE(change_to, '') IN ('credit', 'notes')
            AND COALESCE(change_in - change_lost <= change_cap, false)))
        AND (change_to IS DISTINCT FROM 'credit' OR change_cash = 0)
        AND (change_to IS NOT NULL OR (change_in = 0 AND change_cash = 0))),
    ADD CONSTRAINT cash_collections_dispute CHECK (change_dispute_done_at IS NULL OR change_disputed_at IS NOT NULL);

-- One row a correction of what a rider wrote down at the door (§4.10): what
-- it was and what it is now, why, who. Only while the cash is not counted
-- yet. The books move by in_to − in_from: a change_revoke takes back, a
-- second change_in adds (journal_id; none when nothing moved in the books).
CREATE TABLE cash_change_fixes (
    id            BIGSERIAL PRIMARY KEY,
    collection_id BIGINT NOT NULL REFERENCES cash_collections(id),
    order_id      BIGINT NOT NULL,
    branch_id     BIGINT NOT NULL,
    seq           INT NOT NULL CHECK (seq >= 1),
    reason        TEXT NOT NULL CHECK (reason IN ('rider_typo', 'customer_gave', 'way', 'not_agreed', 'other')),
    note          TEXT NOT NULL DEFAULT '',
    given_from    BIGINT,
    given_to      BIGINT NOT NULL CHECK (given_to >= 0),
    in_from       BIGINT NOT NULL CHECK (in_from >= 0),
    in_to         BIGINT NOT NULL CHECK (in_to >= 0),
    cash_from     BIGINT NOT NULL CHECK (cash_from >= 0),
    cash_to       BIGINT NOT NULL CHECK (cash_to >= 0),
    lost_from     BIGINT NOT NULL CHECK (lost_from >= 0),
    lost_to       BIGINT NOT NULL CHECK (lost_to >= 0),
    way_from      TEXT,
    way_to        TEXT,
    journal_id    BIGINT REFERENCES wallet_journals(id),
    by_user       BIGINT REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (collection_id, seq),
    FOREIGN KEY (order_id, branch_id) REFERENCES orders (id, branch_id),
    CHECK ((in_to = in_from) = (journal_id IS NULL))
);
CREATE INDEX cash_change_fixes_order_idx ON cash_change_fixes (order_id);

-- +goose Down
DROP TABLE cash_change_fixes;
ALTER TABLE cash_collections DROP CONSTRAINT cash_collections_dispute,
    DROP CONSTRAINT cash_collections_stored, DROP CONSTRAINT cash_collections_given,
    ADD CONSTRAINT cash_collections_given CHECK (CASE
        WHEN amount_given IS NULL THEN change_in = 0 AND change_cash = 0
        WHEN amount_given >= amount_due THEN amount_collected = amount_due
            AND amount_given = amount_collected + change_in + change_cash
        ELSE amount_collected = amount_given AND change_in = 0 AND change_cash = 0 END),
    ADD CONSTRAINT cash_collections_stored CHECK (
        (change_in = 0 OR (COALESCE(change_to, '') IN ('credit', 'notes') AND COALESCE(change_in <= change_cap, false)))
        AND (change_to IS DISTINCT FROM 'credit' OR change_cash = 0)
        AND (change_to IS NOT NULL OR (change_in = 0 AND change_cash = 0))),
    DROP COLUMN change_dispute_note, DROP COLUMN change_dispute_done_by, DROP COLUMN change_dispute_done_at,
    DROP COLUMN change_disputed_at, DROP COLUMN change_lost, DROP COLUMN change_agreed;
