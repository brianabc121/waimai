package app

import (
	"context"
	"slices"
	"strings"

	"github.com/brianabc121/waimai/internal/stock"
)

// What can still be made (docs/INVENTORY_DESIGN.md §8, KC8): for every item
// taken from stock, the portions the books allow, counting only the stock
// items that stop selling when they run out (卖完就停); 0 sells it out by
// itself (自动售罄), and back when goods come in. Specs are counted apart
// (大杯 220, 中杯 330); a choice that adds a stock item is sold out by
// itself too (加珍珠), and an item whose required choices are all gone is.
// It is worked out when the menu is read, in the one place every channel
// reads it from (loadItems), so nothing is kept that could go stale.

// attachStock fills in Left, AutoOut and OutWhy of the items and options.
func attachStock(ctx context.Context, q Querier, branchID int64, items []*Item) error {
	m, err := loadStockModel(ctx, q, branchID, nil)
	if err != nil || len(m.modes) == 0 {
		return err
	}
	levels, err := readLevels(ctx, q, branchID)
	if err != nil {
		return err
	}
	for _, it := range items {
		if md, ok := m.modes[it.ID]; ok {
			it.StockMode = md.mode
			if it.Kind == ItemService {
				continue // what a service uses never stops it being booked
			}
			m.avail(it, levels)
			// by the piece, the item itself ran out: no other reason to name
			if md.mode == "count" && it.OutWhy == levels[md.stock].Name {
				it.OutWhy = ""
			}
		}
	}
	return nil
}

// needBoth is what a portion takes to go out or to stay: the more of each.
func (m *stockModel) needBoth(itemID int64, chosen map[int64]int) map[int64]int64 {
	out := m.need(itemID, chosen, true)
	for id, q := range m.need(itemID, chosen, false) {
		out[id] = max(out[id], q)
	}
	return out
}

// leftWhy is leftOf with the names of the stock items that are short.
func leftWhy(need map[int64]int64, levels map[int64]levelInfo) (int64, bool, []string) {
	left, ok := leftOf(need, levels)
	var why []string
	if ok && left == 0 {
		for id, q := range need {
			if l := levels[id]; l.Stop && q > 0 && l.Qty < q {
				why = append(why, l.Name)
			}
		}
		slices.Sort(why)
	}
	return left, ok, why
}

func (m *stockModel) avail(it *Item, levels map[int64]levelInfo) {
	specs := map[int64]bool{}
	for _, r := range m.rows[it.ID] {
		if r.Spec != 0 {
			specs[r.Spec] = true
		}
	}
	var left int64
	limited := false
	var why []string
	specGroup := -1
	for gi, g := range it.Groups {
		for _, o := range g.Options {
			if o.TemplateItemID != nil && specs[*o.TemplateItemID] {
				specGroup = gi
			}
		}
	}
	if specGroup < 0 {
		var ok bool
		left, ok, why = leftWhy(m.needBoth(it.ID, nil), levels)
		limited = ok
	} else {
		g := &it.Groups[specGroup]
		unlimited, best := false, int64(-1)
		for oi := range g.Options {
			o := &g.Options[oi]
			chosen := map[int64]int{}
			if o.TemplateItemID != nil {
				chosen[*o.TemplateItemID] = 1
			}
			n, ok, w := leftWhy(m.needBoth(it.ID, chosen), levels)
			if !ok {
				// this spec stops at nothing: the item is not limited
				unlimited = unlimited || !o.SoldOut
				continue
			}
			o.Left = &n
			if n == 0 {
				o.AutoOut = true
				why = append(why, w...)
			}
			if !o.SoldOut && n > best {
				best = n
			}
		}
		if !unlimited && best >= 0 {
			limited, left = true, best
		}
	}
	// the choices that add something
	for gi := range it.Groups {
		if gi == specGroup {
			continue
		}
		for oi := range it.Groups[gi].Options {
			o := &it.Groups[gi].Options[oi]
			if o.TemplateItemID == nil {
				continue
			}
			adds := addsOf(m.choiceLines(it.ID, *o.TemplateItemID))
			if len(adds) == 0 {
				continue
			}
			n, ok, _ := leftWhy(stock.Expand(adds, m.semis), levels)
			if !ok {
				continue
			}
			o.Left = &n
			o.AutoOut = n == 0
		}
	}
	if limited {
		it.Left = &left
		if left == 0 {
			it.AutoOut = true
		}
	}
	// a required choice with every option gone takes the item with it
	for _, g := range it.Groups {
		if g.MinSelect == 0 || len(g.Options) == 0 {
			continue
		}
		gone := true
		for _, o := range g.Options {
			if !o.SoldOut && !o.AutoOut {
				gone = false
			}
		}
		if gone && !it.AutoOut {
			it.AutoOut = true
			for _, o := range g.Options {
				if o.AutoOut {
					why = append(why, o.Name)
				}
			}
		}
	}
	if it.AutoOut {
		slices.Sort(why)
		it.OutWhy = strings.Join(slices.Compact(why), "、")
	}
}

// forCustomers is what customers see of it (§8): sold out is sold out, the
// reason stays in the store, and "仅剩 N 份" only from hint down.
func (it *Item) forCustomers(hint int) {
	if it.AutoOut {
		it.SoldOut = true
	}
	it.OutWhy, it.StockMode = "", ""
	if it.Left != nil && (hint == 0 || *it.Left > int64(hint) || *it.Left <= 0) {
		it.Left = nil
	}
	for gi := range it.Groups {
		for oi := range it.Groups[gi].Options {
			o := &it.Groups[gi].Options[oi]
			if o.AutoOut {
				o.SoldOut = true
			}
			o.Left = nil
		}
	}
}

// stockOutIDs are the items of a store sold out by their stock right now
// (for the code that asks the database, not the menu).
func stockOutIDs(ctx context.Context, q Querier, branchID int64) ([]int64, error) {
	items, err := loadItems(ctx, q, branchID, false)
	if err != nil {
		return nil, err
	}
	out := []int64{}
	for _, it := range items {
		if it.AutoOut {
			out = append(out, it.ID)
		}
	}
	return out, nil
}

// countLeftSQL is, for the menu item i, how many are left by the piece when
// it stops selling at 0 (NULL otherwise): for the lists that ask the
// database across stores, where a recipe is not worked out.
const countLeftSQL = `(SELECT CASE WHEN COALESCE(sl.stop, si.stop_default) THEN floor(COALESCE(sl.qty, 0) / 1000.0)::bigint END
	FROM menu_item_stock ms JOIN stock_items si ON si.id = ms.stock_item_id
	LEFT JOIN stock_levels sl ON sl.stock_item_id = ms.stock_item_id AND sl.branch_id = i.branch_id
	WHERE ms.item_id = i.id AND ms.mode = 'count')`

// stockOutSet is stockOutIDs as a set, read only when the store takes any
// item from stock.
func stockOutSet(ctx context.Context, q Querier, branchID int64) (map[int64]bool, error) {
	out := map[int64]bool{}
	var stocked bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM menu_item_stock m JOIN menu_items i ON i.id = m.item_id
		WHERE i.branch_id=$1)`, branchID).Scan(&stocked); err != nil || !stocked {
		return out, err
	}
	ids, err := stockOutIDs(ctx, q, branchID)
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}
