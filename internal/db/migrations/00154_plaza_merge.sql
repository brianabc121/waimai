-- Cities whose middles are close merge by themselves (docs/PLAZA_RADIUS_DESIGN.md
-- §5.3, §11, second part, brian 2026-12-02): into the one with the most
-- stores, 30 km by default, set by the country; what the platform split out
-- or merged by hand stays as it is.

-- +goose Up
-- no_auto: the platform split it out, or merged it by hand: never merged into another by itself
ALTER TABLE plazas ADD COLUMN no_auto BOOLEAN NOT NULL DEFAULT false;
-- auto: this city of the addresses was merged in by itself (the platform's page says "自动")
ALTER TABLE plaza_cities ADD COLUMN auto BOOLEAN NOT NULL DEFAULT false;
-- how close the middles of two cities are for them to merge by themselves; 0: never
ALTER TABLE plaza_countries ADD COLUMN merge_km INT NOT NULL DEFAULT 30 CHECK (merge_km BETWEEN 0 AND 100);

-- what the platform did by hand stays: the cities it merged, and those it split out
UPDATE plazas p SET no_auto = true
    WHERE (SELECT count(*) FROM plaza_cities pc WHERE pc.plaza_id = p.id) > 1
       OR p.id IN (SELECT (l.detail->>'new')::bigint FROM admin_audit_logs l
                   WHERE l.action = 'plaza.split' AND jsonb_typeof(l.detail->'new') = 'number');

-- +goose Down
ALTER TABLE plaza_countries DROP COLUMN IF EXISTS merge_km;
ALTER TABLE plaza_cities DROP COLUMN IF EXISTS auto;
ALTER TABLE plazas DROP COLUMN IF EXISTS no_auto;
