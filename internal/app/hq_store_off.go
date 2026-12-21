package app

// The head office stopping goods several at a time (批量停用) and taking its
// goods off sale at some stores and back (在门店下架 / 在门店上架):
// docs/BULK_OFFSALE_DESIGN.md §6, brian chose Q1–Q8 A on 2026-12-14.
//
// 停用 is for good: the next hand-down deletes the stores' copies (从门店删除),
// the page opens that hand-down's preview at once. 在门店下架 is for a while
// (out of stock, out of season, some stores not selling it): at once, no
// hand-down; the store's copy is off sale and locked (menu_items.hq_off), the
// store cannot put it on sale, a hand-down keeps it off, must-sell or not.
// 在门店上架 puts each store's copy back as it was before (on sale only if the
// store had it on sale, or it is a must-sell good). Kept by the store's copy:
// a store opened later gets the good on sale as usual. Both are kept in the
// records (下发记录) as kind store_off / store_on.
//
// Neither changes a price or an order (§8): customers just cannot order the
// good while it is off sale (Item.available), orders placed keep their
// snapshots.

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
)

// HQStoreSaleInput is the goods and the stores of 在门店下架 / 上架.
type HQStoreSaleInput struct {
	ItemIDs []int64     `json:"item_ids"`
	Scope   HQItemScope `json:"scope"`
}

// HQStoreSaleResult says what it did: Changed store goods (Items goods at
// Stores stores), Same already that way, Missing a picked store does not have
// (never handed down there, or deleted). ID is the record, 0 when nothing
// changed.
type HQStoreSaleResult struct {
	ID      int64  `json:"id"`
	Kind    string `json:"kind"`
	Changed int    `json:"changed"`
	Items   int    `json:"items"`
	Stores  int    `json:"stores"`
	Same    int    `json:"same"`
	Missing int    `json:"missing"`
}

// hqPickStores is the stores a scope names (every store, groups, stores)
// that are the merchant's and in reach.
func hqPickStores(ctx context.Context, q Querier, s *HQScope, in HQItemScope) ([]int64, error) {
	out := []int64{}
	err := rowsEach(ctx, q, `SELECT b.id FROM branches b WHERE b.merchant_id=$1 AND b.deleted_at IS NULL AND ($2
			OR b.id = ANY($3) OR b.id IN (SELECT m.branch_id FROM store_group_members m JOIN store_groups g ON g.id = m.group_id
				WHERE g.merchant_id=$1 AND g.id = ANY($4)))
		ORDER BY b.id`, []any{s.MerchantID, in.All, in.Stores, in.Groups}, func(r pgx.Rows) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		if s.All || s.Has(id) {
			out = append(out, id)
		}
		return nil
	})
	return out, err
}

// HQStoreSale takes the goods off sale at the stores (on false, 在门店下架) or
// puts them back as they were (on true, 在门店上架), at once.
func (a *App) HQStoreSale(ctx context.Context, s *HQScope, by *User, on bool, in HQStoreSaleInput) (*HQStoreSaleResult, error) {
	if !s.Can(PermHQItems) {
		return nil, errHQForbidden
	}
	ids := uniqIDs(in.ItemIDs)
	if len(ids) == 0 || len(ids) > BulkMax {
		return nil, ErrValidation("pick 1 to 1000 goods")
	}
	kind, action := "store_off", "items.store_off"
	if on {
		kind, action = "store_on", "items.store_on"
	}
	out := &HQStoreSaleResult{Kind: kind}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		if err := saleMark(ctx, tx, by.ID, "hq_"+kind); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM hq_items WHERE merchant_id=$1 AND id = ANY($2)`, s.MerchantID, ids).Scan(&n); err != nil {
			return err
		}
		if n != len(ids) {
			return ErrNotFound
		}
		stores, err := hqPickStores(ctx, tx, s, in.Scope)
		if err != nil {
			return err
		}
		if len(stores) == 0 {
			return ErrValidation("pick at least one store")
		}
		type copyRow struct {
			id, branch, item int64
			published, off   bool
			prev             *bool
			must             bool
		}
		var rows []copyRow
		if err := rowsEach(ctx, tx, `SELECT id, branch_id, hq_item_id, published, hq_off, hq_off_prev, must_sell FROM menu_items
			WHERE hq_item_id = ANY($1) AND branch_id = ANY($2) AND NOT archived ORDER BY branch_id, hq_item_id FOR UPDATE`,
			[]any{ids, stores}, func(r pgx.Rows) error {
				var c copyRow
				if err := r.Scan(&c.id, &c.branch, &c.item, &c.published, &c.off, &c.prev, &c.must); err != nil {
					return err
				}
				rows = append(rows, c)
				return nil
			}); err != nil {
			return err
		}
		out.Missing = len(ids)*len(stores) - len(rows)
		var change []copyRow
		for _, c := range rows {
			if c.off == !on {
				out.Same++
				continue
			}
			change = append(change, c)
		}
		out.Changed = len(change)
		if len(change) == 0 {
			return nil
		}
		items, touched := map[int64]bool{}, []int64{}
		for _, c := range change {
			items[c.item] = true
			if !slices.Contains(touched, c.branch) {
				touched = append(touched, c.branch)
			}
		}
		out.Items, out.Stores = len(items), len(touched)
		if err := tx.QueryRow(ctx, `INSERT INTO hq_publishes (merchant_id, by_user, items, stores, lines, kind) VALUES ($1,$2,$3,$4,$5,$6)
			RETURNING id`, s.MerchantID, by.ID, out.Items, out.Stores, out.Changed, kind).Scan(&out.ID); err != nil {
			return err
		}
		for _, c := range change {
			before, after := c.published, false
			if on {
				after = c.must || c.prev != nil && *c.prev
			}
			// off: on sale before or not is kept for putting it back; on: back
			// as it was, a must-sell good on sale
			if !on {
				_, err = tx.Exec(ctx, `UPDATE menu_items SET hq_off=true, hq_off_prev=published, published=false,
					hq_off_at=now(), hq_off_by=$2, updated_at=now() WHERE id=$1`, c.id, by.ID)
			} else {
				_, err = tx.Exec(ctx, `UPDATE menu_items SET hq_off=false, hq_off_prev=NULL, published=$2,
					hq_off_at=NULL, hq_off_by=NULL, updated_at=now() WHERE id=$1`, c.id, after)
			}
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO hq_publish_lines (publish_id, branch_id, hq_item_id, menu_item_id, action, before, after)
				VALUES ($1,$2,$3,$4,$5,$6,$7)`, out.ID, c.branch, c.item, c.id, kind,
				jsonOf(map[string]any{"published": before}), jsonOf(map[string]any{"published": after})); err != nil {
				return err
			}
		}
		for _, b := range touched {
			if err := branchChanged(ctx, tx, b); err != nil {
				return err
			}
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, action, map[string]any{"id": out.ID, "items": ids, "stores": touched,
			"changed": out.Changed, "same": out.Same})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// HQStopped is what 停用 did: the goods stopped now (the next hand-down deletes
// them from the stores) and how many were stopped already.
type HQStopped struct {
	IDs   []int64  `json:"ids"`
	Names []string `json:"names"`
	Same  int      `json:"same"`
}

// HQArchiveItems stops several head office goods at once (批量停用, §6.2).
func (a *App) HQArchiveItems(ctx context.Context, s *HQScope, by *User, itemIDs []int64) (*HQStopped, error) {
	if !s.Can(PermHQItems) {
		return nil, errHQForbidden
	}
	ids := uniqIDs(itemIDs)
	if len(ids) == 0 || len(ids) > BulkMax {
		return nil, ErrValidation("pick 1 to 1000 goods")
	}
	out := &HQStopped{IDs: []int64{}, Names: []string{}}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM hq_items WHERE merchant_id=$1 AND id = ANY($2)`, s.MerchantID, ids).Scan(&n); err != nil {
			return err
		}
		if n != len(ids) {
			return ErrNotFound
		}
		// in the order the goods were made: UPDATE … RETURNING keeps no order
		if err := rowsEach(ctx, tx, `WITH done AS (UPDATE hq_items SET archived=true, changed_at=now(), updated_by=$3
			WHERE merchant_id=$1 AND id = ANY($2) AND NOT archived RETURNING id, name) SELECT id, name FROM done ORDER BY id`, []any{s.MerchantID, ids, by.ID},
			func(r pgx.Rows) error {
				var id int64
				var name string
				if err := r.Scan(&id, &name); err != nil {
					return err
				}
				out.IDs, out.Names = append(out.IDs, id), append(out.Names, name)
				return nil
			}); err != nil {
			return err
		}
		out.Same = len(ids) - len(out.IDs)
		if len(out.IDs) == 0 { // stopped already: the page still opens the hand-down
			return nil
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "items.archive", map[string]any{"ids": out.IDs, "names": out.Names})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
