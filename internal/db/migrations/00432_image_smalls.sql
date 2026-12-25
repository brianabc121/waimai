-- +goose Up
-- The small copy of a public picture (docs/PERFORMANCE_DESIGN.md P11): 320
-- wide, for lists. token is the picture's own, the one in its address
-- /api/v1/images/<token>: a store's (store_images), a customer's
-- (post_photos), the news's (news_images), or one kept in the object store
-- (uploads). A row with neither its bytes nor an object says the picture
-- itself is to be used: it is small already, or cannot be drawn again.
CREATE TABLE image_smalls (
    token      TEXT PRIMARY KEY,
    content    BYTEA,
    object     TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE image_smalls;
