-- +goose Up
-- 聊天视频第 2 批① (docs/CHAT_VIDEO_DESIGN.md §8, §11): a private chat of
-- two group mates, a listing's conversation and an application's take videos.
-- The video is kept with the chats' other files (chat_media, its peer
-- d_<conversation>) and sent as a message of kind 'video'; a message about a
-- video may be reported as one whose video is not fit (视频内容不当). Other
-- migrations change these lists too, so this adds to whatever list is there.
-- No money, no balance.
-- +goose StatementBegin
DO $$
DECLARE r record; have text[];
BEGIN
    FOR r IN SELECT * FROM (VALUES
            ('deal_messages', 'deal_messages_kind_check', 'kind', ARRAY['video']),
            ('content_reports', 'content_reports_reason_check', 'reason', ARRAY['video'])) v(tbl, con, col, more) LOOP
        SELECT array_agg(m[1]) INTO have
            FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
            WHERE c.conname = r.con AND c.conrelid = r.tbl::regclass;
        have := ARRAY(SELECT DISTINCT k FROM unnest(have || r.more) k ORDER BY k);
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', r.tbl, r.con);
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (%I IN (%s))', r.tbl, r.con, r.col,
            (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
    END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
DELETE FROM content_reports WHERE reason = 'video';
DELETE FROM deal_messages WHERE kind = 'video';
DELETE FROM chat_media WHERE peer LIKE 'd\_%';
-- +goose StatementBegin
DO $$
DECLARE r record; have text[];
BEGIN
    FOR r IN SELECT * FROM (VALUES
            ('deal_messages', 'deal_messages_kind_check', 'kind', ARRAY['video']),
            ('content_reports', 'content_reports_reason_check', 'reason', ARRAY['video'])) v(tbl, con, col, more) LOOP
        SELECT array_agg(m[1]) INTO have
            FROM pg_constraint c, regexp_matches(pg_get_constraintdef(c.oid), '''([^'']*)''', 'g') m
            WHERE c.conname = r.con AND c.conrelid = r.tbl::regclass;
        have := ARRAY(SELECT DISTINCT k FROM unnest(have) k WHERE k <> ALL (r.more) ORDER BY k);
        EXECUTE format('ALTER TABLE %I DROP CONSTRAINT %I', r.tbl, r.con);
        EXECUTE format('ALTER TABLE %I ADD CONSTRAINT %I CHECK (%I IN (%s))', r.tbl, r.con, r.col,
            (SELECT string_agg(quote_literal(k), ', ') FROM unnest(have) k));
    END LOOP;
END $$;
-- +goose StatementEnd
