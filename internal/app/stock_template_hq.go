package app

// 总部模板 (docs/INVENTORY_FORM_DESIGN.md §13.7): the head office keeps
// templates for every store or the groups and stores it chooses. A store uses
// one as it is, marked 总部; only the boss and the head office's
// administrators change it (from any store's 库存 → 模板), and what they
// change is what every store opens next time. A store's own template of the
// same kind and name (复制一份, copied there to change it) takes its place
// at that store. A head office's order template does not remind; a store's
// copy can.

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
)

var errHQStockTemplate = Err(http.StatusForbidden, "HQ_STOCK_TEMPLATE",
	"a head office's template is changed by the boss and the head office's administrators: copy it to the store to change it")

// TemplateScope is the stores a head office's template is for: every one,
// or the groups and stores chosen.
type TemplateScope struct {
	All      bool    `json:"all"`
	Groups   []int64 `json:"groups"`
	Branches []int64 `json:"branches"`
}

// tplAt is the SQL saying template t is one store p has: its own, or a head
// office's of its merchant for it (not one asking or sending to the store
// itself); with shadow, not where the store has its own of that kind and name.
func tplAt(p string, shadow bool) string {
	s := fmt.Sprintf(`(t.branch_id = %[1]s OR t.hq_merchant_id = (SELECT merchant_id FROM branches WHERE id = %[1]s)
		AND (t.scope_all OR %[1]s = ANY(t.scope_branches) OR EXISTS (SELECT 1 FROM store_group_members gm
			WHERE gm.branch_id = %[1]s AND gm.group_id = ANY(t.scope_groups)))
		AND (t.other_branch IS NULL OR t.other_branch <> %[1]s)`, p)
	if shadow {
		s += fmt.Sprintf(`
		AND NOT EXISTS (SELECT 1 FROM stock_templates o WHERE o.branch_id = %[1]s AND o.kind = t.kind AND o.name = t.name AND NOT o.archived)`, p)
	}
	return s + `)`
}

// hqTemplater says whether u keeps the merchant's head office templates:
// its boss and the head office's administrators.
func hqTemplater(u *User, merchantID int64) bool {
	if u == nil {
		return false
	}
	h := u.HQRoleOf(merchantID)
	return h != nil && (h.Role == HQBoss || h.Role == HQAdmin)
}

// TemplatePlace is a store or a group of stores a head office's template
// can be for.
type TemplatePlace struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// TemplateHQ is what the head office's templates can be for, for who keeps
// them at a merchant of more than one store; nil for everyone else.
type TemplateHQ struct {
	Stores []TemplatePlace `json:"stores"`
	Groups []TemplatePlace `json:"groups"`
}

func (a *App) TemplateHQOf(ctx context.Context, u *User, branchID int64) (*TemplateHQ, error) {
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil || !hqTemplater(u, mid) {
		return nil, err
	}
	out := &TemplateHQ{Stores: []TemplatePlace{}, Groups: []TemplatePlace{}}
	if err := rowsEach(ctx, a.DB, `SELECT id, name FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL ORDER BY id`, []any{mid},
		func(r pgx.Rows) error {
			var p TemplatePlace
			err := r.Scan(&p.ID, &p.Name)
			out.Stores = append(out.Stores, p)
			return err
		}); err != nil {
		return nil, err
	}
	if len(out.Stores) < 2 {
		return nil, nil
	}
	err = rowsEach(ctx, a.DB, `SELECT id, name FROM store_groups WHERE merchant_id=$1 ORDER BY position, id`, []any{mid},
		func(r pgx.Rows) error {
			var p TemplatePlace
			err := r.Scan(&p.ID, &p.Name)
			out.Groups = append(out.Groups, p)
			return err
		})
	return out, err
}

// cleanScope checks the stores a head office's template is for are the
// merchant's: every one, or at least one group or store, each once.
func cleanScope(ctx context.Context, q Querier, merchantID int64, s *TemplateScope) error {
	if s.All {
		s.Groups, s.Branches = []int64{}, []int64{}
		return nil
	}
	uniq := func(ids []int64) []int64 {
		out := []int64{}
		for _, id := range ids {
			if id > 0 && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
		return out
	}
	s.Groups, s.Branches = uniq(s.Groups), uniq(s.Branches)
	if len(s.Groups)+len(s.Branches) == 0 {
		return ErrValidation("choose the stores the template is for")
	}
	var g, b int
	if err := q.QueryRow(ctx, `SELECT (SELECT count(*) FROM store_groups WHERE merchant_id=$1 AND id = ANY($2)),
		(SELECT count(*) FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL AND id = ANY($3))`,
		merchantID, s.Groups, s.Branches).Scan(&g, &b); err != nil {
		return err
	}
	if g != len(s.Groups) || b != len(s.Branches) {
		return ErrValidation("no such store or group of the merchant")
	}
	return nil
}
