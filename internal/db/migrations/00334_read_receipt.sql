-- +goose Up
-- 聊天已读/未读第一批 (docs/READ_RECEIPT_DESIGN.md §12): how far each side
-- read is a message number, not a time; every step forward is written down
-- with when and who; the store's and the platform's own "mark unread".
-- The project is not launched: the old columns go, nothing is carried over.
ALTER TABLE chat_threads DROP COLUMN customer_read_at, DROP COLUMN store_read_at,
    ADD COLUMN customer_read_id BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN store_read_id    BIGINT NOT NULL DEFAULT 0,
    -- someone at the store marked it unread (§6.3): the whole store sees it
    ADD COLUMN store_marked_at  TIMESTAMPTZ,
    ADD COLUMN store_marked_by  BIGINT REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE support_threads DROP COLUMN party_read_at, DROP COLUMN platform_read_at,
    ADD COLUMN party_read_id      BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN platform_read_id   BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN platform_marked_at TIMESTAMPTZ,
    ADD COLUMN platform_marked_by BIGINT REFERENCES users(id) ON DELETE SET NULL;

-- One row each time a side's "read up to" moved forward: when a message was
-- read, and by whom at a store or the platform, is the earliest row of the
-- other side whose to_id reaches it (§12.2). Customers and riders read for
-- themselves: by is empty. Kept as long as the longest kept conversation.
CREATE TABLE im_reads (
    id        BIGSERIAL PRIMARY KEY,
    kind      TEXT NOT NULL CHECK (kind IN ('store','support','rider','deal','group')),
    thread_id BIGINT NOT NULL,
    side      TEXT NOT NULL CHECK (side IN ('customer','store','party','platform','rider','other')),
    to_id     BIGINT NOT NULL,
    at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    by_user   BIGINT REFERENCES users(id) ON DELETE SET NULL
);
CREATE INDEX im_reads_thread_idx ON im_reads (kind, thread_id, side, to_id);
CREATE INDEX im_reads_at_idx ON im_reads (at);

-- +goose Down
DROP TABLE im_reads;
ALTER TABLE support_threads DROP COLUMN platform_marked_by, DROP COLUMN platform_marked_at,
    DROP COLUMN platform_read_id, DROP COLUMN party_read_id,
    ADD COLUMN party_read_at TIMESTAMPTZ, ADD COLUMN platform_read_at TIMESTAMPTZ;
ALTER TABLE chat_threads DROP COLUMN store_marked_by, DROP COLUMN store_marked_at,
    DROP COLUMN store_read_id, DROP COLUMN customer_read_id,
    ADD COLUMN customer_read_at TIMESTAMPTZ, ADD COLUMN store_read_at TIMESTAMPTZ;
