-- +goose Up
ALTER TABLE branches ADD COLUMN dispatch_rider_queue jsonb NOT NULL DEFAULT '[]'::jsonb;

-- +goose Down
ALTER TABLE branches DROP COLUMN dispatch_rider_queue;
