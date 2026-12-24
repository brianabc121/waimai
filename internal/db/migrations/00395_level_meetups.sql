-- +goose Up
-- 用户等级：接上“活动”这一类和“动态上热门”（docs/USER_LEVEL_DESIGN.md
-- DJ7–DJ9、DJ16，第 22.6 节）。活动召集的签到（00381）和广场热度的档位
-- （00368–00370）都有了，成长值可以从它们的表里读了。这里只加“谁要重算”
-- 的标记：和别的表一样，事情发生时只把人记进 level_dirty，每天计算时才算。

-- 签到、标“没来”、对“没来”的说明和平台的答复：这个人，和活动的发起人
-- +goose StatementBegin
CREATE FUNCTION meetup_people_level_mark() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    PERFORM level_mark(NEW.customer_id);
    PERFORM level_mark((SELECT customer_id FROM meetups WHERE id = NEW.meetup_id));
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER meetup_people_level_mark AFTER UPDATE OF arrived_at, noshow_at, noshow_state ON meetup_people FOR EACH ROW
    WHEN (OLD.arrived_at IS DISTINCT FROM NEW.arrived_at OR OLD.noshow_at IS DISTINCT FROM NEW.noshow_at
        OR OLD.noshow_state IS DISTINCT FROM NEW.noshow_state)
    EXECUTE FUNCTION meetup_people_level_mark();

-- 活动结束、取消、被平台下架：发起人，和签到过或被标“没来”的人
-- +goose StatementBegin
CREATE FUNCTION meetups_level_mark() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    PERFORM level_mark(NEW.customer_id);
    INSERT INTO level_dirty (customer_id)
        SELECT customer_id FROM meetup_people WHERE meetup_id = NEW.id AND (arrived_at IS NOT NULL OR noshow_at IS NOT NULL)
        ON CONFLICT DO NOTHING;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER meetups_level_mark AFTER UPDATE OF status ON meetups FOR EACH ROW
    WHEN (OLD.status IS DISTINCT FROM NEW.status)
    EXECUTE FUNCTION meetups_level_mark();

-- 动态的热度升了一档：作者
-- +goose StatementBegin
CREATE FUNCTION post_heat_level_mark() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    PERFORM level_mark((SELECT customer_id FROM posts WHERE id = NEW.post_id AND author = 'customer'));
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER post_heat_log_level_mark AFTER INSERT ON post_heat_log FOR EACH ROW
    WHEN (NEW.what = 'up')
    EXECUTE FUNCTION post_heat_level_mark();
-- 平台认定刷热度、标了可疑、点了“没问题”：作者
CREATE TRIGGER posts_level_mark_heat AFTER UPDATE OF heat_gamed_at, heat_flag, heat_flag_ok ON posts FOR EACH ROW
    WHEN (NEW.author = 'customer' AND (OLD.heat_gamed_at IS DISTINCT FROM NEW.heat_gamed_at
        OR OLD.heat_flag IS DISTINCT FROM NEW.heat_flag OR OLD.heat_flag_ok IS DISTINCT FROM NEW.heat_flag_ok))
    EXECUTE FUNCTION writer_level_mark();

-- 活动的三项以前因为没有签到一直关着，现在打开（保存过的规则里也是）；
-- 分值不动，平台仍然可以在后台关掉
UPDATE level_rules SET rules = jsonb_set(jsonb_set(jsonb_set(rules,
        '{acts,meetup_host,on}', 'true'), '{acts,meetup_join,on}', 'true'), '{acts,meetup_noshow,on}', 'true')
    WHERE rules #> '{acts,meetup_host}' IS NOT NULL AND rules #> '{acts,meetup_join}' IS NOT NULL
        AND rules #> '{acts,meetup_noshow}' IS NOT NULL;

-- 有签到或热门记录的人，第一次每天计算时都算一遍
INSERT INTO level_dirty (customer_id)
    SELECT customer_id FROM meetup_people WHERE arrived_at IS NOT NULL OR noshow_at IS NOT NULL
    UNION SELECT m.customer_id FROM meetups m WHERE m.customer_id IS NOT NULL AND m.status = 'done'
    UNION SELECT p.customer_id FROM post_heat_log l JOIN posts p ON p.id = l.post_id
        WHERE l.what = 'up' AND p.author = 'customer' AND p.customer_id IS NOT NULL
    ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM growth_facts WHERE kind IN ('meetup_host', 'meetup_join', 'meetup_noshow', 'post_hot');
UPDATE level_rules SET rules = jsonb_set(jsonb_set(jsonb_set(rules,
        '{acts,meetup_host,on}', 'false'), '{acts,meetup_join,on}', 'false'), '{acts,meetup_noshow,on}', 'false')
    WHERE rules #> '{acts,meetup_host}' IS NOT NULL AND rules #> '{acts,meetup_join}' IS NOT NULL
        AND rules #> '{acts,meetup_noshow}' IS NOT NULL;
DROP TRIGGER posts_level_mark_heat ON posts;
DROP TRIGGER post_heat_log_level_mark ON post_heat_log;
DROP FUNCTION post_heat_level_mark();
DROP TRIGGER meetups_level_mark ON meetups;
DROP FUNCTION meetups_level_mark();
DROP TRIGGER meetup_people_level_mark ON meetup_people;
DROP FUNCTION meetup_people_level_mark();
