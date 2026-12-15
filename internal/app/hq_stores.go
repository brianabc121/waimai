package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The head office's stores and store groups (docs/CHAIN_DESIGN.md §6.1,
// §6.2). A store can be in several groups ("马尼拉区" and "机场店"); groups
// decide which stores an area manager runs, and later the price plans,
// where head office offers apply and the reports' filters.

// HQStore is one line of the stores page.
type HQStore struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	City        string `json:"city"`
	Province    string `json:"province"`
	Country     string `json:"country"`
	CountryCode string `json:"country_code"`
	Currency    string `json:"currency"`
	Timezone    string `json:"timezone"`
	// Status: open, paused, preparing (not open to customers yet) or
	// suspended (the platform stopped the merchant)
	Status   string     `json:"status"`
	PausedAt *time.Time `json:"paused_at"`
	OpenedAt *time.Time `json:"opened_at"`
	Brands   []HQBrand  `json:"brands"`
	Groups   []int64    `json:"groups"`
	// Leaders: the store's owners and managers, its own first.
	Leaders []HQLeader `json:"leaders"`
	// Staff: how many people the store has of its own.
	Staff int `json:"staff"`
}

type HQBrand struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Code   string `json:"code"`
	Color  string `json:"color"`
	IsMain bool   `json:"is_main"`
}

type HQLeader struct {
	UserID int64  `json:"user_id"`
	Name   string `json:"name"`
	Role   string `json:"role"`
	Via    string `json:"via,omitempty"`
}

// HQGroup is one store group.
type HQGroup struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	Position int     `json:"position"`
	Branches []int64 `json:"branches"`
	// Areas: the area managers of the group, by name.
	Areas []string `json:"areas"`
}

type HQMerchant struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	SelfOpen  bool   `json:"self_open"`
	MaxStores *int   `json:"max_stores"`
	Stores    int    `json:"stores"`
}

type HQStores struct {
	Merchant HQMerchant `json:"merchant"`
	Stores   []HQStore  `json:"stores"`
	Groups   []HQGroup  `json:"groups"`
	// Closed: the stores the merchant closed (§6.4), for those who reach
	// every store
	Closed []HQClosedStore `json:"closed"`
}

func storeStatus(paused, preparing bool, merchantStatus string) string {
	switch {
	case merchantStatus != "" && merchantStatus != "active":
		return "suspended"
	case preparing:
		return "preparing"
	case paused:
		return "paused"
	}
	return "open"
}

func (a *App) hqMerchant(ctx context.Context, q Querier, merchantID int64) (*HQMerchant, error) {
	m := &HQMerchant{ID: merchantID}
	err := q.QueryRow(ctx, `SELECT m.name, m.status, m.self_open, m.max_stores,
			(SELECT count(*) FROM branches b WHERE b.merchant_id = m.id AND b.deleted_at IS NULL)
		FROM merchants m WHERE m.id=$1 AND m.deleted_at IS NULL`, merchantID).Scan(&m.Name, &m.Status, &m.SelfOpen, &m.MaxStores, &m.Stores)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return m, err
}

// hqStores reads the stores in reach of the scope.
func (a *App) hqStores(ctx context.Context, s *HQScope) ([]HQStore, error) {
	out := []HQStore{}
	idx := map[int64]int{}
	err := rowsEach(ctx, a.DB, `SELECT b.id, b.name, b.slug, b.city, b.province, b.country, b.country_code, b.currency, b.timezone,
			b.paused, b.paused_at, b.opened_at, m.status
		FROM branches b JOIN merchants m ON m.id = b.merchant_id
		WHERE b.merchant_id = $1 AND b.deleted_at IS NULL AND b.id = ANY($2) ORDER BY b.id`, []any{s.MerchantID, s.Branches},
		func(r pgx.Rows) error {
			var x HQStore
			var paused bool
			var mstatus string
			if err := r.Scan(&x.ID, &x.Name, &x.Slug, &x.City, &x.Province, &x.Country, &x.CountryCode, &x.Currency, &x.Timezone,
				&paused, &x.PausedAt, &x.OpenedAt, &mstatus); err != nil {
				return err
			}
			x.Status = storeStatus(paused, x.OpenedAt == nil, mstatus)
			if x.Status != "paused" {
				x.PausedAt = nil
			}
			x.Brands, x.Groups, x.Leaders = []HQBrand{}, []int64{}, []HQLeader{}
			idx[x.ID] = len(out)
			out = append(out, x)
			return nil
		})
	if err != nil || len(out) == 0 {
		return out, err
	}
	ids := make([]int64, len(out))
	for i, x := range out {
		ids[i] = x.ID
	}
	if err := rowsEach(ctx, a.DB, `SELECT branch_id, id, name, code, color, is_main FROM brands
		WHERE branch_id = ANY($1) AND status = 'active' ORDER BY branch_id, is_main DESC, sort, id`, []any{ids}, func(r pgx.Rows) error {
		var bid int64
		var b HQBrand
		if err := r.Scan(&bid, &b.ID, &b.Name, &b.Code, &b.Color, &b.IsMain); err != nil {
			return err
		}
		out[idx[bid]].Brands = append(out[idx[bid]].Brands, b)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT gm.branch_id, gm.group_id FROM store_group_members gm JOIN store_groups g ON g.id = gm.group_id
		WHERE gm.branch_id = ANY($1) ORDER BY g.position, g.id`, []any{ids}, func(r pgx.Rows) error {
		var bid, gid int64
		if err := r.Scan(&bid, &gid); err != nil {
			return err
		}
		out[idx[bid]].Groups = append(out[idx[bid]].Groups, gid)
		return nil
	}); err != nil {
		return nil, err
	}
	// the store's own owners and managers first, then the head office's
	// area managers; the bosses and administrators, who are in every store,
	// are not named
	if err := rowsEach(ctx, a.DB, `SELECT r.branch_id, u.id, u.display_name, r.role, COALESCE(r.via, '')
		FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id = ANY($1) AND u.deleted_at IS NULL AND u.active AND r.role IN ('owner', 'manager')
			AND COALESCE(r.via, '') NOT IN ('boss', 'admin')
		ORDER BY r.branch_id, r.via NULLS FIRST, CASE r.role WHEN 'owner' THEN 0 ELSE 1 END, u.id`, []any{ids}, func(r pgx.Rows) error {
		var bid int64
		var l HQLeader
		if err := r.Scan(&bid, &l.UserID, &l.Name, &l.Role, &l.Via); err != nil {
			return err
		}
		out[idx[bid]].Leaders = append(out[idx[bid]].Leaders, l)
		return nil
	}); err != nil {
		return nil, err
	}
	err = rowsEach(ctx, a.DB, `SELECT r.branch_id, count(*) FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id = ANY($1) AND r.via IS NULL AND u.deleted_at IS NULL AND u.active GROUP BY r.branch_id`, []any{ids},
		func(r pgx.Rows) error {
			var bid int64
			var n int
			if err := r.Scan(&bid, &n); err != nil {
				return err
			}
			out[idx[bid]].Staff = n
			return nil
		})
	return out, err
}

func (a *App) hqGroups(ctx context.Context, merchantID int64) ([]HQGroup, error) {
	out := []HQGroup{}
	idx := map[int64]int{}
	if err := rowsEach(ctx, a.DB, `SELECT id, name, kind, position FROM store_groups WHERE merchant_id=$1 ORDER BY position, id`,
		[]any{merchantID}, func(r pgx.Rows) error {
			var g HQGroup
			if err := r.Scan(&g.ID, &g.Name, &g.Kind, &g.Position); err != nil {
				return err
			}
			g.Branches, g.Areas = []int64{}, []string{}
			idx[g.ID] = len(out)
			out = append(out, g)
			return nil
		}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT gm.group_id, gm.branch_id FROM store_group_members gm JOIN store_groups g ON g.id = gm.group_id
		JOIN branches b ON b.id = gm.branch_id WHERE g.merchant_id=$1 AND b.deleted_at IS NULL ORDER BY gm.branch_id`, []any{merchantID},
		func(r pgx.Rows) error {
			var gid, bid int64
			if err := r.Scan(&gid, &bid); err != nil {
				return err
			}
			out[idx[gid]].Branches = append(out[idx[gid]].Branches, bid)
			return nil
		}); err != nil {
		return nil, err
	}
	err := rowsEach(ctx, a.DB, `SELECT m.group_ids, u.display_name FROM merchant_roles m JOIN users u ON u.id = m.user_id
		WHERE m.merchant_id=$1 AND m.role='area' AND u.deleted_at IS NULL ORDER BY u.display_name`, []any{merchantID}, func(r pgx.Rows) error {
		var gids []int64
		var name string
		if err := r.Scan(&gids, &name); err != nil {
			return err
		}
		for _, g := range gids {
			if i, ok := idx[g]; ok {
				out[i].Areas = append(out[i].Areas, name)
			}
		}
		return nil
	})
	return out, err
}

// HQStoreList is the stores page: the stores in reach, every group.
func (a *App) HQStoreList(ctx context.Context, s *HQScope) (*HQStores, error) {
	m, err := a.hqMerchant(ctx, a.DB, s.MerchantID)
	if err != nil {
		return nil, err
	}
	out := &HQStores{Merchant: *m}
	if out.Stores, err = a.hqStores(ctx, s); err != nil {
		return nil, err
	}
	if out.Groups, err = a.hqGroups(ctx, s.MerchantID); err != nil {
		return nil, err
	}
	out.Closed = []HQClosedStore{}
	if s.All {
		if out.Closed, err = hqClosedStores(ctx, a.DB, s.MerchantID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// StoreGroupInput is a group's name, kind and stores.
type StoreGroupInput struct {
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	Branches []int64 `json:"branches"`
}

var errGroupName = Err(http.StatusConflict, "GROUP_NAME_TAKEN", "a store group of that name already exists")

// SaveStoreGroup makes (id 0) or changes a store group. The area managers
// of the group reach its stores at once.
func (a *App) SaveStoreGroup(ctx context.Context, s *HQScope, id int64, in StoreGroupInput) (int64, error) {
	if s.ReadOnly || !s.Can(PermHQStores) {
		return 0, errHQForbidden
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len([]rune(in.Name)) > 40 {
		return 0, ErrValidation("a group needs a name of 1 to 40 characters")
	}
	if in.Kind == "" {
		in.Kind = "area"
	}
	if in.Kind != "area" && in.Kind != "type" {
		return 0, ErrValidation("kind must be area or type")
	}
	in.Branches = uniqueIDs(in.Branches)
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL AND id = ANY($2)`,
			s.MerchantID, in.Branches).Scan(&n); err != nil {
			return err
		}
		if n != len(in.Branches) {
			return ErrNotFound
		}
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM store_groups WHERE merchant_id=$1 AND lower(name)=lower($2) AND id <> $3)`,
			s.MerchantID, in.Name, id).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return errGroupName
		}
		if id == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO store_groups (merchant_id, name, kind, position)
				VALUES ($1,$2,$3, COALESCE((SELECT max(position) + 1 FROM store_groups WHERE merchant_id=$1), 0)) RETURNING id`,
				s.MerchantID, in.Name, in.Kind).Scan(&id); err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE store_groups SET name=$3, kind=$4 WHERE id=$1 AND merchant_id=$2`, id, s.MerchantID, in.Name, in.Kind)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrNotFound
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM store_group_members WHERE group_id=$1 AND NOT (branch_id = ANY($2))`, id, in.Branches); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO store_group_members (group_id, branch_id) SELECT $1, unnest($2::bigint[])
			ON CONFLICT DO NOTHING`, id, in.Branches); err != nil {
			return err
		}
		if err := syncHQRoles(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		// the head office's promotions for the group follow its stores
		if err := syncHQPromos(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, s.UserID, "group.save", map[string]any{"group_id": id, "name": in.Name, "kind": in.Kind,
			"branches": in.Branches})
	})
	return id, err
}

// DeleteStoreGroup removes a group. An area manager whose only group it is
// would be left with no stores, and finance kept to this group alone would
// be left with no groups, which for finance is every store (review 5b80f72
// B10-1): give them another group, or all stores in so many words, first.
func (a *App) DeleteStoreGroup(ctx context.Context, s *HQScope, id int64) error {
	if s.ReadOnly || !s.Can(PermHQStores) {
		return errHQForbidden
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		var name string
		err := tx.QueryRow(ctx, `SELECT name FROM store_groups WHERE id=$1 AND merchant_id=$2`, id, s.MerchantID).Scan(&name)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		var who []string
		if err := rowsEach(ctx, tx, `SELECT u.display_name FROM merchant_roles m JOIN users u ON u.id = m.user_id
			WHERE m.merchant_id=$1 AND m.role IN ('area', 'finance') AND m.group_ids = ARRAY[$2::bigint] ORDER BY m.user_id`, []any{s.MerchantID, id}, func(r pgx.Rows) error {
			var n string
			if err := r.Scan(&n); err != nil {
				return err
			}
			who = append(who, n)
			return nil
		}); err != nil {
			return err
		}
		if len(who) > 0 {
			return Err(http.StatusConflict, "GROUP_IN_USE", "an area manager or finance is kept to this group alone: "+strings.Join(who, ", "))
		}
		// what is written for the group goes with it (the price plan, the goods and
		// promotions only its stores get) and would change those stores' prices and
		// offers at once or at the next hand-down: not without the head office
		// moving them first (review 5b80f72 B10-2)
		var plan bool
		var goods, promos, coupons int
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM price_plans WHERE group_id=$2),
				(SELECT count(*) FROM hq_item_scopes x JOIN hq_items h ON h.id = x.hq_item_id WHERE x.group_id=$2 AND NOT h.archived),
				(SELECT count(*) FROM hq_promotion_scopes x JOIN hq_promotions p ON p.id = x.hq_promotion_id
					WHERE x.group_id=$2 AND p.status <> 'ended'),
				(SELECT count(*) FROM coupon_batches b WHERE b.merchant_id=$1 AND b.issuer='hq' AND $2 = ANY(b.hq_group_ids)
					AND b.status <> 'ended')`, s.MerchantID, id).Scan(&plan, &goods, &promos, &coupons); err != nil {
			return err
		}
		if plan || goods+promos+coupons > 0 {
			return Err(http.StatusConflict, "GROUP_HAS_RULES", fmt.Sprintf(
				"the group still has a price plan (%t), %d goods, %d promotions and %d coupons set for it: move them first",
				plan, goods, promos, coupons))
		}
		if _, err := tx.Exec(ctx, `UPDATE merchant_roles SET group_ids = array_remove(group_ids, $2), updated_at=now()
			WHERE merchant_id=$1 AND $2 = ANY(group_ids)`, s.MerchantID, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM store_groups WHERE id=$1`, id); err != nil {
			return err
		}
		if err := syncHQRoles(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		if err := syncHQPromos(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, s.UserID, "group.delete", map[string]any{"group_id": id, "name": name})
	})
}

var errHQForbidden = Err(http.StatusForbidden, "FORBIDDEN", "your head office role cannot do this")

// storesOf narrows the scope's stores to one group (0: all of them).
func (a *App) storesOf(ctx context.Context, s *HQScope, groupID int64) ([]int64, error) {
	if groupID == 0 {
		return slices.Clone(s.Branches), nil
	}
	var in []int64
	err := rowsEach(ctx, a.DB, `SELECT gm.branch_id FROM store_group_members gm JOIN store_groups g ON g.id = gm.group_id
		WHERE g.id=$1 AND g.merchant_id=$2 ORDER BY gm.branch_id`, []any{groupID, s.MerchantID}, func(r pgx.Rows) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		if s.Has(id) {
			in = append(in, id)
		}
		return nil
	})
	if in == nil {
		in = []int64{}
	}
	return in, err
}
