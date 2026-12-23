package app

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// The head office of a chain (docs/CHAIN_DESIGN.md §5, §11.2): a merchant
// with two or more stores has one, and its people have a head office role.
//
//   - boss (老板): every store, everything; owner in every store.
//   - admin (总部管理员): every store, what the boss ticked; a manager in
//     every store, with that store's manager permissions.
//   - area (区域经理): the stores of their groups; a manager there.
//   - finance (财务): looks at the head office's home, the takings and the
//     bills of every store (or of some groups); no store role.
//
// A head office role reaches the stores as rows of user_branch_roles marked
// with via (syncHQRoles), so every page of a store sees those people as its
// own owner or manager. A store's own role underneath stays in base_role.

const (
	HQBoss    = "boss"
	HQAdmin   = "admin"
	HQArea    = "area"
	HQFinance = "finance"
)

// What the head office's people may do there. The boss has all of them, and
// only the boss gives head office roles; the administrator has what the
// boss ticked; area managers and finance have a fixed set.
const (
	PermHQStores  = "hq.stores"  // 门店和门店组：分组、改门店组
	PermHQOpen    = "hq.open"    // 开分店、关店
	PermHQStaff   = "hq.staff"   // 人员：加到别的店
	PermHQPerms   = "hq.perms"   // 门店角色权限表下发
	PermHQFinance = "hq.finance" // 对账、账单（合并看）
	PermHQItems   = "hq.items"   // 商品库、价格方案、下发（第二批）
	PermHQBrands  = "hq.brands"  // 品牌、分店、会员（第三批）
	// PermHQPromos (hq_promos.go): 活动和优惠券（第四批）
	// PermHQWallet (chain_wallet.go): 钱包全连锁通用还是各店分开（第五批）
	// PermHQSettings (hq_settings.go): 下发设置（第五批下）
)

// HQPermCatalog is every permission the boss can give an administrator, in
// the order the page lists them.
var HQPermCatalog = []string{PermHQStores, PermHQOpen, PermHQItems, PermHQBrands, PermHQPromos, PermHQStaff, PermHQPerms, PermHQFinance,
	PermHQWallet, PermHQSettings}

// what an administrator has until the boss changes it: not opening or
// closing stores (§5.1), nor putting the stores' wallets together (§9.2)
var hqAdminDefault = []string{PermHQStores, PermHQItems, PermHQBrands, PermHQPromos, PermHQStaff, PermHQPerms, PermHQFinance,
	PermHQSettings}

func hqPermsFor(role string, ticked []string) []string {
	switch role {
	case HQBoss:
		return slices.Clone(HQPermCatalog)
	case HQAdmin:
		out := []string{}
		for _, p := range HQPermCatalog {
			if slices.Contains(ticked, p) {
				out = append(out, p)
			}
		}
		return out
	case HQArea:
		return []string{PermHQStaff, PermHQFinance}
	case HQFinance:
		return []string{PermHQFinance}
	}
	return []string{}
}

// HQRole is the person's place in one merchant's head office, as the pages
// read it.
type HQRole struct {
	MerchantID   int64  `json:"merchant_id"`
	MerchantName string `json:"merchant_name"`
	Role         string `json:"role"`
	// Perms is what the role may do at the head office.
	Perms []string `json:"perms"`
	// GroupIDs: the area manager's groups (finance's too; none = all).
	GroupIDs []int64 `json:"group_ids"`
	// Branches is the stores the role reaches; Stores how many the merchant has.
	Branches []int64 `json:"branches"`
	Stores   int     `json:"stores"`
	// FeeLock: the merchant can only look for what it owes the platform
	// (docs/PLATFORM_FEE_DESIGN.md §4.9); nil while it works.
	FeeLock   *FeeLock `json:"fee_lock,omitempty"`
	feeLocked bool
	// Groups names the area manager's groups, for "总部 · 区域经理（马尼拉区）".
	Groups []string `json:"groups"`
	// AllStores: an open API key's (Role "api") that reaches every store
	// (docs/OPEN_API_DESIGN.md §5.2).
	AllStores bool `json:"-"`
}

// loadHQRoles reads a person's head office roles. Only merchants with two or
// more stores have a head office (Q2): with one, it would be one more page
// over the same store.
func loadHQRoles(ctx context.Context, q Querier, userID int64) ([]HQRole, error) {
	out := []HQRole{}
	err := rowsEach(ctx, q, `SELECT m.merchant_id, mm.name, m.role, m.perms, m.group_ids,
			(SELECT count(*) FROM branches b WHERE b.merchant_id = m.merchant_id AND b.deleted_at IS NULL), mm.hq_kept,
			fee_locked(m.merchant_id) IS NOT NULL
		FROM merchant_roles m JOIN merchants mm ON mm.id = m.merchant_id
		WHERE m.user_id = $1 AND mm.deleted_at IS NULL ORDER BY m.merchant_id`, []any{userID}, func(r pgx.Rows) error {
		var h HQRole
		var ticked []string
		var kept bool
		if err := r.Scan(&h.MerchantID, &h.MerchantName, &h.Role, &ticked, &h.GroupIDs, &h.Stores, &kept, &h.feeLocked); err != nil {
			return err
		}
		// a chain closed down to one store keeps it: what it locked there is
		// still its to undo (review 5b80f72 B10-3)
		if h.Stores < 1 || h.Stores < 2 && !kept {
			return nil
		}
		if h.GroupIDs == nil {
			h.GroupIDs = []int64{}
		}
		h.Perms = hqPermsFor(h.Role, ticked)
		out = append(out, h)
		return nil
	})
	if err != nil {
		return nil, err
	}
	for i := range out {
		h := &out[i]
		var err error
		if h.Branches, err = hqReach(ctx, q, h.MerchantID, h.Role, h.GroupIDs); err != nil {
			return nil, err
		}
		h.Groups = []string{}
		if len(h.GroupIDs) > 0 {
			if err := rowsEach(ctx, q, `SELECT name FROM store_groups WHERE merchant_id = $1 AND id = ANY($2) ORDER BY position, id`,
				[]any{h.MerchantID, h.GroupIDs}, func(r pgx.Rows) error {
					var n string
					if err := r.Scan(&n); err != nil {
						return err
					}
					h.Groups = append(h.Groups, n)
					return nil
				}); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// hqReach is the stores a head office role reaches: the area manager's
// groups, finance's groups when it has some, otherwise every store.
func hqReach(ctx context.Context, q Querier, merchantID int64, role string, groups []int64) ([]int64, error) {
	ids := []int64{}
	sql := `SELECT b.id FROM branches b WHERE b.merchant_id = $1 AND b.deleted_at IS NULL`
	args := []any{merchantID}
	if role == HQArea || role == HQFinance && len(groups) > 0 {
		sql += ` AND EXISTS (SELECT 1 FROM store_group_members gm WHERE gm.branch_id = b.id AND gm.group_id = ANY($2))`
		args = append(args, groups)
	}
	err := rowsEach(ctx, q, sql+` ORDER BY b.id`, args, func(r pgx.Rows) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
		return nil
	})
	return ids, err
}

// HQRoleOf returns the person's head office role at a merchant, or nil.
func (u *User) HQRoleOf(merchantID int64) *HQRole {
	for i := range u.HQ {
		if u.HQ[i].MerchantID == merchantID {
			return &u.HQ[i]
		}
	}
	return nil
}

// HQScope is what a head office request may reach.
type HQScope struct {
	MerchantID int64
	UserID     int64
	Role       string
	Perms      []string
	// Branches is the stores in reach; All says they are every store.
	Branches []int64
	All      bool
	// ReadOnly: the platform looking at the head office.
	ReadOnly bool
}

func (s *HQScope) Can(perm string) bool { return slices.Contains(s.Perms, perm) }
func (s *HQScope) Has(branchID int64) bool {
	return slices.Contains(s.Branches, branchID)
}

var errNoHQ = Err(http.StatusNotFound, "NOT_FOUND", "not found")

// HQScopeFor works out what the person may reach at a merchant's head office.
// The platform's administrator looks at any head office as its boss would,
// read only.
func (a *App) HQScopeFor(ctx context.Context, u *User, merchantID int64) (*HQScope, error) {
	if h := u.HQRoleOf(merchantID); h != nil {
		s := &HQScope{MerchantID: merchantID, UserID: u.ID, Role: h.Role, Perms: h.Perms, Branches: h.Branches,
			All: h.Role == HQBoss || h.Role == HQAdmin || h.Role == HQFinance && len(h.GroupIDs) == 0 || h.Role == RoleAPI && h.AllStores}
		return s, nil
	}
	if !u.PlatformView() {
		return nil, errNoHQ
	}
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM branches b JOIN merchants m ON m.id = b.merchant_id
		WHERE b.merchant_id = $1 AND b.deleted_at IS NULL AND m.deleted_at IS NULL`, merchantID).Scan(&n); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, errNoHQ
	}
	ids, err := hqReach(ctx, a.DB, merchantID, HQBoss, nil)
	if err != nil {
		return nil, err
	}
	return &HQScope{MerchantID: merchantID, UserID: u.ID, Role: HQBoss, Perms: hqPermsFor(HQBoss, nil), Branches: ids, All: true, ReadOnly: true}, nil
}

// The store role a head office role brings (§5.2): the boss owns every
// store; the administrator and the area manager are managers.
func hqStoreRole(role string) (string, bool) {
	switch role {
	case HQBoss:
		return "owner", true
	case HQAdmin, HQArea:
		return "manager", true
	}
	return "", false
}

func roleRank(role string) int {
	switch role {
	case "owner":
		return 4
	case "manager":
		return 3
	case "cashier":
		return 2
	case "staff":
		return 1
	}
	return 0
}

// syncHQRoles brings the store roles of a merchant's head office people in
// line with merchant_roles and the store groups. Call it in the transaction
// that changed a head office role, a group's stores or the stores.
//
//   - a store role the head office brings is a row with via set;
//   - where the person already has a role of their own that is as high or
//     lower, the head office's takes its place and theirs is kept in
//     base_role; one of their own that is higher stays as it is;
//   - when the head office role goes, the role of their own comes back, or
//     the row goes.
func syncHQRoles(ctx context.Context, tx pgx.Tx, merchantID int64) error {
	type key struct{ user, branch int64 }
	type want struct{ role, via string }
	desired := map[key]want{}
	type held struct {
		user   int64
		role   string
		groups []int64
	}
	var people []held
	if err := rowsEach(ctx, tx, `SELECT m.user_id, m.role, m.group_ids FROM merchant_roles m JOIN users u ON u.id = m.user_id
		WHERE m.merchant_id = $1 AND u.deleted_at IS NULL FOR UPDATE OF m`, []any{merchantID}, func(r pgx.Rows) error {
		var h held
		if err := r.Scan(&h.user, &h.role, &h.groups); err != nil {
			return err
		}
		people = append(people, h)
		return nil
	}); err != nil {
		return err
	}
	for _, p := range people {
		role, ok := hqStoreRole(p.role)
		if !ok {
			continue
		}
		ids, err := hqReach(ctx, tx, merchantID, p.role, p.groups)
		if err != nil {
			return err
		}
		for _, b := range ids {
			desired[key{p.user, b}] = want{role, p.role}
		}
	}
	type row struct {
		role      string
		via, base *string
	}
	have := map[key]row{}
	if err := rowsEach(ctx, tx, `SELECT r.user_id, r.branch_id, r.role, r.via, r.base_role FROM user_branch_roles r
		JOIN branches b ON b.id = r.branch_id WHERE b.merchant_id = $1 AND b.deleted_at IS NULL FOR UPDATE OF r`,
		[]any{merchantID}, func(r pgx.Rows) error {
			var k key
			var x row
			if err := r.Scan(&k.user, &k.branch, &x.role, &x.via, &x.base); err != nil {
				return err
			}
			have[k] = x
			return nil
		}); err != nil {
		return err
	}
	changed := map[int64][]int64{}
	note := func(k key) { changed[k.branch] = append(changed[k.branch], k.user) }
	for k, d := range desired {
		e, ok := have[k]
		switch {
		case !ok:
			if _, err := tx.Exec(ctx, `INSERT INTO user_branch_roles (user_id, branch_id, role, via) VALUES ($1,$2,$3,$4)`,
				k.user, k.branch, d.role, d.via); err != nil {
				return err
			}
			note(k)
		case e.via == nil:
			if roleRank(d.role) < roleRank(e.role) {
				continue
			}
			if _, err := tx.Exec(ctx, `UPDATE user_branch_roles SET role=$3, via=$4, base_role=$5 WHERE user_id=$1 AND branch_id=$2`,
				k.user, k.branch, d.role, d.via, e.role); err != nil {
				return err
			}
			note(k)
		case e.base != nil && roleRank(*e.base) > roleRank(d.role):
			// their own role is higher than the head office's now
			if _, err := tx.Exec(ctx, `UPDATE user_branch_roles SET role=base_role, via=NULL, base_role=NULL WHERE user_id=$1 AND branch_id=$2`,
				k.user, k.branch); err != nil {
				return err
			}
			note(k)
		case e.role != d.role || *e.via != d.via:
			if _, err := tx.Exec(ctx, `UPDATE user_branch_roles SET role=$3, via=$4 WHERE user_id=$1 AND branch_id=$2`,
				k.user, k.branch, d.role, d.via); err != nil {
				return err
			}
			note(k)
		}
	}
	for k, e := range have {
		if e.via == nil {
			continue
		}
		if _, ok := desired[k]; ok {
			continue
		}
		var err error
		if e.base != nil {
			_, err = tx.Exec(ctx, `UPDATE user_branch_roles SET role=base_role, via=NULL, base_role=NULL WHERE user_id=$1 AND branch_id=$2`,
				k.user, k.branch)
		} else {
			_, err = tx.Exec(ctx, `DELETE FROM user_branch_roles WHERE user_id=$1 AND branch_id=$2`, k.user, k.branch)
		}
		if err != nil {
			return err
		}
		note(k)
	}
	for b, users := range changed {
		if err := notify(ctx, tx, Event{BranchID: b, Reauth: users}); err != nil {
			return err
		}
	}
	return nil
}

// makeBoss makes the person a boss of the merchant: its first owner when a
// merchant is opened.
func makeBoss(ctx context.Context, tx pgx.Tx, merchantID, userID int64) error {
	if _, err := tx.Exec(ctx, `INSERT INTO merchant_roles (merchant_id, user_id, role) VALUES ($1,$2,'boss')
		ON CONFLICT (merchant_id, user_id) DO UPDATE SET role='boss', group_ids='{}', perms='{}', updated_at=now()`,
		merchantID, userID); err != nil {
		return err
	}
	return syncHQRoles(ctx, tx, merchantID)
}

func hqLog(ctx context.Context, tx pgx.Tx, merchantID, actorID int64, action string, detail any) error {
	var by *int64
	if actorID > 0 {
		by = &actorID
	}
	_, err := tx.Exec(ctx, `INSERT INTO hq_log (merchant_id, actor_id, action, detail) VALUES ($1,$2,$3,$4)`,
		merchantID, by, action, jsonOf(detail))
	return err
}

// ---------- the head office's roles page (§11.2) ----------

// HQPerson is one person on the roles page.
type HQPerson struct {
	UserID      int64    `json:"user_id"`
	Username    string   `json:"username"`
	DisplayName string   `json:"display_name"`
	Phone       string   `json:"phone"`
	Active      bool     `json:"active"`
	Role        string   `json:"role"`
	GroupIDs    []int64  `json:"group_ids"`
	Perms       []string `json:"perms"`
	// Stores is how many stores the role reaches.
	Stores int `json:"stores"`
}

type HQRoles struct {
	People  []HQPerson `json:"people"`
	Catalog []string   `json:"catalog"`
	Default []string   `json:"default"`
}

// ListHQRoles lists the merchant's head office people, bosses first. Whoever
// is kept to some stores (an area manager, finance with groups) reads who
// they are and what role they have, as on any staff board, but not how to
// sign in as them or reach them, nor what the boss ticked for each: the
// user names, the phone numbers and the ticks are for those who reach every
// store, and one's own line (review 5b80f72 B10-9).
func (a *App) ListHQRoles(ctx context.Context, s *HQScope) (*HQRoles, error) {
	out := &HQRoles{People: []HQPerson{}, Catalog: HQPermCatalog, Default: hqAdminDefault}
	err := rowsEach(ctx, a.DB, `SELECT u.id, u.username, u.display_name, u.phone, u.active, m.role, m.group_ids, m.perms
		FROM merchant_roles m JOIN users u ON u.id = m.user_id
		WHERE m.merchant_id = $1 AND u.deleted_at IS NULL
		ORDER BY array_position(ARRAY['boss','admin','area','finance'], m.role), u.display_name, u.id`, []any{s.MerchantID}, func(r pgx.Rows) error {
		var p HQPerson
		var ticked []string
		if err := r.Scan(&p.UserID, &p.Username, &p.DisplayName, &p.Phone, &p.Active, &p.Role, &p.GroupIDs, &ticked); err != nil {
			return err
		}
		p.Perms = hqPermsFor(p.Role, ticked)
		if !s.All && p.UserID != s.UserID {
			p.Username, p.Phone, p.Perms = "", "", []string{}
		}
		out.People = append(out.People, p)
		return nil
	})
	if err != nil {
		return nil, err
	}
	for i := range out.People {
		p := &out.People[i]
		ids, err := hqReach(ctx, a.DB, s.MerchantID, p.Role, p.GroupIDs)
		if err != nil {
			return nil, err
		}
		p.Stores = len(ids)
	}
	return out, nil
}

// HQRoleInput gives a person a head office role. UserID is someone who
// works at one of the merchant's stores already, or 0 with New for an
// account of the head office's own (finance, say, who is at no store).
type HQRoleInput struct {
	UserID   int64    `json:"user_id"`
	New      *NewUser `json:"new"`
	Role     string   `json:"role"`
	GroupIDs []int64  `json:"group_ids"`
	Perms    []string `json:"perms"`
}

var errBossOnly = Err(http.StatusForbidden, "BOSS_ONLY", "only the boss gives head office roles")

// SaveHQRole gives or changes a head office role (the boss only, §5.1).
func (a *App) SaveHQRole(ctx context.Context, s *HQScope, in HQRoleInput) (int64, error) {
	if s.Role != HQBoss || s.ReadOnly {
		return 0, errBossOnly
	}
	switch in.Role {
	case HQBoss, HQAdmin, HQArea, HQFinance:
	default:
		return 0, ErrValidation("role must be boss, admin, area or finance")
	}
	in.GroupIDs = uniqueIDs(in.GroupIDs)
	if in.Role == HQArea && len(in.GroupIDs) == 0 {
		return 0, Err(http.StatusUnprocessableEntity, "HQ_AREA_GROUPS", "an area manager needs at least one store group")
	}
	if in.Role == HQBoss || in.Role == HQAdmin {
		in.GroupIDs = []int64{}
	}
	perms := []string{}
	if in.Role == HQAdmin {
		for _, p := range in.Perms {
			if !slices.Contains(HQPermCatalog, p) {
				return 0, ErrValidation("unknown permission " + p)
			}
		}
		perms = hqPermsFor(HQAdmin, in.Perms)
	}
	uid := in.UserID
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		if len(in.GroupIDs) > 0 {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM store_groups WHERE merchant_id=$1 AND id = ANY($2)`,
				s.MerchantID, in.GroupIDs).Scan(&n); err != nil {
				return err
			}
			if n != len(in.GroupIDs) {
				return ErrNotFound
			}
		}
		if uid == 0 {
			if in.New == nil {
				return ErrValidation("choose a person or give a new account")
			}
			var err error
			if uid, err = createHQUser(ctx, tx, *in.New); err != nil {
				return err
			}
		} else {
			// someone of this merchant's stores, or already of its head office
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_branch_roles r JOIN branches b ON b.id = r.branch_id
					WHERE r.user_id=$2 AND b.merchant_id=$1 AND b.deleted_at IS NULL)
				OR EXISTS (SELECT 1 FROM merchant_roles WHERE merchant_id=$1 AND user_id=$2)`, s.MerchantID, uid).Scan(&ok); err != nil {
				return err
			}
			var gone bool
			if err := tx.QueryRow(ctx, `SELECT deleted_at IS NOT NULL OR is_platform_admin FROM users WHERE id=$1`, uid).Scan(&gone); err != nil && !isNoRows(err) {
				return err
			}
			if !ok || gone {
				return ErrNotFound
			}
		}
		var was string
		err := tx.QueryRow(ctx, `SELECT role FROM merchant_roles WHERE merchant_id=$1 AND user_id=$2`, s.MerchantID, uid).Scan(&was)
		if err != nil && !isNoRows(err) {
			return err
		}
		if was == HQBoss && in.Role != HQBoss {
			if err := keepABoss(ctx, tx, s.MerchantID, uid); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO merchant_roles (merchant_id, user_id, role, group_ids, perms, created_by)
			VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (merchant_id, user_id) DO UPDATE SET role=EXCLUDED.role, group_ids=EXCLUDED.group_ids,
				perms=EXCLUDED.perms, updated_at=now()`, s.MerchantID, uid, in.Role, in.GroupIDs, perms, s.UserID); err != nil {
			return err
		}
		if err := syncHQRoles(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, s.UserID, "role.save", map[string]any{"user_id": uid, "role": in.Role, "from": was,
			"group_ids": in.GroupIDs, "perms": perms})
	})
	return uid, err
}

// DeleteHQRole takes a person's head office role away; the store roles it
// brought go, and their own come back.
func (a *App) DeleteHQRole(ctx context.Context, s *HQScope, userID int64) error {
	if s.Role != HQBoss || s.ReadOnly {
		return errBossOnly
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		var was string
		err := tx.QueryRow(ctx, `SELECT role FROM merchant_roles WHERE merchant_id=$1 AND user_id=$2`, s.MerchantID, userID).Scan(&was)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if was == HQBoss {
			if err := keepABoss(ctx, tx, s.MerchantID, userID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM merchant_roles WHERE merchant_id=$1 AND user_id=$2`, s.MerchantID, userID); err != nil {
			return err
		}
		if err := syncHQRoles(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, s.UserID, "role.delete", map[string]any{"user_id": userID, "role": was})
	})
}

// lockHQ makes changes to one merchant's head office wait for each other.
func lockHQ(ctx context.Context, tx pgx.Tx, merchantID int64) error {
	var gone bool
	err := tx.QueryRow(ctx, `SELECT deleted_at IS NOT NULL FROM merchants WHERE id=$1 FOR UPDATE`, merchantID).Scan(&gone)
	if isNoRows(err) || gone {
		return ErrNotFound
	}
	return err
}

// keepABoss refuses to leave the merchant without an active boss.
func keepABoss(ctx context.Context, tx pgx.Tx, merchantID, leaving int64) error {
	var others int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM merchant_roles m JOIN users u ON u.id = m.user_id
		WHERE m.merchant_id=$1 AND m.role='boss' AND u.active AND u.deleted_at IS NULL AND u.id <> $2`, merchantID, leaving).Scan(&others); err != nil {
		return err
	}
	if others == 0 {
		return Err(http.StatusConflict, "LAST_BOSS", "the head office needs at least one boss")
	}
	return nil
}

// createHQUser opens an account of the head office's own, at no store.
func createHQUser(ctx context.Context, tx pgx.Tx, in NewUser) (int64, error) {
	in.Username = strings.ToLower(strings.TrimSpace(in.Username))
	if !usernameRe.MatchString(in.Username) {
		return 0, ErrValidation("username must be 3-32 chars of a-z, 0-9, _ . -")
	}
	if strings.TrimSpace(in.DisplayName) == "" {
		return 0, ErrValidation("display_name is required")
	}
	// the head office's people type their numbers whole (+63…) in the number box
	if strings.TrimSpace(in.Phone) != "" {
		p, err := phoneOf(in.Phone, "", forContact)
		if err != nil {
			return 0, err
		}
		in.Phone = p
	} else {
		in.Phone = ""
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		return 0, err
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO users (username, password_hash, display_name, phone)
		VALUES ($1,$2,$3,$4) ON CONFLICT (username) DO NOTHING RETURNING id`,
		in.Username, hash, strings.TrimSpace(in.DisplayName), in.Phone).Scan(&id)
	if isNoRows(err) {
		return 0, Err(http.StatusConflict, "USERNAME_TAKEN", "username already exists")
	}
	return id, err
}

func uniqueIDs(ids []int64) []int64 {
	out := []int64{}
	for _, id := range ids {
		if id > 0 && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// HQCandidate is someone of the merchant's stores who could get a head
// office role.
type HQCandidate struct {
	UserID      int64  `json:"user_id"`
	DisplayName string `json:"display_name"`
	Username    string `json:"username"`
	Phone       string `json:"phone"`
	// Where: "BGC 店 · 经理、Ortigas 店 · 接单员"
	Where []HQPlace `json:"where"`
}

type HQPlace struct {
	BranchID   int64  `json:"branch_id"`
	BranchName string `json:"branch_name"`
	Role       string `json:"role"`
	Via        string `json:"via"`
}

// HQCandidates lists the people of the merchant's stores who have no head
// office role yet (q narrows by name, sign-in or number), for "加入" on the
// roles page; those who have one are changed on their own row.
func (a *App) HQCandidates(ctx context.Context, s *HQScope, q string) ([]HQCandidate, error) {
	return a.storePeople(ctx, s.MerchantID, q, true)
}

// HQPeople lists the people of the merchant's stores and where they are,
// those with a head office role too (the opening wizard's step 3, §6.3).
func (a *App) HQPeople(ctx context.Context, s *HQScope, q string) ([]HQCandidate, error) {
	return a.storePeople(ctx, s.MerchantID, q, false)
}

func (a *App) storePeople(ctx context.Context, merchantID int64, q string, notHQ bool) ([]HQCandidate, error) {
	q = strings.TrimSpace(q)
	out := []HQCandidate{}
	idx := map[int64]int{}
	err := rowsEach(ctx, a.DB, `SELECT u.id, u.display_name, u.username, u.phone, b.id, b.name, r.role, COALESCE(r.via, '')
		FROM user_branch_roles r JOIN users u ON u.id = r.user_id JOIN branches b ON b.id = r.branch_id
		WHERE b.merchant_id = $1 AND b.deleted_at IS NULL AND u.deleted_at IS NULL AND u.active
		  AND NOT ($3 AND EXISTS (SELECT 1 FROM merchant_roles mr WHERE mr.merchant_id = $1 AND mr.user_id = u.id))
		  AND ($2 = '' OR u.display_name ILIKE '%' || $2 || '%' OR u.username ILIKE '%' || $2 || '%' OR `+phoneHas("u.phone", "$4")+`)
		ORDER BY u.display_name, u.id, b.id LIMIT 400`, []any{merchantID, likeEscape(q), notHQ, phoneSearch(q)}, func(r pgx.Rows) error {
		var c HQCandidate
		var p HQPlace
		if err := r.Scan(&c.UserID, &c.DisplayName, &c.Username, &c.Phone, &p.BranchID, &p.BranchName, &p.Role, &p.Via); err != nil {
			return err
		}
		i, ok := idx[c.UserID]
		if !ok {
			i = len(out)
			idx[c.UserID] = i
			c.Where = []HQPlace{}
			out = append(out, c)
		}
		out[i].Where = append(out[i].Where, p)
		return nil
	})
	return out, err
}

// storeMerchant returns the store's merchant and whether it has one store
// only. A merchant with one store has no head office to go to (Q2): its own
// staff page runs everyone, its owners are its bosses (oneStoreBosses).
func storeMerchant(ctx context.Context, tx pgx.Tx, branchID int64) (merchantID int64, one bool, err error) {
	// a chain closed down to one store is still a chain (B10-3)
	err = tx.QueryRow(ctx, `SELECT b.merchant_id, (SELECT count(*) FROM branches x WHERE x.merchant_id = b.merchant_id AND x.deleted_at IS NULL) <= 1
			AND NOT m.hq_kept
		FROM branches b JOIN merchants m ON m.id = b.merchant_id WHERE b.id=$1`, branchID).Scan(&merchantID, &one)
	return
}

// hqRowHere makes a head office role at a store of a one-store merchant the
// store's own, so that its staff page can change it; at a merchant with a
// head office it refuses (errHQRole).
func hqRowHere(ctx context.Context, tx pgx.Tx, branchID, userID int64) error {
	_, one, err := storeMerchant(ctx, tx, branchID)
	if err != nil {
		return err
	}
	if !one {
		return errHQRole
	}
	_, err = tx.Exec(ctx, `UPDATE user_branch_roles SET via=NULL, base_role=NULL WHERE branch_id=$1 AND user_id=$2`, branchID, userID)
	return err
}

// oneStoreBosses keeps the bosses of a one-store merchant the owners of its
// store, as its staff page appoints and removes them; then, when it opens a
// second store, those owners own it too. A merchant with more stores is
// left alone: its bosses are given at the head office.
func oneStoreBosses(ctx context.Context, tx pgx.Tx, branchID int64) error {
	mid, one, err := storeMerchant(ctx, tx, branchID)
	if err != nil || !one {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM merchant_roles m WHERE m.merchant_id=$1 AND NOT EXISTS (SELECT 1 FROM user_branch_roles r
		JOIN users u ON u.id = r.user_id WHERE r.branch_id=$2 AND r.user_id = m.user_id AND r.role='owner' AND u.deleted_at IS NULL)`,
		mid, branchID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO merchant_roles (merchant_id, user_id, role)
		SELECT $1, r.user_id, 'boss' FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id=$2 AND r.role='owner' AND u.deleted_at IS NULL
		ON CONFLICT (merchant_id, user_id) DO UPDATE SET role='boss', group_ids='{}', perms='{}', updated_at=now()
			WHERE merchant_roles.role <> 'boss'`, mid, branchID); err != nil {
		return err
	}
	return syncHQRoles(ctx, tx, mid)
}
