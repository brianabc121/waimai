-- +goose Up
-- The customer's own settings for each conversation in the inbox
-- (docs/IM_UX_DESIGN.md §5.3, §11.1): pinned, muted until when, archived,
-- marked unread. The conversations themselves stay where they are; the inbox
-- reads them from their own tables.
--   kind: store (conv_id = chat_threads.id), support (0), rider (orders.id),
--   group (chat_groups.id), deal (deal_threads.id), job (hire_applications.id),
--   notices (0)
CREATE TABLE inbox_prefs (
    customer_id   BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    kind          TEXT NOT NULL CHECK (kind IN ('store', 'support', 'rider', 'group', 'deal', 'job', 'notices')),
    conv_id       BIGINT NOT NULL,
    pinned_at     TIMESTAMPTZ,
    -- 9999-12-31 is "always"
    muted_until   TIMESTAMPTZ,
    archived_at   TIMESTAMPTZ,
    -- taken out of the archive by hand: a closed conversation is not archived again by itself
    kept_at       TIMESTAMPTZ,
    marked_unread BOOLEAN NOT NULL DEFAULT false,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (customer_id, kind, conv_id)
);

-- "no more reminders about this store" is muting it for good
INSERT INTO inbox_prefs (customer_id, kind, conv_id, muted_until)
SELECT customer_id, 'store', id, '9999-12-31 00:00:00+00' FROM chat_threads WHERE customer_quiet;

-- +goose Down
DROP TABLE inbox_prefs;
