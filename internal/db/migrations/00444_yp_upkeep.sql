-- +goose Up
-- 黄页第二批② (docs/YELLOW_PAGES_DESIGN.md HY33–HY36, HY39–HY43, HY58):
-- keeping the entries true. People say what is wrong with one (报错); three
-- saying it no longer answers, closed or moved hang a yellow bar its keeper
-- has some days to take down (还在营业); every half year its keeper is asked
-- whether it is still there; the owner of a shop someone else listed claims
-- it with a code to its number, or, the number changed, through the
-- platform; one whose private number was listed has it hidden at once.
-- Still no money (§16.7).

ALTER TABLE yp_entries
    -- the yellow bar hangs until then (HY33), for that reason
    ADD COLUMN flag_until  TIMESTAMPTZ,
    ADD COLUMN flag_reason TEXT NOT NULL DEFAULT '' CHECK (flag_reason IN ('', 'dead_number', 'closed', 'moved')),
    -- when its keeper was last asked 还在营业吗 (HY35)
    ADD COLUMN asked_at    TIMESTAMPTZ,
    -- its numbers hidden while the platform looks at a complaint (HY34)
    ADD COLUMN held_at     TIMESTAMPTZ;

-- what someone said is wrong with an entry (HY33): its keeper reads it, not
-- who said it; a better address or hours may come with it, to take in one tap
CREATE TABLE yp_flags (
    id          BIGSERIAL PRIMARY KEY,
    entry_id    BIGINT NOT NULL REFERENCES yp_entries(id) ON DELETE CASCADE,
    customer_id BIGINT REFERENCES customers(id) ON DELETE SET NULL,
    reason      TEXT NOT NULL CHECK (reason IN ('dead_number', 'closed', 'moved', 'wrong_address', 'wrong_hours', 'duplicate', 'other')),
    note        TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    fix         JSONB NOT NULL DEFAULT '{}',
    status      TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'done', 'ignored')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    closed_at   TIMESTAMPTZ
);
CREATE INDEX yp_flags_entry ON yp_flags (entry_id, created_at) WHERE status = 'open';
CREATE INDEX yp_flags_customer ON yp_flags (customer_id, created_at);

-- a claim the platform looks at (HY40, HY43, HY58): the number changed or
-- takes no text (photos, sent through 平台客服), or one saying the shop
-- someone else claimed is theirs (appeal); 'code': claimed with a code to
-- its number, kept to show beside an appeal
CREATE TABLE yp_claims (
    id          BIGSERIAL PRIMARY KEY,
    entry_id    BIGINT NOT NULL REFERENCES yp_entries(id) ON DELETE CASCADE,
    customer_id BIGINT NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('code', 'photos', 'appeal')),
    role        TEXT NOT NULL CHECK (role IN ('owner', 'manager')),
    phone       TEXT NOT NULL DEFAULT '',
    note        TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 500),
    status      TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'gone')),
    why         TEXT NOT NULL DEFAULT '' CHECK (char_length(why) <= 200),
    decided_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    decided_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX yp_claims_pending ON yp_claims (entry_id, customer_id) WHERE status = 'pending';
CREATE INDEX yp_claims_queue ON yp_claims (created_at) WHERE status = 'pending';
CREATE INDEX yp_claims_entry ON yp_claims (entry_id, created_at);

-- 这是我的私人号码，我没登过 (HY34): proved with a code to the number
CREATE TABLE yp_number_complaints (
    id          BIGSERIAL PRIMARY KEY,
    entry_id    BIGINT NOT NULL REFERENCES yp_entries(id) ON DELETE CASCADE,
    customer_id BIGINT REFERENCES customers(id) ON DELETE SET NULL,
    phone       TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'upheld', 'rejected')),
    why         TEXT NOT NULL DEFAULT '' CHECK (char_length(why) <= 200),
    decided_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    decided_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX yp_numbers_open ON yp_number_complaints (entry_id, phone) WHERE status = 'open';

-- +goose Down
DROP TABLE yp_number_complaints;
DROP TABLE yp_claims;
DROP TABLE yp_flags;
ALTER TABLE yp_entries DROP COLUMN held_at, DROP COLUMN asked_at, DROP COLUMN flag_reason, DROP COLUMN flag_until;
