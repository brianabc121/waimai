-- +goose Up
-- docs/IM_PERF_DESIGN.md LT11: a page in view says so once and, while its
-- event stream is open, seldom again: the server that holds the streams
-- writes for all of them at once, by the page. page is whose it is and the
-- name it gives itself ("c12/x7f3k9"), so that nobody keeps another person's
-- page there; the store's and the platform's seats have their pages too.
-- said_at: when the page itself last said so; seen_at: that, or its stream.
-- Who is online is worth nothing after a crash: no log is written for it.
DROP TABLE presence_pages;
CREATE UNLOGGED TABLE presence_pages (
    page    TEXT NOT NULL CHECK (length(page) BETWEEN 1 AND 80),
    seat    TEXT NOT NULL,
    seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    said_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (page, seat)
) WITH (fillfactor = 70);
CREATE INDEX presence_pages_seat ON presence_pages (seat);
ALTER TABLE presence SET (fillfactor = 70);

-- +goose Down
ALTER TABLE presence RESET (fillfactor);
DROP TABLE presence_pages;
CREATE TABLE presence_pages (
    seat    TEXT NOT NULL,
    page    TEXT NOT NULL CHECK (length(page) BETWEEN 1 AND 40),
    seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (seat, page)
);
