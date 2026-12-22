-- +goose Up
-- 删除评价 (docs/STORE_REVIEW_DESIGN.md, rules PJ4–PJ11): a customer may
-- delete the review they wrote. The review leaves the reviews table for
-- good (so none of the many places that read it can still count or show
-- it) and one row stays here: which order, which store and brand, how many
-- stars, whether it had words, when it was written and deleted. Its words
-- are not kept. The row is what stops the order from being reviewed again
-- (PJ7) and what the platform counts on its "商家评分" page (PJ11).
CREATE TABLE review_removals (
    order_id    BIGINT PRIMARY KEY REFERENCES orders(id),
    -- the id the review had (what review.created named it by)
    review_id   BIGINT NOT NULL UNIQUE,
    branch_id   BIGINT NOT NULL REFERENCES branches(id),
    brand_id    BIGINT REFERENCES brands(id),
    rating      INT NOT NULL CHECK (rating BETWEEN 1 AND 5),
    had_comment BOOLEAN NOT NULL,
    written_at  TIMESTAMPTZ NOT NULL,
    removed_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- the customer signed in when it was deleted; NULL when deleted with
    -- the order's link alone
    removed_by  BIGINT REFERENCES customers(id)
);
CREATE INDEX review_removals_brand_idx ON review_removals (brand_id, removed_at);

-- An order whose review was deleted is never reviewed again, whatever
-- writes the row (PJ7).
-- +goose StatementBegin
CREATE FUNCTION reviews_not_removed() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF EXISTS (SELECT 1 FROM review_removals WHERE order_id = NEW.order_id) THEN
        RAISE EXCEPTION 'the review of order % was deleted: it cannot be reviewed again', NEW.order_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'reviews_not_removed';
    END IF;
    RETURN NEW;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER reviews_not_removed BEFORE INSERT ON reviews FOR EACH ROW EXECUTE FUNCTION reviews_not_removed();

-- +goose Down
DROP TRIGGER reviews_not_removed ON reviews;
DROP FUNCTION reviews_not_removed();
DROP TABLE review_removals;
