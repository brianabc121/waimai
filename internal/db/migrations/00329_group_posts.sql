-- +goose Up
-- A fans' group's home and its posts (docs/PROFILE_MOMENTS_DESIGN.md §7, §11.1,
-- third batch): a store's post may go to some of its fans' groups only
-- (audience 'groups'), never to its store page, the plaza, search engines
-- or anyone outside those groups.
ALTER TABLE posts
    ADD COLUMN audience TEXT NOT NULL DEFAULT 'public' CHECK (audience IN ('public', 'groups')),
    ADD CONSTRAINT posts_groups_by_store CHECK (audience = 'public' OR author = 'brand');

-- the groups a post went to; offer: it carries a coupon, a promotion or a
-- top-up tier, one of the group's offers that day (§7.4); ping: the group
-- was told in its chat (one a group a day)
CREATE TABLE post_groups (
    post_id    BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    group_id   BIGINT NOT NULL REFERENCES chat_groups(id) ON DELETE CASCADE,
    offer      BOOLEAN NOT NULL DEFAULT false,
    ping       BOOLEAN NOT NULL DEFAULT false,
    pinged_at  TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (post_id, group_id)
);
CREATE INDEX post_groups_group ON post_groups (group_id, created_at);

-- the line in the group's chat that a post came out ("📌 … 发了群动态")
ALTER TABLE chat_group_messages DROP CONSTRAINT chat_group_messages_kind_check;
ALTER TABLE chat_group_messages ADD CONSTRAINT chat_group_messages_kind_check
    CHECK (kind IN ('text', 'sticker', 'image', 'cards', 'perk', 'post'));
ALTER TABLE chat_group_messages ADD COLUMN post_id BIGINT REFERENCES posts(id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE chat_group_messages DROP COLUMN post_id;
DELETE FROM chat_group_messages WHERE kind = 'post';
ALTER TABLE chat_group_messages DROP CONSTRAINT chat_group_messages_kind_check;
ALTER TABLE chat_group_messages ADD CONSTRAINT chat_group_messages_kind_check
    CHECK (kind IN ('text', 'sticker', 'image', 'cards', 'perk'));
DROP TABLE post_groups;
DELETE FROM posts WHERE audience = 'groups';
ALTER TABLE posts DROP CONSTRAINT posts_groups_by_store, DROP COLUMN audience;
