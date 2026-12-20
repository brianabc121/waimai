-- +goose Up
-- A fans' group's picks (精华, docs/PROFILE_MOMENTS_DESIGN.md §7.5, third
-- batch, second part): the store keeps a message of the chat on the group's
-- home. undone_by 'author': its writer said no, and the store may not pick it
-- again; 'staff': the store took it off. A live pick keeps its message (and
-- its picture) past the chat's keeping days while the group lives.
CREATE TABLE group_picks (
    group_id   BIGINT NOT NULL REFERENCES chat_groups(id) ON DELETE CASCADE,
    msg_id     BIGINT NOT NULL REFERENCES chat_group_messages(id) ON DELETE CASCADE,
    by_user    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    by_name    TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    undone_at  TIMESTAMPTZ,
    undone_by  TEXT CHECK (undone_by IN ('staff', 'author')),
    PRIMARY KEY (group_id, msg_id),
    CHECK ((undone_at IS NULL) = (undone_by IS NULL))
);
CREATE INDEX group_picks_live ON group_picks (group_id, created_at DESC) WHERE undone_at IS NULL;
CREATE INDEX group_picks_msg ON group_picks (msg_id);

-- the post a group's home shows first (one a group; a post may go to many
-- groups, each pins its own)
ALTER TABLE chat_groups ADD COLUMN pinned_post BIGINT REFERENCES posts(id) ON DELETE SET NULL;
-- when the member last opened the group's home: what came out since puts a
-- dot on the group's picture in the chat (§7.9)
ALTER TABLE chat_group_members ADD COLUMN home_seen_at TIMESTAMPTZ;

-- the group's log tells of picks; other features may add their own actions
-- before or after this one, so this adds to whatever list is there
-- +goose StatementBegin
DO $$
DECLARE have text[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'chat_group_log_action_check' AND c.conrelid = 'chat_group_log'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have || ARRAY['pick', 'unpick', 'pick_no', 'pin']) k ORDER BY k);
    ALTER TABLE chat_group_log DROP CONSTRAINT chat_group_log_action_check;
    EXECUTE format('ALTER TABLE chat_group_log ADD CONSTRAINT chat_group_log_action_check CHECK (action IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd

-- +goose Down
DELETE FROM chat_group_log WHERE action IN ('pick', 'unpick', 'pick_no', 'pin');
-- +goose StatementBegin
DO $$
DECLARE have text[];
BEGIN
    SELECT array_agg(m[1]) INTO have
        FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
        WHERE c.conname = 'chat_group_log_action_check' AND c.conrelid = 'chat_group_log'::regclass;
    have := ARRAY(SELECT DISTINCT k FROM unnest(have) k WHERE k NOT IN ('pick', 'unpick', 'pick_no', 'pin') ORDER BY k);
    ALTER TABLE chat_group_log DROP CONSTRAINT chat_group_log_action_check;
    EXECUTE format('ALTER TABLE chat_group_log ADD CONSTRAINT chat_group_log_action_check CHECK (action IN (%s))',
        (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
END $$;
-- +goose StatementEnd
ALTER TABLE chat_group_members DROP COLUMN home_seen_at;
ALTER TABLE chat_groups DROP COLUMN pinned_post;
DROP TABLE group_picks;
