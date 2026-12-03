-- 服务第二批 (docs/SERVICE_DESIGN.md §12 第二批, docs/BOOKING_DESIGN.md §9,
-- §10, §13): guests who come in without a booking take a number for a
-- service and someone or anyone; the person who gets a guest nobody asked
-- for is picked by the store's rotation (轮钟); a guest with a booking scans
-- the door's code to say they are here; profile cards and questionnaires
-- (a person, a pet, a car) and a record of each service with its photos;
-- stars for the person who served; licences a country asks of some kinds
-- of store.

-- +goose Up

-- ---- the line for a service (§9.1) ----
-- A number for a service has no table group: it has the service, who the
-- guest waits for (NULL = anyone), whether a woman or a man, and later who
-- it was called to and the service order opened for it.
ALTER TABLE queue_tickets ALTER COLUMN group_id DROP NOT NULL,
    ADD COLUMN item_id         BIGINT REFERENCES menu_items(id),
    ADD COLUMN want_staff_id   BIGINT REFERENCES service_staff(id) ON DELETE SET NULL,
    ADD COLUMN gender          TEXT NOT NULL DEFAULT '' CHECK (gender IN ('', 'f', 'm')),
    ADD COLUMN called_staff_id BIGINT REFERENCES service_staff(id) ON DELETE SET NULL,
    ADD COLUMN order_id        BIGINT REFERENCES orders(id),
    ADD CONSTRAINT queue_tickets_mode CHECK ((group_id IS NULL) = (item_id IS NOT NULL));
CREATE INDEX queue_tickets_order ON queue_tickets (order_id) WHERE order_id IS NOT NULL;

ALTER TABLE queue_screens DROP CONSTRAINT queue_screens_mode_check,
    ADD CONSTRAINT queue_screens_mode_check CHECK (mode IN ('tea', 'restaurant', 'service'));

-- ---- the rotation (§5.7) ----
-- Someone passed over for a guest, and why (on a break, eating): a month's
-- count per person is on the board.
CREATE TABLE rotation_skips (
    id         BIGSERIAL PRIMARY KEY,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    staff_id   BIGINT NOT NULL REFERENCES service_staff(id) ON DELETE CASCADE,
    reason     TEXT NOT NULL CHECK (length(reason) BETWEEN 1 AND 60),
    -- the guest it was for: the board suggests someone else for them
    ticket_id     BIGINT REFERENCES queue_tickets(id) ON DELETE SET NULL,
    order_item_id BIGINT REFERENCES order_items(id) ON DELETE SET NULL,
    created_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX rotation_skips_branch ON rotation_skips (branch_id, created_at);

-- ---- profile cards and questionnaires (§5.8) ----
-- The store's questions for a person, a pet or a car; every change is a new
-- version, and the versions are kept with the answers given to them.
CREATE TABLE profile_forms (
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    subject    TEXT NOT NULL CHECK (subject IN ('person', 'pet', 'car')),
    version    INT NOT NULL CHECK (version >= 1),
    questions  JSONB NOT NULL DEFAULT '[]',
    -- what the guest agrees to ("已告知禁忌"), empty for nothing to agree to
    consent    TEXT NOT NULL DEFAULT '' CHECK (length(consent) <= 1000),
    -- the guest is asked to fill it in after booking
    ask        BOOLEAN NOT NULL DEFAULT true,
    created_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, subject, version)
);

-- A card: one person, pet or car of a guest (known by phone at a store),
-- with the answers. Only the store reads it; the guest can read and delete
-- their own; it never goes to the message assistant.
CREATE TABLE profile_cards (
    id           BIGSERIAL PRIMARY KEY,
    branch_id    BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    phone        TEXT NOT NULL CHECK (phone <> ''),
    subject      TEXT NOT NULL CHECK (subject IN ('person', 'pet', 'car')),
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 30),
    form_version INT NOT NULL,
    answers      JSONB NOT NULL DEFAULT '{}',
    -- the answers that need care ("孕期"), for the person serving
    alerts       TEXT[] NOT NULL DEFAULT '{}',
    -- the first date answer that runs out (a vaccine), NULL for none
    expires_on   DATE,
    consent_at   TIMESTAMPTZ,
    filled_by    TEXT NOT NULL CHECK (filled_by IN ('customer', 'staff')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (branch_id, subject, form_version) REFERENCES profile_forms(branch_id, subject, version)
);
CREATE INDEX profile_cards_phone ON profile_cards (branch_id, phone);

-- which card a service line is for ("给哪只 / 哪辆")
ALTER TABLE order_items ADD COLUMN card_id BIGINT REFERENCES profile_cards(id) ON DELETE SET NULL;
-- the guest said a parent or guardian comes with anyone under age
ALTER TABLE orders ADD COLUMN svc_minors BOOLEAN NOT NULL DEFAULT false;

-- ---- the record of a service (docs/BOOKING_DESIGN.md §10.1) ----
-- What was done (the colour and how long it stayed) and photos before and
-- after, for the next time. The store's alone: the guest never sees it.
CREATE TABLE service_records (
    id            BIGSERIAL PRIMARY KEY,
    branch_id     BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    order_item_id BIGINT NOT NULL UNIQUE REFERENCES order_items(id) ON DELETE CASCADE,
    phone         TEXT NOT NULL DEFAULT '',
    staff_id      BIGINT REFERENCES service_staff(id) ON DELETE SET NULL,
    note          TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 500),
    -- photos are taken only once staff ticked that the guest agreed
    photo_consent BOOLEAN NOT NULL DEFAULT false,
    created_by    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX service_records_phone ON service_records (branch_id, phone, created_at DESC);
CREATE TABLE service_record_photos (
    id         BIGSERIAL PRIMARY KEY,
    record_id  BIGINT NOT NULL REFERENCES service_records(id) ON DELETE CASCADE,
    stage      TEXT NOT NULL DEFAULT 'before' CHECK (stage IN ('before', 'after')),
    image      BYTEA,
    object     TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((image IS NULL) <> (object IS NULL))
);
CREATE INDEX service_record_photos_record ON service_record_photos (record_id, id);

-- ---- stars for the person (docs/BOOKING_DESIGN.md §10.3) ----
-- A service order is reviewed without the food's taste and packaging.
ALTER TABLE reviews ALTER COLUMN taste DROP NOT NULL, ALTER COLUMN packaging DROP NOT NULL;
CREATE TABLE review_staff (
    review_id BIGINT NOT NULL REFERENCES reviews(id) ON DELETE CASCADE,
    staff_id  BIGINT NOT NULL REFERENCES service_staff(id) ON DELETE CASCADE,
    stars     SMALLINT NOT NULL CHECK (stars BETWEEN 1 AND 5),
    PRIMARY KEY (review_id, staff_id)
);
CREATE INDEX review_staff_staff ON review_staff (staff_id);

-- ---- licences and the rules of a country (docs/SERVICE_DESIGN.md §9) ----
-- What a country asks of a kind of service store (off until the platform
-- sets it): the licence's fields, a photo of it, and the hours such a store
-- may open. Until the platform checked a store's licence, the store is not
-- in the marketplace nor the plaza; its own page still takes bookings.
CREATE TABLE licence_rules (
    id           BIGSERIAL PRIMARY KEY,
    country_code TEXT NOT NULL CHECK (country_code ~ '^[A-Z]{2}$'),
    industry     TEXT NOT NULL,
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    name_en      TEXT NOT NULL DEFAULT '' CHECK (length(name_en) <= 100),
    -- [{"key": "number", "label": "执照号", "label_en": "Licence number"}]
    fields       JSONB NOT NULL DEFAULT '[]',
    photo        BOOLEAN NOT NULL DEFAULT false,
    -- the earliest opening and the latest closing, minutes of the day
    open_from    INT CHECK (open_from BETWEEN 0 AND 1440),
    open_to      INT CHECK (open_to BETWEEN 0 AND 1440),
    active       BOOLEAN NOT NULL DEFAULT true,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (country_code, industry)
);

CREATE TABLE branch_licences (
    id           BIGSERIAL PRIMARY KEY,
    branch_id    BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    rule_id      BIGINT NOT NULL REFERENCES licence_rules(id) ON DELETE CASCADE,
    answers      JSONB NOT NULL DEFAULT '{}',
    photo_image  BYTEA,
    photo_object TEXT,
    status       TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'verified', 'rejected')),
    note         TEXT NOT NULL DEFAULT '' CHECK (length(note) <= 300),
    submitted_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    submitted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    reviewed_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    reviewed_at  TIMESTAMPTZ,
    UNIQUE (branch_id, rule_id)
);
CREATE INDEX branch_licences_pending ON branch_licences (submitted_at) WHERE status = 'pending';

-- a person's certificates (TESDA NC II): "持证" on the store's page
ALTER TABLE service_staff ADD COLUMN certs TEXT[] NOT NULL DEFAULT '{}' CHECK (cardinality(certs) <= 5);

-- +goose Down
ALTER TABLE service_staff DROP COLUMN certs;
DROP TABLE branch_licences;
DROP TABLE licence_rules;
DROP TABLE review_staff;
DELETE FROM reviews WHERE taste IS NULL OR packaging IS NULL;
ALTER TABLE reviews ALTER COLUMN taste SET NOT NULL, ALTER COLUMN packaging SET NOT NULL;
DROP TABLE service_record_photos;
DROP TABLE service_records;
ALTER TABLE orders DROP COLUMN svc_minors;
ALTER TABLE order_items DROP COLUMN card_id;
DROP TABLE profile_cards;
DROP TABLE profile_forms;
DROP TABLE rotation_skips;
DELETE FROM queue_screens WHERE mode = 'service';
ALTER TABLE queue_screens DROP CONSTRAINT queue_screens_mode_check,
    ADD CONSTRAINT queue_screens_mode_check CHECK (mode IN ('tea', 'restaurant'));
DELETE FROM queue_tickets WHERE group_id IS NULL;
DROP INDEX queue_tickets_order;
ALTER TABLE queue_tickets DROP CONSTRAINT queue_tickets_mode,
    DROP COLUMN order_id, DROP COLUMN called_staff_id, DROP COLUMN gender, DROP COLUMN want_staff_id, DROP COLUMN item_id;
ALTER TABLE queue_tickets ALTER COLUMN group_id SET NOT NULL;
