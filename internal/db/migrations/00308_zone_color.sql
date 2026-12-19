-- +goose Up
-- Every delivery area has a colour, set on the delivery map page; every tag
-- that names an area (orders, dispatch, the rider's screen…) shows it
-- (docs/MAP_ZONES_DESIGN.md §11). An area that had none takes the colour the
-- map page already drew it in: the palette (app.ZonePalette) by its place in
-- the store's list.
UPDATE delivery_zones z SET color = (ARRAY['#2a78d6', '#18794e', '#7c3aed', '#c2255c', '#e0a100', '#0b7285',
    '#e8590c', '#e03131', '#66a80f', '#364fc7', '#8d5a3b', '#495057'])[((x.n - 1) % 12) + 1]
FROM (SELECT id, row_number() OVER (PARTITION BY branch_id ORDER BY sort, id) AS n FROM delivery_zones) x
WHERE x.id = z.id AND z.color !~ '^#[0-9a-fA-F]{6}$';

ALTER TABLE delivery_zones ALTER COLUMN color DROP DEFAULT,
    ADD CONSTRAINT delivery_zones_color CHECK (color ~ '^#[0-9a-fA-F]{6}$');

-- +goose Down
ALTER TABLE delivery_zones DROP CONSTRAINT delivery_zones_color, ALTER COLUMN color SET DEFAULT '';
