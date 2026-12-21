-- +goose Up
-- 店铺统计 (docs/FAIL_WASTE_STATS_DESIGN.md §4.1, Q6): report.view, managers
-- have it by default, so a store whose owner saved its roles before it
-- existed gives it to its managers.
UPDATE branch_role_perms SET perms = array_append(perms, 'report.view')
WHERE role = 'manager' AND NOT 'report.view' = ANY (perms);
UPDATE hq_role_perms SET perms = array_append(perms, 'report.view')
WHERE role = 'manager' AND NOT 'report.view' = ANY (perms);

-- +goose Down
UPDATE hq_role_perms SET perms = array_remove(perms, 'report.view');
UPDATE branch_role_perms SET perms = array_remove(perms, 'report.view');
