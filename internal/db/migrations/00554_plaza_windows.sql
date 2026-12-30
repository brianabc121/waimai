-- 广场提速第一批下（docs/PLAZA_PERF_DESIGN.md PF3、PF4、PF6）

-- +goose Up
-- How far the posts of a city lie: the box around the points of all of them.
-- It only grows. The posts in a circle are looked for in the cities whose
-- box touches it, each by its own index, the newest first (PF3).
CREATE TABLE plaza_spans (
    plaza_id BIGINT PRIMARY KEY REFERENCES plazas(id) ON DELETE CASCADE,
    lat_min  DOUBLE PRECISION NOT NULL,
    lat_max  DOUBLE PRECISION NOT NULL,
    lng_min  DOUBLE PRECISION NOT NULL,
    lng_max  DOUBLE PRECISION NOT NULL
);
INSERT INTO plaza_spans (plaza_id, lat_min, lat_max, lng_min, lng_max)
    SELECT plaza_id, min(lat), max(lat), min(lng), max(lng) FROM posts
    WHERE plaza_id IS NOT NULL AND lat IS NOT NULL AND lng IS NOT NULL GROUP BY plaza_id;

-- +goose StatementBegin
CREATE FUNCTION posts_plaza_span() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.plaza_id IS NULL OR NEW.lat IS NULL OR NEW.lng IS NULL THEN
        RETURN NULL;
    END IF;
    -- looked at first: nearly every post is in the box already, and then the
    -- city's line is not locked
    IF EXISTS (SELECT 1 FROM plaza_spans s WHERE s.plaza_id = NEW.plaza_id
            AND NEW.lat BETWEEN s.lat_min AND s.lat_max AND NEW.lng BETWEEN s.lng_min AND s.lng_max) THEN
        RETURN NULL;
    END IF;
    INSERT INTO plaza_spans AS s (plaza_id, lat_min, lat_max, lng_min, lng_max)
        VALUES (NEW.plaza_id, NEW.lat, NEW.lat, NEW.lng, NEW.lng)
        ON CONFLICT (plaza_id) DO UPDATE SET lat_min = least(s.lat_min, EXCLUDED.lat_min), lat_max = greatest(s.lat_max, EXCLUDED.lat_max),
            lng_min = least(s.lng_min, EXCLUDED.lng_min), lng_max = greatest(s.lng_max, EXCLUDED.lng_max);
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER posts_plaza_span AFTER INSERT OR UPDATE OF plaza_id, lat, lng ON posts FOR EACH ROW EXECUTE FUNCTION posts_plaza_span();

-- Lists worked out with the heat and shared by every reader: of each city
-- its best posts of two weeks (kind good). What a reader may see of them is
-- asked as they are read (PF4).
CREATE TABLE plaza_picks (
    kind     TEXT NOT NULL CHECK (kind IN ('good')),
    plaza_id BIGINT NOT NULL REFERENCES plazas(id) ON DELETE CASCADE,
    post_id  BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    PRIMARY KEY (kind, plaza_id, post_id)
);
CREATE INDEX plaza_picks_post ON plaza_picks (post_id);

-- The posts something happened to since their heat was last worked out, a
-- line for each time (PF6): the heat's run every five minutes takes them
-- all and works out those alone, and once an hour every post, which makes up
-- for whatever is not marked here. No key and no index: a mark waits for
-- nobody and is seen at the very moment what it stands for is. Unlogged: a
-- crash empties it, and the next full run has it all.
CREATE UNLOGGED TABLE post_dirty (post_id BIGINT NOT NULL);

-- the first time of the day somebody opened a post, read it or passed it
-- on; that it was met counts while the post is on trial (RC28)
-- +goose StatementBegin
CREATE FUNCTION post_dirty_seen() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO post_dirty (post_id)
        SELECT DISTINCT n.post_id FROM made n WHERE n.kind IN ('open', 'read', 'share')
            OR (n.kind = 'view' AND EXISTS (SELECT 1 FROM posts p WHERE p.id = n.post_id AND p.trial_seen IS NULL AND p.publish_at > now() - interval '7 days'));
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER post_seen_dirty AFTER INSERT ON post_seen REFERENCING NEW TABLE AS made FOR EACH STATEMENT EXECUTE FUNCTION post_dirty_seen();

-- one line of a table with the post's number in the column named
-- +goose StatementBegin
CREATE FUNCTION post_dirty_mark() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    r JSONB := to_jsonb(CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END);
BEGIN
    INSERT INTO post_dirty (post_id) VALUES ((r->>TG_ARGV[0])::bigint);
    RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER post_likes_dirty AFTER INSERT OR DELETE ON post_likes FOR EACH ROW EXECUTE FUNCTION post_dirty_mark('post_id');
CREATE TRIGGER post_saves_dirty AFTER INSERT OR DELETE ON post_saves FOR EACH ROW EXECUTE FUNCTION post_dirty_mark('post_id');
CREATE TRIGGER post_comments_dirty AFTER INSERT OR DELETE ON post_comments FOR EACH ROW EXECUTE FUNCTION post_dirty_mark('post_id');
CREATE TRIGGER post_comments_dirty_state AFTER UPDATE OF status, store_folded_at ON post_comments FOR EACH ROW
    WHEN (OLD.status <> NEW.status OR OLD.store_folded_at IS DISTINCT FROM NEW.store_folded_at) EXECUTE FUNCTION post_dirty_mark('post_id');
CREATE TRIGGER post_feedback_dirty AFTER INSERT OR DELETE ON post_feedback FOR EACH ROW EXECUTE FUNCTION post_dirty_mark('post_id');
CREATE TRIGGER customer_follows_dirty AFTER INSERT ON customer_follows FOR EACH ROW
    WHEN (NEW.src_post_id IS NOT NULL) EXECUTE FUNCTION post_dirty_mark('src_post_id');
CREATE TRIGGER customer_follows_dirty_gone AFTER DELETE ON customer_follows FOR EACH ROW
    WHEN (OLD.src_post_id IS NOT NULL) EXECUTE FUNCTION post_dirty_mark('src_post_id');
CREATE TRIGGER customer_favorites_dirty AFTER INSERT ON customer_favorites FOR EACH ROW
    WHEN (NEW.src_post_id IS NOT NULL) EXECUTE FUNCTION post_dirty_mark('src_post_id');
CREATE TRIGGER customer_favorites_dirty_gone AFTER DELETE ON customer_favorites FOR EACH ROW
    WHEN (OLD.src_post_id IS NOT NULL) EXECUTE FUNCTION post_dirty_mark('src_post_id');
CREATE TRIGGER content_reports_dirty AFTER INSERT ON content_reports FOR EACH ROW
    WHEN (NEW.target_kind = 'post') EXECUTE FUNCTION post_dirty_mark('target_id');
CREATE TRIGGER content_reports_dirty_state AFTER UPDATE OF outcome ON content_reports FOR EACH ROW
    WHEN (NEW.target_kind = 'post' AND OLD.outcome <> NEW.outcome) EXECUTE FUNCTION post_dirty_mark('target_id');
-- a post that comes out, is taken down, sent to another city or said to be
-- about something else
CREATE TRIGGER posts_dirty AFTER INSERT ON posts FOR EACH ROW WHEN (NEW.plaza = 'in') EXECUTE FUNCTION post_dirty_mark('id');
CREATE TRIGGER posts_dirty_state AFTER UPDATE OF status, plaza, plaza_id, publish_at, travel, body, audience ON posts FOR EACH ROW
    WHEN (OLD.status <> NEW.status OR OLD.plaza <> NEW.plaza OR OLD.plaza_id IS DISTINCT FROM NEW.plaza_id OR OLD.publish_at IS DISTINCT FROM NEW.publish_at
        OR OLD.travel <> NEW.travel OR OLD.body <> NEW.body OR OLD.audience <> NEW.audience) EXECUTE FUNCTION post_dirty_mark('id');
-- those whose reach ends at a time
CREATE INDEX posts_reach_until ON posts (reach_until) WHERE reach_until IS NOT NULL;

-- +goose Down
DROP INDEX posts_reach_until;
DROP TRIGGER posts_dirty_state ON posts;
DROP TRIGGER posts_dirty ON posts;
DROP TRIGGER content_reports_dirty_state ON content_reports;
DROP TRIGGER content_reports_dirty ON content_reports;
DROP TRIGGER customer_favorites_dirty_gone ON customer_favorites;
DROP TRIGGER customer_favorites_dirty ON customer_favorites;
DROP TRIGGER customer_follows_dirty_gone ON customer_follows;
DROP TRIGGER customer_follows_dirty ON customer_follows;
DROP TRIGGER post_feedback_dirty ON post_feedback;
DROP TRIGGER post_comments_dirty_state ON post_comments;
DROP TRIGGER post_comments_dirty ON post_comments;
DROP TRIGGER post_saves_dirty ON post_saves;
DROP TRIGGER post_likes_dirty ON post_likes;
DROP TRIGGER post_seen_dirty ON post_seen;
DROP FUNCTION post_dirty_mark();
DROP FUNCTION post_dirty_seen();
DROP TABLE post_dirty;
DROP TABLE plaza_picks;
DROP TRIGGER posts_plaza_span ON posts;
DROP FUNCTION posts_plaza_span();
DROP TABLE plaza_spans;
