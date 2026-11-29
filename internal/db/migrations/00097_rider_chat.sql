-- +goose Up
-- A customer and the rider who carries their order write to each other
-- (docs/RIDER_CHAT_DESIGN.md). One conversation per order. It opens when a
-- rider is assigned and closes a while (3 hours unless the platform set
-- another time) after the delivery ended; after that both sides only read.
--
-- The conversation follows the delivery task by itself (the trigger below),
-- so every place that assigns, reassigns, delivers, fails or cancels keeps it
-- right without knowing about it.
CREATE TABLE rider_threads (
    order_id         BIGINT PRIMARY KEY REFERENCES orders(id) ON DELETE CASCADE,
    branch_id        BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    customer_id      BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    -- the rider who has the order now; earlier ones are in rider_thread_riders
    rider_id         BIGINT NOT NULL REFERENCES users(id),
    opened_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- when the delivery ended (delivered, failed or cancelled); NULL while under way
    ended_at         TIMESTAMPTZ,
    -- what people wrote, not the notes the system adds
    msg_count        INT NOT NULL DEFAULT 0,
    last_kind        TEXT NOT NULL DEFAULT '',
    last_text        TEXT NOT NULL DEFAULT '',
    last_sender      TEXT NOT NULL DEFAULT '',
    last_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    customer_unread  INT NOT NULL DEFAULT 0,
    rider_unread     INT NOT NULL DEFAULT 0,
    -- the other side shows "read" on messages up to these
    customer_read_id BIGINT NOT NULL DEFAULT 0,
    rider_read_id    BIGINT NOT NULL DEFAULT 0,
    -- one side no longer takes messages or calls from the other on this order
    customer_blocked_at TIMESTAMPTZ,
    rider_blocked_at    TIMESTAMPTZ,
    -- the customer was texted about an unread message: once per order
    sms_sent         BOOLEAN NOT NULL DEFAULT false
);
CREATE INDEX rider_threads_customer_idx ON rider_threads (customer_id, last_at DESC);
CREATE INDEX rider_threads_branch_idx ON rider_threads (branch_id, last_at DESC);
CREATE INDEX rider_threads_rider_idx ON rider_threads (rider_id, last_at DESC);
CREATE INDEX rider_threads_last_idx ON rider_threads (last_at DESC);

-- Every rider who had the order. One who was replaced still reads what was
-- written until then.
CREATE TABLE rider_thread_riders (
    order_id  BIGINT NOT NULL REFERENCES rider_threads(order_id) ON DELETE CASCADE,
    rider_id  BIGINT NOT NULL REFERENCES users(id),
    joined_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    left_at   TIMESTAMPTZ,
    PRIMARY KEY (order_id, rider_id)
);
CREATE INDEX rider_thread_riders_rider_idx ON rider_thread_riders (rider_id);

CREATE TABLE rider_messages (
    id        BIGSERIAL PRIMARY KEY,
    order_id  BIGINT NOT NULL REFERENCES rider_threads(order_id) ON DELETE CASCADE,
    sender    TEXT NOT NULL CHECK (sender IN ('customer','rider','system')),
    rider_id  BIGINT REFERENCES users(id),
    -- text: body is what was typed. quick: body is the code of a ready-made
    -- sentence, shown in each reader's language. image, voice, video: token
    -- names the file. call: body is how it ended, sec how long it was.
    -- event: body is the code of a note by the system.
    kind      TEXT NOT NULL CHECK (kind IN ('text','quick','image','voice','video','call','event')),
    body      TEXT NOT NULL DEFAULT '',
    token     TEXT NOT NULL DEFAULT '',
    sec       INT NOT NULL DEFAULT 0,
    -- the language a text was written in, and its translations by language
    lang      TEXT NOT NULL DEFAULT '',
    tr        JSONB NOT NULL DEFAULT '{}',
    -- the sending page's own id of the message: sending twice changes nothing
    client_id TEXT NOT NULL DEFAULT '',
    sent_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX rider_messages_order_idx ON rider_messages (order_id, id);
CREATE UNIQUE INDEX rider_messages_client_idx ON rider_messages (order_id, sender, client_id) WHERE client_id <> '';
CREATE INDEX rider_messages_age_idx ON rider_messages (sent_at);

-- Pictures, voice messages and short videos of the conversations. The token
-- in the address is the permission, as with the store chat's pictures.
CREATE TABLE rider_media (
    token      TEXT PRIMARY KEY,
    order_id   BIGINT NOT NULL REFERENCES rider_threads(order_id) ON DELETE CASCADE,
    sender     TEXT NOT NULL CHECK (sender IN ('customer','rider')),
    kind       TEXT NOT NULL CHECK (kind IN ('image','voice','video')),
    mime       TEXT NOT NULL,
    size       INT NOT NULL,
    sec        INT NOT NULL DEFAULT 0,
    content    BYTEA NOT NULL,
    poster     BYTEA,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX rider_media_order_idx ON rider_media (order_id, sender, kind, created_at);
CREATE INDEX rider_media_age_idx ON rider_media (kind, created_at);

-- +goose StatementBegin
CREATE FUNCTION rider_thread_sync() RETURNS trigger AS $$
DECLARE
    o RECORD;
    was BIGINT;
BEGIN
    SELECT branch_id, customer_id, order_type INTO o FROM orders WHERE id = NEW.order_id;
    -- only orders a signed-in customer placed themselves have someone to write to
    IF o.customer_id IS NULL OR o.order_type NOT IN ('web','mall') THEN
        RETURN NEW;
    END IF;
    IF NEW.status IN ('assigned','picked_up','arrived') THEN
        SELECT rider_id INTO was FROM rider_threads WHERE order_id = NEW.order_id FOR UPDATE;
        IF NOT FOUND THEN
            INSERT INTO rider_threads (order_id, branch_id, customer_id, rider_id)
                VALUES (NEW.order_id, o.branch_id, o.customer_id, NEW.rider_id);
        ELSIF was <> NEW.rider_id THEN
            UPDATE rider_thread_riders SET left_at = now() WHERE order_id = NEW.order_id AND rider_id = was AND left_at IS NULL;
            INSERT INTO rider_messages (order_id, sender, kind, body) VALUES (NEW.order_id, 'system', 'event', 'rider_changed');
            -- the new rider reads what was written but starts with nothing unread
            UPDATE rider_threads SET rider_id = NEW.rider_id, ended_at = NULL, rider_unread = 0, rider_blocked_at = NULL,
                    rider_read_id = (SELECT COALESCE(max(id), 0) FROM rider_messages WHERE order_id = NEW.order_id)
                WHERE order_id = NEW.order_id;
        ELSE
            UPDATE rider_threads SET ended_at = NULL WHERE order_id = NEW.order_id AND ended_at IS NOT NULL;
        END IF;
        INSERT INTO rider_thread_riders (order_id, rider_id) VALUES (NEW.order_id, NEW.rider_id)
            ON CONFLICT (order_id, rider_id) DO UPDATE SET left_at = NULL;
    ELSE
        UPDATE rider_threads SET ended_at = now() WHERE order_id = NEW.order_id AND ended_at IS NULL;
        IF FOUND THEN
            INSERT INTO rider_messages (order_id, sender, kind, body)
                VALUES (NEW.order_id, 'system', 'event', CASE WHEN NEW.status = 'delivered' THEN 'delivered' ELSE 'ended' END);
        END IF;
    END IF;
    RETURN NEW;
END
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER delivery_tasks_rider_thread AFTER INSERT OR UPDATE OF rider_id, status ON delivery_tasks
    FOR EACH ROW EXECUTE FUNCTION rider_thread_sync();

-- Deliveries that are under way when this is installed get their conversation too.
INSERT INTO rider_threads (order_id, branch_id, customer_id, rider_id)
    SELECT t.order_id, o.branch_id, o.customer_id, t.rider_id FROM delivery_tasks t JOIN orders o ON o.id = t.order_id
    WHERE t.status IN ('assigned','picked_up','arrived') AND o.customer_id IS NOT NULL AND o.order_type IN ('web','mall');
INSERT INTO rider_thread_riders (order_id, rider_id) SELECT order_id, rider_id FROM rider_threads;

-- +goose Down
DROP TRIGGER delivery_tasks_rider_thread ON delivery_tasks;
DROP FUNCTION rider_thread_sync();
DROP TABLE rider_media;
DROP TABLE rider_messages;
DROP TABLE rider_thread_riders;
DROP TABLE rider_threads;
