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
//
// It is worked out twice: to go (delivery, pickup) and eaten here, each with
// the recipe rows of that way only (外卖才扣 / 堂食才扣), as the sale takes
// them (sellLines). The menu shows what goes out by default; an order, the
// table's menu and the dine-in desk read the side they sell (stockFor), so
// the bowls of the dining room never stop a delivery, nor the boxes a table
// (codex review 08d6ec0 M01).

// stockFigures is what the books allow of an item sold one way: how many
// are left, sold out and why, and its choices'.
type stockFigures struct {
	left *int64
	out  bool
	why  string
	opts map[int64]optFigures // by option id
}

type optFigures struct {
	left *int64
	out  bool
}

// itemStock is an item's figures both ways.
type itemStock struct {
	togo, here stockFigures
}

func (it *Item) figures() stockFigures {
	f := stockFigures{left: it.Left, out: it.AutoOut, why: it.OutWhy, opts: map[int64]optFigures{}}
	for _, g := range it.Groups {
		for _, o := range g.Options {
			if o.Left != nil || o.AutoOut {
				f.opts[o.ID] = optFigures{left: o.Left, out: o.AutoOut}
			}
		}
	}
	return f
}

func (it *Item) setFigures(f stockFigures) {
	it.Left, it.AutoOut, it.OutWhy = f.left, f.out, f.why
	for gi := range it.Groups {
		for oi := range it.Groups[gi].Options {
			o := &it.Groups[gi].Options[oi]
			x := f.opts[o.ID]
			o.Left, o.AutoOut = x.left, x.out
		}
	}
}

// stockFor makes the item's Left and AutoOut (and its choices') those of the
// way it is sold: eaten here for dine_in, to go otherwise.
func (it *Item) stockFor(service string) {
	if it.stock == nil {
		return
	}
	if service == "dine_in" {
		it.setFigures(it.stock.here)
	} else {
		it.setFigures(it.stock.togo)
	}
}

// outEitherWay says whether its stock sold the item out one way or the
// other, and why: for the store's warnings of what ran out.
func (it *Item) outEitherWay() (bool, string) {
	switch {
	case it.stock == nil:
		return it.AutoOut, it.OutWhy
	case it.stock.togo.out:
		return true, it.stock.togo.why
	case it.stock.here.out:
		return true, it.stock.here.why
	}
	return false, ""
}

// optOutEitherWay is outEitherWay of one of its choices.
func (it *Item) optOutEitherWay(o *Option) bool {
	if it.stock == nil {
		return o.AutoOut
	}
	return it.stock.togo.opts[o.ID].out || it.stock.here.opts[o.ID].out
}

// attachStock fills in Left, AutoOut and OutWhy of the items and options:
// to go, the other way kept for stockFor.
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
			st := &itemStock{}
			for _, takeout := range []bool{false, true} {
				it.setFigures(stockFigures{})
				m.avail(it, levels, takeout)
				// by the piece, the item itself ran out: no other reason to name
				if md.mode == "count" && it.OutWhy == levels[md.stock].Name {
					it.OutWhy = ""
				}
				if takeout {
					st.togo = it.figures()
				} else {
					st.here = it.figures()
				}
			}
			it.stock = st
		}
	}
	return nil
}

// addsFor is what a choice adds when the portion is sold that way.
func addsFor(opts []stock.OptLine, takeout bool) map[int64]int64 {
	var kept []stock.OptLine
	for _, o := range opts {
		if o.Only == "" || (o.Only == "takeout") == takeout {
			kept = append(kept, o)
		}
	}
	return addsOf(kept)
}

// leftWhy is leftOf with the names of the stock items that are short.
func leftWhy(need map[int64]int64, levels map[int64]levelInfo) (int64, bool, []string) {
	left, ok := leftOf(need, levels)
	var why []string
	if ok && left == 0 {
		for id, q := range need {
			if l := levels[id]; l.Stop && q > 0 && l.Avail() < q {
				why = append(why, l.Name)
			}
		}
		slices.Sort(why)
	}
	return left, ok, why
}

func (m *stockModel) avail(it *Item, levels map[int64]levelInfo, takeout bool) {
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
		left, ok, why = leftWhy(m.need(it.ID, nil, takeout), levels)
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
			n, ok, w := leftWhy(m.need(it.ID, chosen, takeout), levels)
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
			adds := addsFor(m.choiceLines(it.ID, *o.TemplateItemID), takeout)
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

// stockOutIDs are the items of a store sold out by their stock right now,
// sold that way (for the code that asks the database, not the menu).
func stockOutIDs(ctx context.Context, q Querier, branchID int64, service string) ([]int64, error) {
	items, err := loadItems(ctx, q, branchID, false)
	if err != nil {
		return nil, err
	}
	out := []int64{}
	for _, it := range items {
		if it.stockFor(service); it.AutoOut {
			out = append(out, it.ID)
		}
	}
	return out, nil
}

// countLeftSQL is, for the menu item i, how many are left by the piece when
// it stops selling at 0 (NULL otherwise): for the lists that ask the
// database across stores, where a recipe is not worked out. What is held
// for a transfer on its way is not left to sell (levelInfo.Avail).
const countLeftSQL = `(SELECT CASE WHEN COALESCE(sl.stop, si.stop_default)
		THEN floor((COALESCE(sl.qty, 0) - COALESCE(sl.held, 0)) / 1000.0)::bigint END
	FROM menu_item_stock ms JOIN stock_items si ON si.id = ms.stock_item_id
	LEFT JOIN stock_levels sl ON sl.stock_item_id = ms.stock_item_id AND sl.branch_id = i.branch_id
	WHERE ms.item_id = i.id AND ms.mode = 'count')`

// countOutSQL are the items by the piece with none left, countLeftSQL of 0 or
// less, as one set: asked of each item in turn, the estimate grows with every
// store's items (docs/PERFORMANCE_DESIGN.md P18).
const countOutSQL = `(SELECT ms.item_id FROM menu_item_stock ms JOIN menu_items x ON x.id = ms.item_id
		JOIN stock_items si ON si.id = ms.stock_item_id
		LEFT JOIN stock_levels sl ON sl.stock_item_id = ms.stock_item_id AND sl.branch_id = x.branch_id
	WHERE ms.mode = 'count' AND COALESCE(sl.stop, si.stop_default)
		AND floor((COALESCE(sl.qty, 0) - COALESCE(sl.held, 0)) / 1000.0) <= 0)`

// stockOutSet is stockOutIDs as a set, to go (what the assistant offers),
// read only when the store takes any item from stock.
func stockOutSet(ctx context.Context, q Querier, branchID int64) (map[int64]bool, error) {
	out := map[int64]bool{}
	var stocked bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM menu_item_stock m JOIN menu_items i ON i.id = m.item_id
		WHERE i.branch_id=$1)`, branchID).Scan(&stocked); err != nil || !stocked {
		return out, err
	}
	ids, err := stockOutIDs(ctx, q, branchID, "delivery")
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}
