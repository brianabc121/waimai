-- +goose Up
-- Code review R11 (main 21f1e0c), batch 6: chat, read receipts, fan groups,
-- the plaza, training and checklists.

-- B17a…B22a-6: a manual in the trash keeps the goods it was on, so that it
-- comes back on them. A good's "at most three" counts the manuals that are
-- not in the trash.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION training_item_links_max() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (SELECT count(*) FROM training_item_links l JOIN training_manuals m ON m.id = l.manual_id
        WHERE l.item_id = NEW.item_id AND m.deleted_at IS NULL) > 3 THEN
        RAISE EXCEPTION 'a good has at most three training manuals (item %)', NEW.item_id USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

-- B22b…B27-12: a lead of the news inbox counts the turns whose answer from
-- the model did not read, so that it is asked in smaller turns and, after
-- three, left with its source's title.
ALTER TABLE news_leads ADD COLUMN ai_tries SMALLINT NOT NULL DEFAULT 0;

-- B38-7: the pages a person has in view (a tab, a device), by the name each
-- gives itself: one of them going away is not the person away while another
-- said "here" in the last 90 seconds.
CREATE TABLE presence_pages (
    seat    TEXT NOT NULL,
    page    TEXT NOT NULL CHECK (length(page) BETWEEN 1 AND 40),
    seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (seat, page)
);

-- +goose Down
DROP TABLE presence_pages;
ALTER TABLE news_leads DROP COLUMN ai_tries;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION training_item_links_max() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (SELECT count(*) FROM training_item_links WHERE item_id = NEW.item_id) > 3 THEN
        RAISE EXCEPTION 'a good has at most three training manuals (item %)', NEW.item_id USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
