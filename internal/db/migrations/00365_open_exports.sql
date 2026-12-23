-- +goose Up
-- Exports of the open API (docs/OPEN_API_DESIGN.md §6.2, §14.1 评估 96a6f25
-- 第 7 批): a key asks for a report over more days than a read gives (bills,
-- reconciliation, shift report: up to 366 days); it is made in the background
-- and kept 24 hours. The file is what the read of the same name answers,
-- gzipped. Nothing here is money: an export reads what the back office's
-- pages read.
CREATE TABLE open_exports (
    id           BIGSERIAL PRIMARY KEY,
    merchant_id  BIGINT NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    branch_id    BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    key_id       BIGINT REFERENCES api_keys(id) ON DELETE SET NULL,
    kind         TEXT NOT NULL CHECK (kind IN ('bills', 'reconciliation', 'shifts')),
    from_day     DATE NOT NULL,
    to_day       DATE NOT NULL,
    filter       TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'ready', 'failed')),
    attempts     INT NOT NULL DEFAULT 0,
    locked_until TIMESTAMPTZ,
    -- the rows of a bill; the bytes of the file before it was gzipped
    row_count    INT NOT NULL DEFAULT 0,
    size         BIGINT NOT NULL DEFAULT 0,
    body         BYTEA,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    done_at      TIMESTAMPTZ,
    expires_at   TIMESTAMPTZ
);
CREATE INDEX open_exports_pending_idx ON open_exports (id) WHERE status = 'pending';
CREATE INDEX open_exports_branch_idx ON open_exports (branch_id, id DESC);

-- +goose Down
DROP TABLE IF EXISTS open_exports;
