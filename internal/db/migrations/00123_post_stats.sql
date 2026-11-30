-- What posts bring (docs/FEED_PLAZA_DESIGN.md, third part, §5.3, §15):
-- who saw a post, opened it or went from it to the store, counted once a
-- person a day; the stores a signed-in customer came near through a post,
-- for a day; the finished orders that followed within 24 hours, each given
-- to the last post the customer touched. Only read from the orders: nothing
-- of an order changes.

-- +goose Up

-- Once a person (customer, or device when not signed in) a day: the raw
-- marks behind the daily counts, kept a week.
CREATE TABLE post_seen (
    post_id BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    kind    TEXT NOT NULL CHECK (kind IN ('view', 'open', 'enter')),
    who     TEXT NOT NULL,
    day     DATE NOT NULL,
    PRIMARY KEY (post_id, kind, who, day)
);
CREATE INDEX post_seen_day ON post_seen (day);

-- A post's day: people who saw it, opened it, went to the store from it;
-- pz_ the part of them in the plaza (or a person's page) rather than the
-- store's own page.
CREATE TABLE post_stats_daily (
    post_id   BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    day       DATE NOT NULL,
    views     INT NOT NULL DEFAULT 0,
    opens     INT NOT NULL DEFAULT 0,
    enters    INT NOT NULL DEFAULT 0,
    pz_views  INT NOT NULL DEFAULT 0,
    pz_opens  INT NOT NULL DEFAULT 0,
    pz_enters INT NOT NULL DEFAULT 0,
    PRIMARY KEY (post_id, day)
);
CREATE INDEX post_stats_daily_day ON post_stats_daily (day);

-- A signed-in customer came near a brand through a post (saw it, opened it,
-- went to the store from it): the first time each day. brand_id is the
-- post's brand, or the store a customer's post tagged. Kept a week.
CREATE TABLE post_touches (
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    post_id     BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    day         DATE NOT NULL,
    brand_id    BIGINT NOT NULL,
    at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    plaza       BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (customer_id, post_id, day)
);
CREATE INDEX post_touches_brand ON post_touches (customer_id, brand_id, at);
CREATE INDEX post_touches_at ON post_touches (at);

-- A finished order and the post it followed: the customer touched it within
-- the 24 hours before ordering from that brand; the last such post.
CREATE TABLE post_orders (
    order_id     BIGINT PRIMARY KEY REFERENCES orders(id) ON DELETE CASCADE,
    post_id      BIGINT NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    plaza        BOOLEAN NOT NULL,
    completed_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX post_orders_post ON post_orders (post_id);
CREATE INDEX post_orders_completed ON post_orders (completed_at);

-- How far the orders were looked at: those finished up to done_until.
CREATE TABLE post_attribution (
    id         BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    done_until TIMESTAMPTZ NOT NULL
);
INSERT INTO post_attribution (done_until) VALUES (now());

-- "帮我写" (Q20): how many times a store asked today, for the daily cap.
CREATE TABLE post_writes (
    branch_id BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    day       DATE NOT NULL,
    n         INT NOT NULL,
    PRIMARY KEY (branch_id, day)
);

-- +goose Down
DROP TABLE post_writes;
DROP TABLE post_attribution;
DROP TABLE post_orders;
DROP TABLE post_touches;
DROP TABLE post_stats_daily;
DROP TABLE post_seen;
