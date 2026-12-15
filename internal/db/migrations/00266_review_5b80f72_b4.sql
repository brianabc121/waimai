-- +goose Up
-- Review 5b80f72, batch 4 (who may do and see what).

-- M2-4: a store whose owner changed what a role may do has a row of its own
-- (branch_role_perms), and the role then has exactly what the row lists. A
-- permission that came later and that the role has by default was added to
-- those rows only for some (order.progress … group.manage); for the ones
-- below it was not, so at such a store managers and order takers could not
-- use the new feature while the store next door, which changed nothing,
-- could. A row saved before the permission existed here gets it now, where
-- the role has it by default and what it needs is there. "Before it existed
-- here" is before its migration ran on this database: a row saved after that
-- is the owner's choice and stays as it is.
-- +goose StatementBegin
DO $$
DECLARE
    p RECORD;
    born TIMESTAMPTZ;
BEGIN
    FOR p IN SELECT * FROM (VALUES
        (1, 'chat.rider_view', 97, '{manager}'::text[], NULL::text),
        (2, 'post.write', 119, '{manager}', NULL),
        (3, 'hire.manage', 130, '{manager}', NULL),
        (4, 'service.orders', 167, '{manager,cashier}', NULL),
        (5, 'service.schedule', 167, '{manager}', 'service.orders'),
        (6, 'parcel.inbound', 173, '{manager,cashier}', NULL),
        (7, 'parcel.pack', 173, '{manager,cashier}', NULL),
        (8, 'parcel.pickup', 173, '{manager,cashier}', NULL),
        (9, 'parcel.batch', 173, '{manager}', NULL),
        (10, 'parcel.lines', 173, '{manager}', NULL),
        (11, 'parcel.claims', 175, '{manager}', NULL),
        (12, 'training.manage', 191, '{manager}', NULL),
        (13, 'training.signoff', 191, '{manager}', NULL),
        (14, 'checklist.view', 195, '{manager}', NULL),
        (15, 'checklist.manage', 195, '{manager}', 'checklist.view'),
        (16, 'request.approve', 199, '{manager}', NULL),
        (17, 'rota.manage', 201, '{manager}', NULL),
        (18, 'request.pay', 203, '{manager}', NULL),
        (19, 'discipline.manage', 205, '{manager}', NULL),
        (20, 'inventory.daily', 213, '{manager}', NULL),
        (21, 'inventory.manage', 213, '{manager}', 'inventory.daily'),
        (22, 'inventory.return_confirm', 252, '{manager}', 'inventory.daily')
    ) AS t(n, code, version, roles, needs) ORDER BY n LOOP
        SELECT min(tstamp) INTO born FROM goose_db_version WHERE version_id = p.version AND is_applied;
        UPDATE branch_role_perms SET perms = array_append(perms, p.code)
        WHERE role = ANY (p.roles) AND NOT p.code = ANY (perms) AND updated_at < coalesce(born, now())
            AND (p.needs IS NULL OR p.needs = ANY (perms));
    END LOOP;
END $$;
-- +goose StatementEnd

-- B11-2: the readings of pictures a store took out of an import again. The
-- day's readings were counted from the pictures of the imports alone, so a
-- picture read and taken out was no longer counted, and the store could have
-- one read after another all day. What a picture that is taken out had cost
-- is kept here, at the time the picture was added, and counts for the day
-- like the picture did.
CREATE TABLE menu_vision_spent (
    id        BIGSERIAL PRIMARY KEY,
    branch_id BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    readings  INT NOT NULL CHECK (readings > 0),
    spent_at  TIMESTAMPTZ NOT NULL
);
CREATE INDEX menu_vision_spent_branch ON menu_vision_spent (branch_id, spent_at);

-- +goose Down
DROP TABLE menu_vision_spent;
-- nothing to take back: which rows got a permission here is not kept, and
-- taking it from every row would take it from stores that ticked it themselves
SELECT 1;
