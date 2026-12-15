package app

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// The head office's table of store role permissions (docs/CHAIN_DESIGN.md
// §11.3, Q22, mockup 12): one table of what a store's managers and order
// takers may do, handed down to every store. A store keeps its own copy
// (branch_role_perms), which is what every check of the store reads; the
// head office's table is where the copies come from. While the head office
// has a table and the boss did not let stores change theirs, a store's
// owner cannot change or copy it (HQ_PERMS). New stores take it when they
// open.

// errHQPerms: the store's table comes from the head office.
var errHQPerms = Err(http.StatusConflict, "HQ_PERMS", "the head office sets this store's role permissions")

// HQPermsStore is one store's copy against the head office's table.
type HQPermsStore struct {
	BranchID int64  `json:"branch_id"`
	Name     string `json:"name"`
	// Same: the store's table is the head office's.
	Same bool `json:"same"`
	// Diff counts the ticks that differ.
	Diff int `json:"diff"`
}

// HQPerms is the head office's 门店权限表 page.
type HQPerms struct {
	Catalog []PermDef `json:"catalog"`
	Cashier []string  `json:"cashier"`
	Manager []string  `json:"manager"`
	// Set: the head office has its own table; until then the page starts
	// from a store's (From).
	Set  bool  `json:"set"`
	From int64 `json:"from"`
	// StoreOwn: store owners may change their copy afterwards.
	StoreOwn  bool           `json:"store_own"`
	UpdatedBy string         `json:"updated_by,omitempty"`
	PushedAt  *time.Time     `json:"pushed_at,omitempty"`
	Stores    []HQPermsStore `json:"stores"`
}

// hqPermsOf reads the head office's table: ok false when it has none.
func hqPermsOf(ctx context.Context, q Querier, merchantID int64) (in RolePermsInput, ok bool, err error) {
	err = rowsEach(ctx, q, `SELECT role, perms FROM hq_role_perms WHERE merchant_id=$1`, []any{merchantID}, func(r pgx.Rows) error {
		var role string
		var p []string
		if err := r.Scan(&role, &p); err != nil {
			return err
		}
		ok = true
		if role == "cashier" {
			in.Cashier = normalizePerms(role, p)
		} else {
			in.Manager = normalizePerms(role, p)
		}
		return nil
	})
	if ok {
		if in.Cashier == nil {
			in.Cashier = DefaultPerms("cashier")
		}
		if in.Manager == nil {
			in.Manager = DefaultPerms("manager")
		}
	}
	return
}

// StorePermsHQ is what a store's own table page says about the head office.
type StorePermsHQ struct {
	// Locked: the store cannot change its table.
	Locked   bool       `json:"locked"`
	PushedAt *time.Time `json:"pushed_at,omitempty"`
}

// storePermsHQ says whether the head office hands this store its table, and
// whether the store may change it. A merchant with one store has no head
// office (Q2): its table is the store's own.
func storePermsHQ(ctx context.Context, q Querier, branchID int64) (*StorePermsHQ, error) {
	var set, own, kept bool
	var stores int
	var at *time.Time
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hq_role_perms p WHERE p.merchant_id = m.id), m.store_perms_own, m.perms_pushed_at,
			(SELECT count(*) FROM branches x WHERE x.merchant_id = m.id AND x.deleted_at IS NULL), m.hq_kept
		FROM branches b JOIN merchants m ON m.id = b.merchant_id WHERE b.id=$1`, branchID).Scan(&set, &own, &at, &stores, &kept)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil || !set || stores < 2 && !kept {
		return nil, err
	}
	return &StorePermsHQ{Locked: !own, PushedAt: at}, nil
}

// storePermsLocked refuses a store's own change of its table while the head
// office keeps it (Q22).
func storePermsLocked(ctx context.Context, q Querier, branchID int64) error {
	h, err := storePermsHQ(ctx, q, branchID)
	if err != nil {
		return err
	}
	if h != nil && h.Locked {
		return errHQPerms
	}
	return nil
}

// HQPermsTable is the page: the head office's table, or while it has none a
// store's (from, 0: the first store), and how each store's copy stands.
func (a *App) HQPermsTable(ctx context.Context, s *HQScope, from int64) (*HQPerms, error) {
	if !s.Can(PermHQPerms) {
		return nil, errHQForbidden
	}
	out := &HQPerms{Catalog: PermCatalog, Stores: []HQPermsStore{}}
	in, ok, err := hqPermsOf(ctx, a.DB, s.MerchantID)
	if err != nil {
		return nil, err
	}
	var by *string
	if err := a.DB.QueryRow(ctx, `SELECT m.store_perms_own, m.perms_pushed_at,
			(SELECT u.display_name FROM hq_role_perms p JOIN users u ON u.id = p.updated_by WHERE p.merchant_id = m.id
				ORDER BY p.updated_at DESC LIMIT 1)
		FROM merchants m WHERE m.id=$1`, s.MerchantID).Scan(&out.StoreOwn, &out.PushedAt, &by); err != nil {
		return nil, err
	}
	if by != nil {
		out.UpdatedBy = *by
	}
	stores, err := liveStores(ctx, a.DB, s.MerchantID)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(stores))
	for i, b := range stores {
		ids[i] = b.id
	}
	conf, err := branchPerms(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	if ok {
		out.Set = true
	} else {
		if from == 0 || !slices.Contains(ids, from) {
			if len(ids) == 0 {
				return nil, ErrNotFound
			}
			from = ids[0]
		}
		out.From = from
		in = RolePermsInput{Cashier: permsFor(conf, from, "cashier"), Manager: permsFor(conf, from, "manager")}
	}
	out.Cashier, out.Manager = in.Cashier, in.Manager
	for _, b := range stores {
		st := HQPermsStore{BranchID: b.id, Name: b.name}
		for _, role := range []string{"cashier", "manager"} {
			want := in.Cashier
			if role == "manager" {
				want = in.Manager
			}
			added, removed := diffPerms(permsFor(conf, b.id, role), want)
			st.Diff += len(added) + len(removed)
		}
		st.Same = st.Diff == 0
		out.Stores = append(out.Stores, st)
	}
	return out, nil
}

type liveStore struct {
	id   int64
	name string
}

func liveStores(ctx context.Context, q Querier, merchantID int64) ([]liveStore, error) {
	var out []liveStore
	err := rowsEach(ctx, q, `SELECT id, name FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL ORDER BY id`,
		[]any{merchantID}, func(r pgx.Rows) error {
			var b liveStore
			if err := r.Scan(&b.id, &b.name); err != nil {
				return err
			}
			out = append(out, b)
			return nil
		})
	return out, err
}

// HQPermsInput is the table and whether stores may change their copy.
type HQPermsInput struct {
	Cashier  []string `json:"cashier"`
	Manager  []string `json:"manager"`
	StoreOwn bool     `json:"store_own"`
}

// HQPushPerms keeps the table as the head office's and hands it down to
// every store, through each store's own save (its change log says who); a
// store whose copy is already the same is left alone.
func (a *App) HQPushPerms(ctx context.Context, s *HQScope, in HQPermsInput) (*HQPerms, error) {
	if !s.Can(PermHQPerms) {
		return nil, errHQForbidden
	}
	if in.Cashier == nil || in.Manager == nil {
		return nil, ErrValidation("both roles are needed")
	}
	for _, c := range append(slices.Clone(in.Cashier), in.Manager...) {
		if _, ok := permDef(c); !ok {
			return nil, ErrValidation("unknown permission " + c)
		}
	}
	table := RolePermsInput{Cashier: normalizePerms("cashier", in.Cashier), Manager: normalizePerms("manager", in.Manager)}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		for _, role := range []string{"cashier", "manager"} {
			p := table.Cashier
			if role == "manager" {
				p = table.Manager
			}
			if _, err := tx.Exec(ctx, `INSERT INTO hq_role_perms (merchant_id, role, perms, updated_by, updated_at) VALUES ($1,$2,$3,$4,now())
				ON CONFLICT (merchant_id, role) DO UPDATE SET perms=EXCLUDED.perms, updated_by=EXCLUDED.updated_by, updated_at=now()`,
				s.MerchantID, role, p, s.UserID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE merchants SET store_perms_own=$2, perms_pushed_at=now() WHERE id=$1`,
			s.MerchantID, in.StoreOwn); err != nil {
			return err
		}
		stores, err := liveStores(ctx, tx, s.MerchantID)
		if err != nil {
			return err
		}
		for _, b := range stores {
			if err := saveRolePerms(ctx, tx, s.UserID, b.id, table); err != nil {
				return err
			}
		}
		return hqLog(ctx, tx, s.MerchantID, s.UserID, "perms.push", map[string]any{"stores": len(stores), "store_own": in.StoreOwn,
			"cashier": len(table.Cashier), "manager": len(table.Manager)})
	})
	if err != nil {
		return nil, err
	}
	return a.HQPermsTable(ctx, s, 0)
}

// hqPermsToNewStore gives a store that just opened the head office's table,
// when it has one (§6.3: then it is not copied from the old store).
func hqPermsToNewStore(ctx context.Context, tx pgx.Tx, actor, merchantID, branchID int64) (bool, error) {
	in, ok, err := hqPermsOf(ctx, tx, merchantID)
	if err != nil || !ok {
		return false, err
	}
	return true, saveRolePerms(ctx, tx, actor, branchID, in)
}
