-- +goose Up
-- Batch 4 of docs/PLATFORM_ORDER_CHANGES_DESIGN.md (§7, rules KF10, KF12
-- and KF13): the platform changes an order it pushed, until the order is
-- handed over (PUT /platform/v1/orders/{no}: the whole order as it is now,
-- with the platform's version number of it); after that it adds to what it
-- owes the store with a credit (POST …/adjustments, kind credit).

-- The platform's own number of a line, by which a changed order says "this
-- is still that line". A line may come to stand on several of ours: the
-- pieces a change added to it are an add-on batch of their own.
ALTER TABLE platform_push_lines ADD COLUMN line_ref TEXT NOT NULL DEFAULT '' CHECK (char_length(line_ref) <= 60);
CREATE INDEX platform_push_lines_ref_idx ON platform_push_lines (order_id, line_ref) WHERE line_ref <> '';

-- The version the order stands at (1: as it was pushed), and the version
-- the order desk has seen (知道了): a change newer than that is shown in red.
ALTER TABLE platform_pushes
    ADD COLUMN revision         INT NOT NULL DEFAULT 1 CHECK (revision >= 1),
    ADD COLUMN revision_seen    INT NOT NULL DEFAULT 1 CHECK (revision_seen >= 1),
    ADD COLUMN revision_seen_at TIMESTAMPTZ,
    ADD COLUMN revision_seen_by BIGINT REFERENCES users(id),
    ADD CONSTRAINT platform_pushes_revision_seen CHECK (revision_seen <= revision);

-- One row a change that was made: what it added, took off and repriced (the
-- lines by name, for the desk and the order's page), the add-on batch and
-- the returns it made, the order's amount and delivery fee before and after,
-- and what the changed order comes to pushed anew (our_total, rule KF10)
-- against what the platform says its customer paid. body is what the
-- platform sent, sealed, kept 30 days as the push itself.
CREATE TABLE platform_push_revisions (
    id            BIGSERIAL PRIMARY KEY,
    order_id      BIGINT NOT NULL REFERENCES platform_pushes(order_id),
    partner_id    BIGINT NOT NULL REFERENCES open_partners(id),
    branch_id     BIGINT NOT NULL REFERENCES branches(id),
    revision      INT NOT NULL CHECK (revision >= 2),
    reason        TEXT NOT NULL DEFAULT '' CHECK (char_length(reason) <= 200),
    added         JSONB NOT NULL DEFAULT '[]',
    removed       JSONB NOT NULL DEFAULT '[]',
    repriced      JSONB NOT NULL DEFAULT '[]',
    batch_id      BIGINT REFERENCES order_batches(id),
    void_ids      BIGINT[] NOT NULL DEFAULT '{}',
    total_from    BIGINT NOT NULL,
    total_to      BIGINT NOT NULL,
    fee_from      BIGINT NOT NULL CHECK (fee_from >= 0),
    fee_to        BIGINT NOT NULL CHECK (fee_to >= 0),
    our_total     BIGINT NOT NULL,
    platform_paid BIGINT NOT NULL CHECK (platform_paid >= 0),
    body          BYTEA,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (order_id, revision)
);

-- A credit of the platform's (平台补款, §7.3, rule KF12): money the platform
-- adds to what it owes the store for an order, after it (a line it took off
-- that was made already, a mistake of its own, an offer it pays back). The
-- order's own amounts do not move (KF13). ref is the platform's number of
-- it: one number is one credit, for as long as the order is kept. The rows
-- are only added.
CREATE TABLE platform_credits (
    id         BIGSERIAL PRIMARY KEY,
    order_id   BIGINT NOT NULL REFERENCES platform_pushes(order_id),
    branch_id  BIGINT NOT NULL REFERENCES branches(id),
    partner_id BIGINT NOT NULL REFERENCES open_partners(id),
    ref        TEXT NOT NULL CHECK (char_length(ref) BETWEEN 1 AND 80),
    amount     BIGINT NOT NULL CHECK (amount > 0),
    reason     TEXT NOT NULL CHECK (char_length(reason) BETWEEN 1 AND 200),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (order_id, ref)
);
CREATE INDEX platform_credits_branch_idx ON platform_credits (branch_id, created_at);

-- +goose StatementBegin
CREATE FUNCTION platform_credits_append_only() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    RAISE EXCEPTION 'platform_credits rows are only added';
END $f$;
-- +goose StatementEnd
CREATE TRIGGER platform_credits_append_only BEFORE UPDATE OR DELETE ON platform_credits
    FOR EACH ROW EXECUTE FUNCTION platform_credits_append_only();

-- +goose Down
DROP TABLE platform_credits;
DROP FUNCTION platform_credits_append_only();
DROP TABLE platform_push_revisions;
ALTER TABLE platform_pushes DROP CONSTRAINT platform_pushes_revision_seen,
    DROP COLUMN revision_seen_by, DROP COLUMN revision_seen_at, DROP COLUMN revision_seen, DROP COLUMN revision;
DROP INDEX platform_push_lines_ref_idx;
ALTER TABLE platform_push_lines DROP COLUMN line_ref;
