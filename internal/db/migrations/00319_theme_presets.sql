-- +goose Up
-- Colour schemes the platform adds to its own store templates
-- (docs/STORE_THEME_DESIGN.md §10 "配色方案"; third batch, §17.15): data,
-- not code, so they take no build; held to the same contrast check (MB11)
-- as the template's own schemes. Their colours never change once added
-- (stores may be painted with them): another is added and the old one put
-- away (hidden: no longer offered, the stores that use it keep it).
CREATE SEQUENCE theme_preset_no;
CREATE TABLE theme_presets (
    theme      TEXT NOT NULL REFERENCES themes(key) ON DELETE CASCADE,
    -- "p" and a number: never one of the template's own (theirs are words)
    key        TEXT NOT NULL DEFAULT 'p' || nextval('theme_preset_no'),
    name       JSONB NOT NULL,
    tokens     JSONB NOT NULL,
    hidden     BOOLEAN NOT NULL DEFAULT false,
    created_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (theme, key)
);
-- +goose Down
DROP TABLE theme_presets;
DROP SEQUENCE theme_preset_no;
