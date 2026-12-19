-- +goose Up
-- 常用备注 (docs/NOTE_MEMORY_DESIGN.md §10): the words one person wrote by
-- hand in a note, a phrase each, so that they can tap them next time. Staff
-- (users.id) at the dine-in and delivery desks; customers (customers.id)
-- for their own orders. Only the person sees their own.
CREATE TABLE note_memory (
    id          BIGSERIAL PRIMARY KEY,
    owner_kind  TEXT NOT NULL CHECK (owner_kind IN ('staff', 'customer')),
    owner_id    BIGINT NOT NULL,
    field       TEXT NOT NULL CHECK (field IN ('item', 'round', 'table', 'order', 'inner')),
    item_id     BIGINT NOT NULL DEFAULT 0,       -- the item, for an item note
    text        TEXT NOT NULL CHECK (char_length(text) BETWEEN 1 AND 20),
    uses        INT NOT NULL DEFAULT 0,
    score       REAL NOT NULL DEFAULT 0,         -- as at last_at; halves every 30 days after
    last_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_branch BIGINT,
    UNIQUE (owner_kind, owner_id, field, item_id, text)
);
CREATE INDEX note_memory_last ON note_memory (last_at);

-- +goose Down
DROP TABLE note_memory;
