-- +goose Up
-- Review bea0966 (R13), the second batch (docs/reviews/R13-bea0966.md §7.2).

-- What a stock document sent under a key does to the books, apart from its
-- photos, note, payment and template (sentBooks): the same document sent
-- again with another price is told so, not "nothing more to send" (B01…B08-1).
ALTER TABLE stock_docs ADD COLUMN idem_books BYTEA;

-- +goose Down
ALTER TABLE stock_docs DROP COLUMN idem_books;
