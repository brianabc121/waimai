-- +goose Up
-- 用户等级（成长值）(docs/USER_LEVEL_DESIGN.md §14, rules DJ1–DJ41), the
-- first part: what a customer did is kept as facts, their 成长值 and level
-- are worked out from the facts by the platform's rules, once a day (DJ30).
-- 成长值 is not money: nothing here touches an order's amount or a balance.

-- the platform's rules (internal/levels.Rules); no row is the defaults
CREATE TABLE level_rules (
    id         INT PRIMARY KEY CHECK (id = 1),
    rules      JSONB NOT NULL,
    version    INT NOT NULL DEFAULT 1,
    updated_by BIGINT REFERENCES users(id),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- each time the rules were saved (§11.1 改动记录)
CREATE TABLE level_rule_log (
    id         BIGSERIAL PRIMARY KEY,
    version    INT NOT NULL,
    rules      JSONB NOT NULL,
    changes    JSONB NOT NULL DEFAULT '[]',
    by_admin   BIGINT REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- one thing a customer did (§14.1). Only the fact is kept, never its
-- points: they are worked out from the rules each time, so rules changed
-- later apply to everything (DJ32).
CREATE TABLE growth_facts (
    id          BIGSERIAL PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('order', 'first', 'review', 'meetup_host', 'meetup_join', 'meetup_noshow',
                    'gorder_host', 'gorder_join', 'post', 'likes', 'comment', 'post_hot', 'removed', 'strike', 'adjust')),
    -- what it is about: 'order:12', 'review:5', 'post:9', 'likes:2026-12-24', …
    ref         TEXT NOT NULL,
    at          TIMESTAMPTZ NOT NULL,
    -- an order: paid less refunded, as the order has it (read, never written back)
    amount      BIGINT NOT NULL DEFAULT 0,
    currency    TEXT NOT NULL DEFAULT '',
    -- a review's characters; people who liked, signed in, ordered along; an adjustment's points
    n           INT NOT NULL DEFAULT 0,
    branch_id   BIGINT REFERENCES branches(id) ON DELETE SET NULL,
    -- an order staff placed for the customer's number; a post showing one's own order
    flag        BOOLEAN NOT NULL DEFAULT false,
    -- what the back office shows beside it: the store's name, a post's first words
    title       TEXT NOT NULL DEFAULT '',
    -- undone: refunded to nothing, deleted, taken down, one's own store's order
    voided_at   TIMESTAMPTZ,
    void_reason TEXT NOT NULL DEFAULT '',
    -- 确认刷分: the platform took it out (§12.7)
    struck_at   TIMESTAMPTZ,
    struck_by   BIGINT REFERENCES users(id),
    -- an adjustment: why (the platform's own), and the words the customer is told
    note        TEXT NOT NULL DEFAULT '',
    shown       TEXT NOT NULL DEFAULT '',
    by_admin    BIGINT REFERENCES users(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (customer_id, kind, ref)
);
CREATE INDEX growth_facts_customer_at ON growth_facts (customer_id, at DESC);
CREATE INDEX growth_facts_at ON growth_facts (at);
CREATE INDEX growth_facts_branch ON growth_facts (branch_id) WHERE kind = 'order';

-- a customer's 成长值 and level, as the last run worked them out
CREATE TABLE customer_levels (
    customer_id   BIGINT PRIMARY KEY REFERENCES customers(id) ON DELETE CASCADE,
    growth        INT NOT NULL DEFAULT 0,
    -- the five classes, what was over their limits, what was taken away
    scores        JSONB NOT NULL DEFAULT '{}',
    orders        INT NOT NULL DEFAULT 0,
    reviews       INT NOT NULL DEFAULT 0,
    -- the level the score reaches, and the level the customer has
    reach         INT NOT NULL DEFAULT 1,
    level         INT NOT NULL DEFAULT 1 CHECK (level >= 1),
    level_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- no going down before this (DJ31); told on this day that the next review takes a level
    hold_until    TIMESTAMPTZ NOT NULL DEFAULT now(),
    warn_at       TIMESTAMPTZ,
    reviewed_on   DATE,
    -- the top level reached, waiting for the platform (DJ30); confirmed, or refused until
    top_wait      BOOLEAN NOT NULL DEFAULT false,
    top_ok_at     TIMESTAMPTZ,
    top_no_at     TIMESTAMPTZ,
    -- 可疑 (§12.6): why, since when; "没问题" until
    suspect       TEXT[] NOT NULL DEFAULT '{}',
    suspect_at    TIMESTAMPTZ,
    suspect_ok_at TIMESTAMPTZ,
    -- 冻结 (DJ33): "infinity" is for good
    frozen_until  TIMESTAMPTZ,
    frozen_reason TEXT NOT NULL DEFAULT '',
    -- 别人能看到我的等级 (DJ38)
    badge_on      BOOLEAN NOT NULL DEFAULT true,
    rules_version INT NOT NULL DEFAULT 0,
    computed_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX customer_levels_level ON customer_levels (level);
CREATE INDEX customer_levels_suspect ON customer_levels (suspect_at) WHERE suspect_at IS NOT NULL;
CREATE INDEX customer_levels_top ON customer_levels (customer_id) WHERE top_wait;
CREATE INDEX customer_levels_frozen ON customer_levels (frozen_until) WHERE frozen_until IS NOT NULL;

-- every time a level changed
CREATE TABLE level_changes (
    id          BIGSERIAL PRIMARY KEY,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    from_level  INT NOT NULL,
    to_level    INT NOT NULL,
    growth      INT NOT NULL,
    -- up (the day's run), review (the month's), spam (确认刷分), top (the platform confirmed the top level)
    reason      TEXT NOT NULL CHECK (reason IN ('up', 'review', 'spam', 'top')),
    by_admin    BIGINT REFERENCES users(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX level_changes_customer ON level_changes (customer_id, created_at DESC);

-- customers something changed for since they were last worked out. The
-- tables below only put the customer here, one small row; the day's run
-- reads what changed and does the sums (DJ30).
CREATE TABLE level_dirty (
    customer_id BIGINT PRIMARY KEY REFERENCES customers(id) ON DELETE CASCADE,
    at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX level_dirty_at ON level_dirty (at);
-- everyone who has a completed order already is worked out at the first run
INSERT INTO level_dirty (customer_id)
SELECT DISTINCT customer_id FROM orders
WHERE customer_id IS NOT NULL AND (fulfillment_status IN ('delivered', 'picked_up', 'dined') OR service_status = 'done');

-- the runs: one a day ('daily', its Manila day), the month's review after
-- the run of the 1st ('review'), and the platform's "现在重算" ('manual')
CREATE TABLE level_runs (
    id          BIGSERIAL PRIMARY KEY,
    kind        TEXT NOT NULL CHECK (kind IN ('daily', 'review', 'manual')),
    day         DATE NOT NULL,
    started_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at TIMESTAMPTZ,
    people      INT NOT NULL DEFAULT 0,
    ups         INT NOT NULL DEFAULT 0,
    downs       INT NOT NULL DEFAULT 0,
    warned      INT NOT NULL DEFAULT 0,
    by_admin    BIGINT REFERENCES users(id)
);
CREATE UNIQUE INDEX level_runs_day ON level_runs (kind, day) WHERE kind <> 'manual';

-- +goose StatementBegin
CREATE FUNCTION level_mark(cid BIGINT) RETURNS void LANGUAGE sql AS $f$
    INSERT INTO level_dirty (customer_id) SELECT cid WHERE cid IS NOT NULL ON CONFLICT DO NOTHING
$f$;
-- +goose StatementEnd

-- an order completed, or a completed order changed: its customer, and for
-- a group order everyone who put something in the cart
-- +goose StatementBegin
CREATE FUNCTION orders_level_mark() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    PERFORM level_mark(NEW.customer_id);
    IF TG_OP = 'UPDATE' AND OLD.customer_id IS DISTINCT FROM NEW.customer_id THEN
        PERFORM level_mark(OLD.customer_id);
    END IF;
    IF NEW.group_cart_id IS NOT NULL THEN
        INSERT INTO level_dirty (customer_id) SELECT customer_id FROM group_cart_payers WHERE cart_id = NEW.group_cart_id
            ON CONFLICT DO NOTHING;
    END IF;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER orders_level_mark_new AFTER INSERT ON orders FOR EACH ROW
    WHEN (NEW.fulfillment_status IN ('delivered', 'picked_up', 'dined') OR NEW.service_status = 'done')
    EXECUTE FUNCTION orders_level_mark();
CREATE TRIGGER orders_level_mark AFTER UPDATE ON orders FOR EACH ROW
    WHEN ((NEW.fulfillment_status IN ('delivered', 'picked_up', 'dined') OR NEW.service_status = 'done'
            OR OLD.fulfillment_status IN ('delivered', 'picked_up', 'dined') OR OLD.service_status = 'done')
        AND (NEW.fulfillment_status IS DISTINCT FROM OLD.fulfillment_status OR NEW.service_status IS DISTINCT FROM OLD.service_status
            OR NEW.total IS DISTINCT FROM OLD.total OR NEW.customer_id IS DISTINCT FROM OLD.customer_id
            OR NEW.completed_at IS DISTINCT FROM OLD.completed_at))
    EXECUTE FUNCTION orders_level_mark();

-- a refund, a review written, changed or deleted: the order's customer
-- +goose StatementBegin
CREATE FUNCTION order_level_mark() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE oid BIGINT;
BEGIN
    IF TG_OP = 'DELETE' THEN oid := OLD.order_id; ELSE oid := NEW.order_id; END IF;
    PERFORM level_mark((SELECT customer_id FROM orders WHERE id = oid));
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER order_refunds_level_mark AFTER INSERT OR UPDATE OF amount OR DELETE ON order_refunds
    FOR EACH ROW EXECUTE FUNCTION order_level_mark();
CREATE TRIGGER reviews_level_mark AFTER INSERT OR UPDATE OF comment OR DELETE ON reviews
    FOR EACH ROW EXECUTE FUNCTION order_level_mark();

-- a customer's post or comment written, shown, deleted or taken down
-- +goose StatementBegin
CREATE FUNCTION writer_level_mark() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    PERFORM level_mark(NEW.customer_id);
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER posts_level_mark_new AFTER INSERT ON posts FOR EACH ROW
    WHEN (NEW.customer_id IS NOT NULL) EXECUTE FUNCTION writer_level_mark();
CREATE TRIGGER posts_level_mark AFTER UPDATE OF status, held, plaza, publish_at, tag_order_id ON posts FOR EACH ROW
    WHEN (NEW.customer_id IS NOT NULL) EXECUTE FUNCTION writer_level_mark();
CREATE TRIGGER post_comments_level_mark_new AFTER INSERT ON post_comments FOR EACH ROW
    WHEN (NEW.customer_id IS NOT NULL) EXECUTE FUNCTION writer_level_mark();
CREATE TRIGGER post_comments_level_mark AFTER UPDATE OF status, held ON post_comments FOR EACH ROW
    WHEN (NEW.customer_id IS NOT NULL) EXECUTE FUNCTION writer_level_mark();

-- a like given or taken back: the customer who wrote the post
-- +goose StatementBegin
CREATE FUNCTION post_likes_level_mark() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE pid BIGINT;
BEGIN
    IF TG_OP = 'DELETE' THEN pid := OLD.post_id; ELSE pid := NEW.post_id; END IF;
    PERFORM level_mark((SELECT customer_id FROM posts WHERE id = pid AND author = 'customer'));
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER post_likes_level_mark AFTER INSERT OR DELETE ON post_likes
    FOR EACH ROW EXECUTE FUNCTION post_likes_level_mark();

-- a decision of the platform against a customer (DJ19): the community
-- counts them in community_profiles.strikes, with no row for each. One
-- more is a fact; one taken back on appeal undoes the latest.
-- +goose StatementBegin
CREATE FUNCTION strikes_level_fact() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF NEW.strikes > OLD.strikes THEN
        INSERT INTO growth_facts (customer_id, kind, ref, at)
            VALUES (NEW.customer_id, 'strike', 'strike:' || (extract(epoch FROM clock_timestamp()) * 1000000)::bigint, now())
            ON CONFLICT DO NOTHING;
    ELSIF NEW.strikes < OLD.strikes THEN
        UPDATE growth_facts SET voided_at = now(), void_reason = 'appeal'
            WHERE id = (SELECT id FROM growth_facts WHERE customer_id = NEW.customer_id AND kind = 'strike' AND voided_at IS NULL
                ORDER BY at DESC, id DESC LIMIT 1);
    END IF;
    PERFORM level_mark(NEW.customer_id);
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER community_profiles_level_fact AFTER UPDATE OF strikes ON community_profiles FOR EACH ROW
    WHEN (NEW.strikes IS DISTINCT FROM OLD.strikes) EXECUTE FUNCTION strikes_level_fact();

-- +goose Down
DROP TRIGGER community_profiles_level_fact ON community_profiles;
DROP FUNCTION strikes_level_fact();
DROP TRIGGER post_likes_level_mark ON post_likes;
DROP FUNCTION post_likes_level_mark();
DROP TRIGGER post_comments_level_mark ON post_comments;
DROP TRIGGER post_comments_level_mark_new ON post_comments;
DROP TRIGGER posts_level_mark ON posts;
DROP TRIGGER posts_level_mark_new ON posts;
DROP FUNCTION writer_level_mark();
DROP TRIGGER reviews_level_mark ON reviews;
DROP TRIGGER order_refunds_level_mark ON order_refunds;
DROP FUNCTION order_level_mark();
DROP TRIGGER orders_level_mark ON orders;
DROP TRIGGER orders_level_mark_new ON orders;
DROP FUNCTION orders_level_mark();
DROP FUNCTION level_mark(BIGINT);
DROP TABLE level_runs;
DROP TABLE level_dirty;
DROP TABLE level_changes;
DROP TABLE customer_levels;
DROP TABLE growth_facts;
DROP TABLE level_rule_log;
DROP TABLE level_rules;
