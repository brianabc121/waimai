-- +goose Up
-- Staff requests and discipline (docs/STAFF_REQUEST_DESIGN.md §8), the
-- fourth batch, first half: the store's rules, warnings and praise. Nothing
-- here is money: fines and bonuses, and what they put in the staff's
-- accounts, come with the second half (the kinds are named here already).

-- the merchant's rules (§8.1, §12): numbered across the merchant, written in
-- the store branch_id (translated as content store_rule.body and
-- store_rule.suggest), for every store or only those in branches
CREATE TABLE store_rules (
    id          BIGSERIAL PRIMARY KEY,
    merchant_id BIGINT NOT NULL REFERENCES merchants(id),
    branch_id   BIGINT NOT NULL REFERENCES branches(id),
    no          INT NOT NULL CHECK (no > 0),
    cat         TEXT NOT NULL CHECK (cat IN ('attendance', 'grooming', 'service', 'hygiene', 'cash', 'safety', 'other')),
    body        TEXT NOT NULL CHECK (length(body) BETWEEN 1 AND 500),
    -- what is usually done (§8.1), in words, and the level of warning it
    -- starts at
    suggest     TEXT NOT NULL DEFAULT '' CHECK (length(suggest) <= 120),
    level       TEXT NOT NULL DEFAULT '' CHECK (level IN ('', 'note', 'written', 'final')),
    branches    BIGINT[] NOT NULL DEFAULT '{}',
    -- moves when the wording changes: the staff read it again
    version     INT NOT NULL DEFAULT 1 CHECK (version > 0),
    changed_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    active      BOOLEAN NOT NULL DEFAULT true,
    created_by  BIGINT REFERENCES users(id),
    updated_by  BIGINT REFERENCES users(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (merchant_id, no)
);

-- who read which wording of a rule (§8.1)
CREATE TABLE store_rule_reads (
    rule_id BIGINT NOT NULL REFERENCES store_rules(id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    version INT NOT NULL,
    read_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (rule_id, user_id)
);

-- a store's rules for warnings (§8.2): how many months each level counts,
-- and the days a person has to explain before a final warning is reviewed
-- (NULL: by the store's country, 5 in the Philippines, 3 elsewhere, §8.3)
CREATE TABLE discipline_settings (
    branch_id      BIGINT PRIMARY KEY REFERENCES branches(id) ON DELETE CASCADE,
    note_months    INT NOT NULL DEFAULT 6 CHECK (note_months BETWEEN 1 AND 36),
    written_months INT NOT NULL DEFAULT 12 CHECK (written_months BETWEEN 1 AND 36),
    final_months   INT NOT NULL DEFAULT 12 CHECK (final_months BETWEEN 1 AND 36),
    explain_days   INT CHECK (explain_days IS NULL OR explain_days BETWEEN 1 AND 14),
    updated_by     BIGINT REFERENCES users(id),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- what the store gives a person (§8.2 to §8.4): numbered per store and kind
-- (JG-0005, FK-, JL-). A warning (note, written) and praise count once sent;
-- a final warning gives the person days to explain, then whoever gave it or
-- the owner reviews it (keep, lessen to a written warning, drop). The rule
-- is kept as it was, with when the person read that wording.
CREATE TABLE staff_actions (
    id            BIGSERIAL PRIMARY KEY,
    merchant_id   BIGINT NOT NULL REFERENCES merchants(id),
    branch_id     BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    kind          TEXT NOT NULL CHECK (kind IN ('warning', 'fine', 'reward')),
    no            INT NOT NULL CHECK (no > 0),
    level         TEXT NOT NULL CHECK (level IN ('note', 'written', 'final', 'fine', 'praise', 'bonus')),
    user_id       BIGINT NOT NULL REFERENCES users(id),
    rule_id       BIGINT REFERENCES store_rules(id),
    -- {"no": 3, "cat": "attendance", "body": "...", "version": 2, "read_at": "..."}
    rule          JSONB,
    facts         TEXT NOT NULL DEFAULT '' CHECK (length(facts) <= 2000),
    -- the clockings carried in from attendance: [{"day", "start", "late", "early", "absent"}]
    marks         JSONB NOT NULL DEFAULT '[]',
    expect        TEXT NOT NULL DEFAULT '' CHECK (length(expect) <= 1000),
    status        TEXT NOT NULL DEFAULT 'draft'
                      CHECK (status IN ('draft', 'explaining', 'review', 'pending_owner', 'effective', 'revoked')),
    -- how long a warning counts; expires_on is set when it takes effect
    months        INT CHECK (months IS NULL OR months BETWEEN 1 AND 36),
    expires_on    DATE,
    sent_at       TIMESTAMPTZ,
    effective_at  TIMESTAMPTZ,
    explain_until TIMESTAMPTZ,
    -- the person's own words (§8.2: signing is not agreeing)
    explain       TEXT NOT NULL DEFAULT '' CHECK (length(explain) <= 1000),
    explained_at  TIMESTAMPTZ,
    review        TEXT NOT NULL DEFAULT '' CHECK (review IN ('', 'keep', 'lessen', 'drop')),
    review_note   TEXT NOT NULL DEFAULT '' CHECK (length(review_note) <= 500),
    reviewed_by   BIGINT REFERENCES users(id),
    reviewed_at   TIMESTAMPTZ,
    -- the level before it was lessened
    from_level    TEXT NOT NULL DEFAULT '',
    -- the person signed for it; or it was given in person and they would not
    -- sign, before a witness (a colleague, or a name)
    ack_at        TIMESTAMPTZ,
    refused_at    TIMESTAMPTZ,
    witness_id    BIGINT REFERENCES users(id),
    witness_name  TEXT NOT NULL DEFAULT '' CHECK (length(witness_name) <= 40),
    -- praise: the person saw it
    seen_at       TIMESTAMPTZ,
    issued_by     BIGINT NOT NULL REFERENCES users(id),
    revoked_by    BIGINT REFERENCES users(id),
    revoked_at    TIMESTAMPTZ,
    revoke_note   TEXT NOT NULL DEFAULT '' CHECK (length(revoke_note) <= 500),
    -- machine translations asked for, by "field:lang"
    tr            JSONB NOT NULL DEFAULT '{}',
    -- reminders sent: explain_end (to the person), review (to who gave it)
    reminded      TEXT[] NOT NULL DEFAULT '{}',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (branch_id, kind, no)
);
CREATE INDEX staff_actions_user ON staff_actions (user_id, branch_id);
CREATE INDEX staff_actions_open ON staff_actions (branch_id) WHERE status IN ('explaining', 'review', 'pending_owner');

-- the photos of what happened (§14: private, kept)
CREATE TABLE staff_action_files (
    id         BIGSERIAL PRIMARY KEY,
    action_id  BIGINT NOT NULL REFERENCES staff_actions(id) ON DELETE CASCADE,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    user_id    BIGINT REFERENCES users(id),
    image      BYTEA,
    object     TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX staff_action_files_action ON staff_action_files (action_id);

-- +goose Down
DELETE FROM content_translations WHERE entity = 'store_rule';
DROP TABLE staff_action_files;
DROP TABLE staff_actions;
DROP TABLE discipline_settings;
DROP TABLE store_rule_reads;
DROP TABLE store_rules;
