-- +goose Up
-- 设置下发 (连锁店第五批下①, docs/CHAIN_DESIGN.md §13, §24.20; rule LS14
-- of docs/PRICING_CHECK.md).
--
-- The head office's template of store settings: each setting it hands down
-- is locked (the store cannot change it) or suggested (written at the hand
-- down, the store may change it); a setting without a row is the store's
-- own. Saving the template changes no store: "下发" writes it into every
-- store of the head office's currency, like the goods.
CREATE TABLE hq_settings (
    merchant_id BIGINT NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    key         TEXT NOT NULL CHECK (key IN ('tax', 'service', 'packaging', 'min_order', 'accept', 'addon', 'prep',
                    'cook_target', 'kitchen_slow', 'hours', 'pay')),
    mode        TEXT NOT NULL CHECK (mode IN ('lock', 'suggest')),
    value       JSONB NOT NULL,
    updated_by  BIGINT REFERENCES users(id),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (merchant_id, key),
    -- the opening hours are the stores' to change (§13)
    CONSTRAINT hq_settings_hours CHECK (key <> 'hours' OR mode = 'suggest')
);

-- One hand-down: the template as it was ({key: {mode, value}}); for_branch
-- is a new store given the last hand-down when it opened.
CREATE TABLE hq_setting_publishes (
    id          BIGSERIAL PRIMARY KEY,
    merchant_id BIGINT NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    currency    TEXT NOT NULL CHECK (length(currency) = 3),
    settings    JSONB NOT NULL,
    override    BOOLEAN NOT NULL DEFAULT false,
    for_branch  BIGINT REFERENCES branches(id) ON DELETE CASCADE,
    stores      INT NOT NULL DEFAULT 0,
    changed     INT NOT NULL DEFAULT 0,
    by_user     BIGINT REFERENCES users(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX hq_setting_publishes_merchant ON hq_setting_publishes (merchant_id, id DESC);

-- What a hand-down did at each store, setting by setting: set (changed),
-- same (already so), kept (a suggestion the store had changed, kept),
-- released (no longer handed down), skipped (why says why).
CREATE TABLE hq_setting_publish_lines (
    publish_id BIGINT NOT NULL REFERENCES hq_setting_publishes(id) ON DELETE CASCADE,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    key        TEXT NOT NULL,
    mode       TEXT NOT NULL CHECK (mode IN ('lock', 'suggest', '')),
    action     TEXT NOT NULL CHECK (action IN ('set', 'same', 'kept', 'released', 'skipped')),
    why        TEXT NOT NULL DEFAULT '',
    before     JSONB,
    after      JSONB,
    PRIMARY KEY (publish_id, branch_id, key)
);

-- What the head office last handed each store, setting by setting: a
-- locked one the store cannot change (HQ_SETTING); a suggested one the
-- store has changed when its own differs.
CREATE TABLE branch_hq_settings (
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    key        TEXT NOT NULL,
    mode       TEXT NOT NULL CHECK (mode IN ('lock', 'suggest')),
    value      JSONB NOT NULL,
    publish_id BIGINT NOT NULL REFERENCES hq_setting_publishes(id) ON DELETE CASCADE,
    PRIMARY KEY (branch_id, key)
);

-- +goose Down
DROP TABLE branch_hq_settings;
DROP TABLE hq_setting_publish_lines;
DROP TABLE hq_setting_publishes;
DROP TABLE hq_settings;
