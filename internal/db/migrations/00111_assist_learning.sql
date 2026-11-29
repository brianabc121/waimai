-- +goose Up
-- The message assistant learns (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7,
-- docs/MESSAGE_ASSISTANT_COST_DESIGN.md §8, §9): a member of staff's answer to
-- what it could not answer becomes a question and answer, a word that set it
-- right becomes a note ("店员纠正"), the staff's way of writing is kept as a
-- few samples. Nobody has to approve anything: every piece passes the code's
-- checks and a trial answer first, is watched for two weeks and stops by
-- itself when it goes wrong or no longer matches the back office.

-- One table for the store's knowledge: kind faq (a question and its answer,
-- written by the owner or learnt) and kind rule (a staff correction: answer
-- only). The platform's own questions keep branch_id NULL and are never learnt.
ALTER TABLE assist_faqs
    ADD COLUMN kind TEXT NOT NULL DEFAULT 'faq' CHECK (kind IN ('faq', 'rule')),
    ADD COLUMN brand_id BIGINT,                           -- NULL: every brand of the store
    ADD COLUMN origin TEXT NOT NULL DEFAULT 'manual' CHECK (origin IN ('manual', 'learned', 'corrected')),
    -- watch: learnt, in its first 14 days or 20 uses; review: waits for the
    -- owner ("学到的东西先给我看再用" on); paused and archived take no part
    ADD COLUMN status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'watch', 'review', 'paused', 'archived')),
    -- item_off, promo_ended, live_conflict, bad, flip, unused, replaced, owner
    ADD COLUMN paused_reason TEXT NOT NULL DEFAULT '',
    ADD COLUMN paused_at TIMESTAMPTZ,
    ADD COLUMN source_case_id BIGINT,
    ADD COLUMN source_msg_ids BIGINT[] NOT NULL DEFAULT '{}',
    ADD COLUMN taught_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    -- what passed: {"checks": [...], "trials": n}
    ADD COLUMN checks JSONB NOT NULL DEFAULT '{}',
    ADD COLUMN watch_until TIMESTAMPTZ,
    ADD COLUMN used_count INT NOT NULL DEFAULT 0,
    ADD COLUMN last_used_at TIMESTAMPTZ,
    -- the version before the latest change, for "undo" (30 days)
    ADD COLUMN prev JSONB,
    -- other ways to ask the same, from merging (they are searched, not counted)
    ADD COLUMN variants TEXT[] NOT NULL DEFAULT '{}',
    -- the products and promotions it names: off sale or ended pauses it
    ADD COLUMN item_ids BIGINT[] NOT NULL DEFAULT '{}',
    ADD COLUMN promo_ids BIGINT[] NOT NULL DEFAULT '{}',
    ADD COLUMN created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    ADD COLUMN run_id BIGINT;                             -- the compression that made it
CREATE INDEX assist_faqs_live ON assist_faqs (branch_id, kind, status);

-- What the knowledge's timeline, the weekly report and the platform read:
-- every piece learnt, updated, not learnt (and why), paused, resumed,
-- archived, marked bad, and what the owner did. Not learnt is deleted after
-- 30 days.
CREATE TABLE assist_learn_events (
    id         BIGSERIAL PRIMARY KEY,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    brand_id   BIGINT,
    -- learned, updated, blocked, paused, resumed, archived, bad, edited,
    -- deleted, undone, adopted, rejected, restored, added
    kind       TEXT NOT NULL,
    item_id    BIGINT,                 -- assist_faqs.id; kept after it is deleted
    item_kind  TEXT NOT NULL DEFAULT 'faq',
    reason     TEXT NOT NULL DEFAULT '',
    question   TEXT NOT NULL DEFAULT '',
    answer     TEXT NOT NULL DEFAULT '',
    case_id    BIGINT,
    msg_ids    BIGINT[] NOT NULL DEFAULT '{}',
    staff_id   BIGINT REFERENCES users(id) ON DELETE SET NULL, -- who said it
    actor_id   BIGINT REFERENCES users(id) ON DELETE SET NULL, -- who acted on the page
    detail     JSONB NOT NULL DEFAULT '{}',
    at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX assist_learn_events_branch ON assist_learn_events (branch_id, at DESC);
CREATE INDEX assist_learn_events_item ON assist_learn_events (item_id, kind, at);

-- How the staff write (tone only, never facts): the latest few sent messages.
CREATE TABLE assist_styles (
    id        BIGSERIAL PRIMARY KEY,
    branch_id BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    text      TEXT NOT NULL,
    msg_id    BIGINT,
    staff_id  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX assist_styles_branch ON assist_styles (branch_id, id DESC);

-- A learning in progress: what was drawn from an inquiry, the checks, the
-- trial answers and what the judge said. Its model calls may go out as a
-- batch (half price) and come back later.
CREATE TABLE assist_learn_work (
    id         BIGSERIAL PRIMARY KEY,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    case_id    BIGINT NOT NULL,
    note_by    BIGINT,                 -- a correction written with a "not right" rating
    stage      TEXT NOT NULL DEFAULT 'extract' CHECK (stage IN ('extract', 'trial', 'judge', 'done', 'failed')),
    state      JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX assist_learn_work_case ON assist_learn_work (case_id);

-- The size limits of a store's knowledge (cost design §8.2): branch_id 0 is
-- the platform's default, a store's row overrides what it sets. full: still
-- over a limit after compressing, so nothing new is learnt.
CREATE TABLE assist_kb_limits (
    branch_id        BIGINT PRIMARY KEY,
    preset           TEXT NOT NULL DEFAULT '',
    max_faqs         INT,
    max_tokens       INT,
    max_answer_chars INT,
    max_rules        INT,
    brief_tokens     INT,
    max_styles       INT,
    daily_learn      INT,
    compress_at      INT,
    compress_to      INT,
    compress_manual  BOOLEAN,
    full_since       TIMESTAMPTZ,
    checked_on       DATE,             -- the store's local day of the last night's check
    updated_by       BIGINT,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
INSERT INTO assist_kb_limits (branch_id, preset, max_faqs, max_tokens, max_answer_chars, max_rules, brief_tokens, max_styles,
    daily_learn, compress_at, compress_to, compress_manual) VALUES (0, 'normal', 200, 20000, 200, 30, 1500, 5, 20, 80, 60, false);

-- One compression of a store's knowledge (cost design §9) and the originals
-- it replaced, for undoing it (30 days).
CREATE TABLE assist_kb_runs (
    id         BIGSERIAL PRIMARY KEY,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    trigger    TEXT NOT NULL CHECK (trigger IN ('auto', 'admin')),
    status     TEXT NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'done', 'failed', 'undone')),
    before     JSONB NOT NULL DEFAULT '{}', -- {faqs, rules, tokens}
    after      JSONB NOT NULL DEFAULT '{}',
    groups     JSONB NOT NULL DEFAULT '[]', -- [{n, ids, questions, answer, merged, ok, why, undone}]
    cleaned    INT NOT NULL DEFAULT 0,
    archived   INT NOT NULL DEFAULT 0,
    replay     JSONB NOT NULL DEFAULT '{}', -- {asked, same}
    still_full BOOLEAN NOT NULL DEFAULT false, -- still over a limit after it
    error      TEXT NOT NULL DEFAULT '',
    by_admin   BIGINT,
    undone_by  BIGINT,
    undone_at  TIMESTAMPTZ,
    started_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    done_at    TIMESTAMPTZ
);
CREATE INDEX assist_kb_runs_branch ON assist_kb_runs (branch_id, id DESC);
CREATE TABLE assist_kb_history (
    id        BIGSERIAL PRIMARY KEY,
    run_id    BIGINT NOT NULL REFERENCES assist_kb_runs(id) ON DELETE CASCADE,
    grp       INT NOT NULL DEFAULT 0,  -- the merged group; 0: cleaned or archived
    action    TEXT NOT NULL CHECK (action IN ('merged', 'moved', 'archived')),
    item      JSONB NOT NULL,          -- the row as it was
    at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX assist_kb_history_run ON assist_kb_history (run_id);

-- The weekly report (§7.6), made on Monday morning in the store's time.
CREATE TABLE assist_weekly (
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    week       DATE NOT NULL,          -- the Monday the week starts on
    data       JSONB NOT NULL,
    made_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, week)
);

-- What an inquiry used and whether it was learnt from.
ALTER TABLE assist_cases ADD COLUMN kb_used BIGINT[] NOT NULL DEFAULT '{}',
    ADD COLUMN learned_at TIMESTAMPTZ,
    ADD COLUMN rating_note TEXT NOT NULL DEFAULT '';
CREATE INDEX assist_cases_kb_used ON assist_cases USING gin (kb_used);
-- "学到的东西先给我看再用": off, so nothing waits for anyone (Q17).
ALTER TABLE assist_settings ADD COLUMN learn_review BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE assist_settings DROP COLUMN learn_review;
DROP INDEX assist_cases_kb_used;
ALTER TABLE assist_cases DROP COLUMN rating_note, DROP COLUMN learned_at, DROP COLUMN kb_used;
DROP TABLE assist_weekly;
DROP TABLE assist_kb_history;
DROP TABLE assist_kb_runs;
DROP TABLE assist_kb_limits;
DROP TABLE assist_learn_work;
DROP TABLE assist_styles;
DROP TABLE assist_learn_events;
DROP INDEX assist_faqs_live;
DELETE FROM assist_faqs WHERE origin <> 'manual' OR kind <> 'faq';
ALTER TABLE assist_faqs DROP COLUMN run_id, DROP COLUMN created_at, DROP COLUMN promo_ids, DROP COLUMN item_ids,
    DROP COLUMN variants, DROP COLUMN prev, DROP COLUMN last_used_at, DROP COLUMN used_count, DROP COLUMN watch_until,
    DROP COLUMN checks, DROP COLUMN taught_by, DROP COLUMN source_msg_ids, DROP COLUMN source_case_id, DROP COLUMN paused_at,
    DROP COLUMN paused_reason, DROP COLUMN status, DROP COLUMN origin, DROP COLUMN brand_id, DROP COLUMN kind;
