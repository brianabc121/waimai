-- +goose Up
-- The opening guide (docs/MERCHANT_SIGNUP_DESIGN.md §7): a checklist that a
-- new store's owner works through before opening. Whether a step is done is
-- worked out each time from the store's own data (a store whose items are
-- all deleted is back to "add items"); only what the data cannot tell is
-- kept here: the steps the owner confirmed or put off, whether the guide was
-- folded away, and which reminders were sent.
CREATE TABLE branch_onboarding (
    branch_id    BIGINT PRIMARY KEY REFERENCES branches(id),
    acks         TEXT[] NOT NULL DEFAULT '{}',
    skipped      TEXT[] NOT NULL DEFAULT '{}',
    dismissed_at TIMESTAMPTZ,
    -- when every step needed to open was first done
    finished_at  TIMESTAMPTZ,
    -- the days after signing up (1, 3, 7) whose reminder went out
    reminded     INT[] NOT NULL DEFAULT '{}',
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- the stores getting ready now go through it too
INSERT INTO branch_onboarding (branch_id) SELECT id FROM branches WHERE opened_at IS NULL AND deleted_at IS NULL;

-- Which page's step-by-step tips an account has seen, so that they do not
-- come up again on their own (§7.6).
CREATE TABLE user_guide_seen (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    page    TEXT NOT NULL CHECK (page ~ '^[a-z][a-z0-9_-]{0,31}$'),
    seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, page)
);

-- +goose Down
DROP TABLE user_guide_seen;
DROP TABLE branch_onboarding;
