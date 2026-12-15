-- +goose Up
-- Chain stores, first batch (docs/CHAIN_DESIGN.md §5, §6, §11, §18.1): the
-- head office of a merchant with two or more stores. Its people have a head
-- office role (总部角色): the boss (老板, every store, everything), the head
-- office's administrator (总部管理员, what the boss ticked), the area manager
-- (区域经理, the stores of their groups) and finance (财务, looks only).
-- The roles reach the stores as rows of user_branch_roles marked with via, so
-- every page of a store's back office sees them as it sees its own staff: the
-- boss as an owner in every store, the administrator as a manager in every
-- store, the area manager as a manager in the stores of their groups; finance
-- has no store rows. A store's own role underneath (a cashier who becomes the
-- area manager of their store) is kept in base_role and comes back when the
-- head office role goes.

CREATE TABLE store_groups (
    id           BIGSERIAL PRIMARY KEY,
    merchant_id  BIGINT NOT NULL REFERENCES merchants(id),
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 40),
    -- by where they are (马尼拉区) or by what they are (机场店)
    kind         TEXT NOT NULL DEFAULT 'area' CHECK (kind IN ('area', 'type')),
    position     INT NOT NULL DEFAULT 0,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (merchant_id, name)
);

CREATE TABLE store_group_members (
    group_id   BIGINT NOT NULL REFERENCES store_groups(id) ON DELETE CASCADE,
    branch_id  BIGINT NOT NULL REFERENCES branches(id) ON DELETE CASCADE,
    PRIMARY KEY (group_id, branch_id)
);
CREATE INDEX store_group_members_branch ON store_group_members (branch_id);

CREATE TABLE merchant_roles (
    merchant_id  BIGINT NOT NULL REFERENCES merchants(id),
    user_id      BIGINT NOT NULL REFERENCES users(id),
    role         TEXT NOT NULL CHECK (role IN ('boss', 'admin', 'area', 'finance')),
    -- the area manager's groups, or the groups finance looks at (none = all)
    group_ids    BIGINT[] NOT NULL DEFAULT '{}',
    -- what the boss allowed the administrator (hq.* codes)
    perms        TEXT[] NOT NULL DEFAULT '{}',
    created_by   BIGINT REFERENCES users(id),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (merchant_id, user_id)
);
CREATE INDEX merchant_roles_user ON merchant_roles (user_id);

-- what the head office did: roles, groups, stores
CREATE TABLE hq_log (
    id           BIGSERIAL PRIMARY KEY,
    merchant_id  BIGINT NOT NULL REFERENCES merchants(id),
    actor_id     BIGINT REFERENCES users(id),
    action       TEXT NOT NULL,
    detail       JSONB NOT NULL DEFAULT '{}',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX hq_log_merchant ON hq_log (merchant_id, id DESC);

ALTER TABLE user_branch_roles
    ADD COLUMN via TEXT CHECK (via IN ('boss', 'admin', 'area')),
    ADD COLUMN base_role TEXT CHECK (base_role IN ('owner', 'manager', 'cashier', 'staff')),
    ADD CONSTRAINT user_branch_roles_base CHECK (via IS NOT NULL OR base_role IS NULL);

-- the platform may stop a merchant from opening stores itself, or cap them (§15)
ALTER TABLE merchants
    ADD COLUMN self_open BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN max_stores INT CHECK (max_stores IS NULL OR max_stores >= 1);

-- since when a store has been paused, for the head office's "暂停超过 1 小时"
ALTER TABLE branches ADD COLUMN paused_at TIMESTAMPTZ;
UPDATE branches SET paused_at = now() WHERE paused;

-- +goose StatementBegin
CREATE FUNCTION branches_paused_at() RETURNS trigger AS $$
BEGIN
    IF NOT NEW.paused THEN
        NEW.paused_at := NULL;
    ELSIF TG_OP = 'INSERT' THEN
        NEW.paused_at := now();
    ELSIF NOT OLD.paused THEN
        NEW.paused_at := now();
    END IF;
    RETURN NEW;
END $$ LANGUAGE plpgsql;
-- +goose StatementEnd
CREATE TRIGGER branches_paused_at BEFORE INSERT OR UPDATE OF paused ON branches
    FOR EACH ROW EXECUTE FUNCTION branches_paused_at();

-- The bosses: whoever owns every store of the merchant today; a merchant
-- with no such person takes the owners of its first store.
INSERT INTO merchant_roles (merchant_id, user_id, role)
SELECT b.merchant_id, r.user_id, 'boss'
FROM user_branch_roles r JOIN branches b ON b.id = r.branch_id
WHERE b.deleted_at IS NULL AND r.role = 'owner'
GROUP BY b.merchant_id, r.user_id
HAVING count(*) = (SELECT count(*) FROM branches x WHERE x.merchant_id = b.merchant_id AND x.deleted_at IS NULL);

INSERT INTO merchant_roles (merchant_id, user_id, role)
SELECT b.merchant_id, r.user_id, 'boss'
FROM user_branch_roles r JOIN branches b ON b.id = r.branch_id
WHERE r.role = 'owner' AND b.deleted_at IS NULL
  AND b.id = (SELECT min(x.id) FROM branches x WHERE x.merchant_id = b.merchant_id AND x.deleted_at IS NULL)
  AND NOT EXISTS (SELECT 1 FROM merchant_roles m WHERE m.merchant_id = b.merchant_id)
ON CONFLICT DO NOTHING;

-- A boss owns every store; those rows are the head office's now. The role
-- each had there before is kept underneath (base_role).
UPDATE user_branch_roles r SET via = 'boss', base_role = r.role, role = 'owner'
FROM branches b, merchant_roles m
WHERE b.id = r.branch_id AND m.merchant_id = b.merchant_id AND m.user_id = r.user_id AND m.role = 'boss';

INSERT INTO user_branch_roles (user_id, branch_id, role, via)
SELECT m.user_id, b.id, 'owner', 'boss'
FROM merchant_roles m JOIN branches b ON b.merchant_id = m.merchant_id AND b.deleted_at IS NULL
WHERE m.role = 'boss'
ON CONFLICT (user_id, branch_id) DO NOTHING;

-- +goose Down
UPDATE user_branch_roles SET role = base_role WHERE base_role IS NOT NULL;
-- the rows Up gave a boss at stores where they had no role go too: left
-- behind, they were plain owner rows once via is dropped (review 5b80f72 M3-4)
DELETE FROM user_branch_roles WHERE via IN ('admin', 'area', 'boss') AND base_role IS NULL;
ALTER TABLE user_branch_roles DROP CONSTRAINT user_branch_roles_base, DROP COLUMN via, DROP COLUMN base_role;
DROP TRIGGER branches_paused_at ON branches;
DROP FUNCTION branches_paused_at();
ALTER TABLE branches DROP COLUMN paused_at;
ALTER TABLE merchants DROP COLUMN self_open, DROP COLUMN max_stores;
DROP TABLE hq_log;
DROP TABLE merchant_roles;
DROP TABLE store_group_members;
DROP TABLE store_groups;
