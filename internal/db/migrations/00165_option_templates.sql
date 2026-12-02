-- 选项模板 (docs/OPTION_TEMPLATE_DESIGN.md, 第一批): the topping templates
-- (加料) and the flavour note templates (口味) become one thing a store
-- names itself, and every item has a note customers can type into. The
-- project is not live, so the old tables go without moving anything
-- (brian 2026-12-02).

-- +goose Up

-- the old ones: the option groups made from topping templates go with them
DELETE FROM option_groups WHERE topping_template_id IS NOT NULL;
DELETE FROM content_translations WHERE entity IN ('topping_option', 'topping_template', 'note_group', 'note_tag');
DROP INDEX option_groups_topping_idx;
ALTER TABLE option_groups DROP COLUMN topping_template_id;
ALTER TABLE options DROP COLUMN topping_id;
DROP TABLE menu_item_topping_templates;
DROP TABLE topping_options;
DROP TABLE topping_templates;
DROP TABLE menu_item_note_templates;
DROP TABLE note_tags;
DROP TABLE note_groups;
DROP TABLE note_templates;

-- A template is one set of choices customers see under its title. Its
-- purpose is where it started (选规格 spec, 加东西 addon, 选口味 flavor,
-- 整单备注 order_note) and where the list shows it; item_note is the note
-- every item has (one per store, made with the store, never removed).
CREATE TABLE option_templates (
    id           BIGSERIAL PRIMARY KEY,
    branch_id    BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    purpose      TEXT NOT NULL CHECK (purpose IN ('spec', 'addon', 'flavor', 'order_note', 'item_note')),
    name         TEXT NOT NULL,                  -- only the store sees it
    title        TEXT NOT NULL,                  -- customers see it
    title_en     TEXT NOT NULL DEFAULT '',       -- the store's own English of it
    icon         TEXT NOT NULL DEFAULT '',
    min_select   INT NOT NULL DEFAULT 0 CHECK (min_select >= 0),
    max_select   INT NOT NULL DEFAULT 0 CHECK (max_select >= 0),   -- 0: any number
    allow_qty    BOOLEAN NOT NULL DEFAULT false, -- one choice more than once (珍珠 ×2)
    priced       BOOLEAN NOT NULL DEFAULT false, -- choices may cost extra; else they are free tags
    free_text    BOOLEAN NOT NULL DEFAULT false, -- customers may also type
    max_chars    INT NOT NULL DEFAULT 50 CHECK (max_chars BETWEEN 1 AND 200),
    placeholder  TEXT NOT NULL DEFAULT '',
    sort         INT NOT NULL DEFAULT 0,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (branch_id, name),
    CHECK (max_select = 0 OR max_select >= min_select),
    CHECK (free_text = (purpose IN ('order_note', 'item_note'))),
    CHECK (NOT priced OR purpose IN ('spec', 'addon', 'flavor')),
    CHECK (purpose <> 'item_note' OR (min_select = 0 AND NOT allow_qty))
);
CREATE UNIQUE INDEX option_templates_item_note ON option_templates (branch_id) WHERE purpose = 'item_note';

CREATE TABLE option_template_items (
    id           BIGSERIAL PRIMARY KEY,
    template_id  BIGINT NOT NULL REFERENCES option_templates(id) ON DELETE CASCADE,
    code         TEXT NOT NULL DEFAULT '',       -- staff type it to add it (AC02)
    name         TEXT NOT NULL,
    name_en      TEXT NOT NULL DEFAULT '',
    price        BIGINT NOT NULL DEFAULT 0 CHECK (price >= 0),
    sold_out     BOOLEAN NOT NULL DEFAULT false,
    active       BOOLEAN NOT NULL DEFAULT true,
    sort         INT NOT NULL DEFAULT 0
);
CREATE INDEX option_template_items_template ON option_template_items (template_id);

-- T2: a choice of a template that never costs extra is 0
-- +goose StatementBegin
CREATE FUNCTION option_template_items_free() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.price <> 0 AND NOT (SELECT priced FROM option_templates WHERE id = NEW.template_id) THEN
        RAISE EXCEPTION 'a choice of a free template costs nothing (template %)', NEW.template_id USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER option_template_items_free BEFORE INSERT OR UPDATE ON option_template_items
    FOR EACH ROW EXECUTE FUNCTION option_template_items_free();

-- the templates an item uses, in the order customers choose (the item note
-- is not here: every item has it, last)
CREATE TABLE menu_item_option_templates (
    item_id      BIGINT NOT NULL REFERENCES menu_items(id) ON DELETE CASCADE,
    template_id  BIGINT NOT NULL REFERENCES option_templates(id) ON DELETE CASCADE,
    sort         INT NOT NULL DEFAULT 0,
    PRIMARY KEY (item_id, template_id)
);
CREATE INDEX menu_item_option_templates_tpl ON menu_item_option_templates (template_id);

-- T1: a priced template on an item is an ordinary option group kept in step
-- with it, so ordering, prices, the kitchen and receipts work as for any
-- option
ALTER TABLE option_groups ADD COLUMN template_id BIGINT REFERENCES option_templates(id) ON DELETE CASCADE;
CREATE UNIQUE INDEX option_groups_template ON option_groups (item_id, template_id) WHERE template_id IS NOT NULL;
ALTER TABLE options ADD COLUMN template_item_id BIGINT REFERENCES option_template_items(id) ON DELETE CASCADE;

-- the item note of every store, in its menu's language
-- +goose StatementBegin
CREATE FUNCTION branch_item_note() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO option_templates (branch_id, purpose, name, title, title_en, free_text, max_chars, placeholder, sort)
    VALUES (NEW.id, 'item_note',
        CASE NEW.menu_lang WHEN 'zh' THEN '商品备注' WHEN 'zh-Hant' THEN '商品備註' ELSE 'Item note' END,
        CASE NEW.menu_lang WHEN 'zh' THEN '备注' WHEN 'zh-Hant' THEN '備註' ELSE 'Note' END,
        CASE WHEN NEW.menu_lang IN ('zh', 'zh-Hant') THEN 'Note' ELSE '' END,
        true, 50,
        CASE NEW.menu_lang WHEN 'zh' THEN '其他要求，如：分开装' WHEN 'zh-Hant' THEN '其他要求，如：分開裝' ELSE 'Anything else, e.g. pack separately' END,
        -1)
    ON CONFLICT DO NOTHING;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER branch_item_note AFTER INSERT ON branches FOR EACH ROW EXECUTE FUNCTION branch_item_note();
INSERT INTO option_templates (branch_id, purpose, name, title, title_en, free_text, max_chars, placeholder, sort)
SELECT id, 'item_note',
    CASE menu_lang WHEN 'zh' THEN '商品备注' WHEN 'zh-Hant' THEN '商品備註' ELSE 'Item note' END,
    CASE menu_lang WHEN 'zh' THEN '备注' WHEN 'zh-Hant' THEN '備註' ELSE 'Note' END,
    CASE WHEN menu_lang IN ('zh', 'zh-Hant') THEN 'Note' ELSE '' END,
    true, 50,
    CASE menu_lang WHEN 'zh' THEN '其他要求，如：分开装' WHEN 'zh-Hant' THEN '其他要求，如：分開裝' ELSE 'Anything else, e.g. pack separately' END,
    -1
FROM branches;

-- +goose Down
DROP TRIGGER branch_item_note ON branches;
DROP FUNCTION branch_item_note();
DELETE FROM option_groups WHERE template_id IS NOT NULL;
DELETE FROM content_translations WHERE entity IN ('option_template', 'option_item');
ALTER TABLE options DROP COLUMN template_item_id;
DROP INDEX option_groups_template;
ALTER TABLE option_groups DROP COLUMN template_id;
DROP TABLE menu_item_option_templates;
DROP TRIGGER option_template_items_free ON option_template_items;
DROP FUNCTION option_template_items_free();
DROP TABLE option_template_items;
DROP TABLE option_templates;

CREATE TABLE note_templates (
    id          BIGSERIAL PRIMARY KEY,
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    icon        TEXT NOT NULL DEFAULT '',
    sort        INT NOT NULL DEFAULT 0,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (branch_id, name)
);
CREATE TABLE note_groups (
    id           BIGSERIAL PRIMARY KEY,
    template_id  BIGINT NOT NULL REFERENCES note_templates(id) ON DELETE CASCADE,
    name         TEXT NOT NULL DEFAULT '',
    name_en      TEXT NOT NULL DEFAULT '',
    multi        BOOLEAN NOT NULL DEFAULT false,
    sort         INT NOT NULL DEFAULT 0
);
CREATE INDEX note_groups_template_idx ON note_groups (template_id);
CREATE TABLE note_tags (
    id        BIGSERIAL PRIMARY KEY,
    group_id  BIGINT NOT NULL REFERENCES note_groups(id) ON DELETE CASCADE,
    name      TEXT NOT NULL,
    name_en   TEXT NOT NULL DEFAULT '',
    active    BOOLEAN NOT NULL DEFAULT true,
    sort      INT NOT NULL DEFAULT 0
);
CREATE INDEX note_tags_group_idx ON note_tags (group_id);
CREATE TABLE menu_item_note_templates (
    item_id      BIGINT NOT NULL REFERENCES menu_items(id) ON DELETE CASCADE,
    template_id  BIGINT NOT NULL REFERENCES note_templates(id) ON DELETE CASCADE,
    sort         INT NOT NULL DEFAULT 0,
    PRIMARY KEY (item_id, template_id)
);
CREATE INDEX menu_item_note_templates_tpl_idx ON menu_item_note_templates (template_id);
CREATE TABLE topping_templates (
    id          BIGSERIAL PRIMARY KEY,
    branch_id   BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    title       TEXT NOT NULL DEFAULT '加料',
    max_select  INT NOT NULL DEFAULT 0 CHECK (max_select >= 0),
    icon        TEXT NOT NULL DEFAULT '',
    sort        INT NOT NULL DEFAULT 0,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (branch_id, name)
);
CREATE TABLE topping_options (
    id           BIGSERIAL PRIMARY KEY,
    template_id  BIGINT NOT NULL REFERENCES topping_templates(id) ON DELETE CASCADE,
    code         TEXT NOT NULL DEFAULT '',
    name         TEXT NOT NULL,
    name_en      TEXT NOT NULL DEFAULT '',
    price        BIGINT NOT NULL DEFAULT 0 CHECK (price >= 0),
    sold_out     BOOLEAN NOT NULL DEFAULT false,
    sort         INT NOT NULL DEFAULT 0
);
CREATE INDEX topping_options_template_idx ON topping_options (template_id);
CREATE TABLE menu_item_topping_templates (
    item_id      BIGINT NOT NULL REFERENCES menu_items(id) ON DELETE CASCADE,
    template_id  BIGINT NOT NULL REFERENCES topping_templates(id) ON DELETE CASCADE,
    sort         INT NOT NULL DEFAULT 0,
    PRIMARY KEY (item_id, template_id)
);
CREATE INDEX menu_item_topping_templates_tpl_idx ON menu_item_topping_templates (template_id);
ALTER TABLE option_groups ADD COLUMN topping_template_id BIGINT REFERENCES topping_templates(id) ON DELETE CASCADE;
CREATE UNIQUE INDEX option_groups_topping_idx ON option_groups (item_id, topping_template_id) WHERE topping_template_id IS NOT NULL;
ALTER TABLE options ADD COLUMN topping_id BIGINT REFERENCES topping_options(id) ON DELETE CASCADE;
