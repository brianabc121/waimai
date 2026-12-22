package app

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
)

// Taking off sale the goods that use some stock items, so a count of them is
// not moved by sales (docs/INVENTORY_DESIGN.md 27.21): the stock items picked
// on the overview, the store's goods that take any of them as they are sold
// now (by the piece, in the recipe, through a 现做现扣 semi-finished item, or
// only when a choice that adds it is picked), and 下架 for those ticked,
// through the same bulk action as the menu page.

// goodsOffMax is the most stock items one look may name.
const goodsOffMax = 200

// GoodUse is how a good takes one of the picked stock items: count (by the
// piece), recipe, semi (through Via, a semi-finished item made of it as it
// is sold) or choice (only when Via, a choice adding it, is picked).
type GoodUse struct {
	StockItemID int64  `json:"stock_item_id"`
	How         string `json:"how"`
	Via         string `json:"via,omitempty"`
}

// GoodUsing is a good of the store taking one or more of the picked stock
// items. MustSell: the head office has every store sell it, so 下架 skips
// it; HQOff: the head office took it off sale here. ChoiceOnly: it takes
// them only through choices the customer picks.
type GoodUsing struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Code       string    `json:"code"`
	Category   string    `json:"category"`
	Published  bool      `json:"published"`
	SoldOut    bool      `json:"sold_out"`
	MustSell   bool      `json:"must_sell"`
	HQOff      bool      `json:"hq_off"`
	ChoiceOnly bool      `json:"choice_only"`
	Uses       []GoodUse `json:"uses"`
}

// GoodsUsing is the page: the stock items picked and the goods using them.
type GoodsUsing struct {
	Items []StockPick  `json:"items"`
	Goods []*GoodUsing `json:"goods"`
}

// GoodsUsing lists the store's goods that take any of the stock items, as
// sales take them now (a recipe only while the store manages stock).
func (a *App) GoodsUsing(ctx context.Context, branchID int64, stockIDs []int64) (*GoodsUsing, error) {
	stockIDs = slices.Compact(slices.Sorted(slices.Values(stockIDs)))
	if len(stockIDs) == 0 || len(stockIDs) > goodsOffMax {
		return nil, ErrValidation("pick 1 to 200 stock items")
	}
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := &GoodsUsing{Items: []StockPick{}, Goods: []*GoodUsing{}}
	if err := rowsEach(ctx, a.DB, `SELECT id, name, unit, class FROM stock_items WHERE merchant_id=$1 AND id = ANY($2) ORDER BY name, id`,
		[]any{mid, stockIDs}, func(r pgx.Rows) error {
			var p StockPick
			if err := r.Scan(&p.ID, &p.Name, &p.Unit, &p.Class); err != nil {
				return err
			}
			out.Items = append(out.Items, p)
			return nil
		}); err != nil {
		return nil, err
	}
	if len(out.Items) == 0 {
		return nil, ErrNotFound
	}
	picked := map[int64]bool{}
	for _, p := range out.Items {
		picked[p.ID] = true
	}
	m, err := loadStockModel(ctx, a.DB, branchID, nil)
	if err != nil {
		return nil, err
	}
	// the semi-finished items made of a picked one as they are sold (现做现扣,
	// one inside another too), by name for saying which
	semiNames := map[int64]string{}
	if len(m.semis) > 0 {
		ids := make([]int64, 0, len(m.semis))
		for id := range m.semis {
			ids = append(ids, id)
		}
		if err := rowsEach(ctx, a.DB, `SELECT id, name FROM stock_items WHERE id = ANY($1)`, []any{ids}, func(r pgx.Rows) error {
			var id int64
			var n string
			if err := r.Scan(&id, &n); err != nil {
				return err
			}
			semiNames[id] = n
			return nil
		}); err != nil {
			return nil, err
		}
	}
	// takes: the picked stock items a stock item is, or is made of as sold
	memo := map[int64][]int64{}
	var takes func(id int64, seen map[int64]bool) []int64
	takes = func(id int64, seen map[int64]bool) []int64 {
		if got, ok := memo[id]; ok {
			return got
		}
		var got []int64
		if picked[id] {
			got = append(got, id)
		}
		if s, ok := m.semis[id]; ok && !seen[id] {
			seen[id] = true
			for _, p := range s.Parts {
				for _, x := range takes(p.Stock, seen) {
					if !slices.Contains(got, x) {
						got = append(got, x)
					}
				}
			}
			delete(seen, id)
		}
		memo[id] = got
		return got
	}
	// the choices of each good's templates, by name
	type choice struct {
		id   int64
		name string
	}
	choices := map[int64][]choice{}
	if err := rowsEach(ctx, a.DB, `SELECT mt.item_id, x.id, x.name FROM menu_item_option_templates mt
		JOIN menu_items i ON i.id = mt.item_id JOIN option_template_items x ON x.template_id = mt.template_id
		WHERE i.branch_id=$1 AND NOT i.archived AND x.active ORDER BY mt.item_id, mt.sort, x.sort, x.id`, []any{branchID},
		func(r pgx.Rows) error {
			var item int64
			var c choice
			if err := r.Scan(&item, &c.id, &c.name); err != nil {
				return err
			}
			choices[item] = append(choices[item], c)
			return nil
		}); err != nil {
		return nil, err
	}
	err = rowsEach(ctx, a.DB, `SELECT i.id, i.name, i.code, COALESCE(c.name, ''), i.published, i.sold_out,
		i.hq_item_id IS NOT NULL AND i.must_sell, i.hq_off
		FROM menu_items i LEFT JOIN menu_categories c ON c.id = i.category_id
		WHERE i.branch_id=$1 AND NOT i.archived AND i.kind <> 'fee'
		ORDER BY COALESCE(c.sort, 0), c.id, i.sort, i.id`, []any{branchID}, func(r pgx.Rows) error {
		g := &GoodUsing{Uses: []GoodUse{}}
		if err := r.Scan(&g.ID, &g.Name, &g.Code, &g.Category, &g.Published, &g.SoldOut, &g.MustSell, &g.HQOff); err != nil {
			return err
		}
		x, ok := m.modes[g.ID]
		if !ok {
			return nil
		}
		add := func(sid int64, how, via string) {
			u := GoodUse{StockItemID: sid, How: how, Via: via}
			if !slices.Contains(g.Uses, u) {
				g.Uses = append(g.Uses, u)
			}
		}
		if x.mode == "count" {
			if picked[x.stock] {
				add(x.stock, "count", "")
			}
		} else {
			for _, l := range m.rows[g.ID] {
				for _, sid := range takes(l.Stock, map[int64]bool{}) {
					if sid == l.Stock {
						add(sid, "recipe", "")
					} else {
						add(sid, "semi", semiNames[l.Stock])
					}
				}
			}
		}
		// What a choice adds comes off for a good sold by the piece too
		// (need): a canned drink with 加珍珠 was not listed for the pearls
		// (review 21f1e0c B05+B06+B07+B08-5).
		for _, c := range choices[g.ID] {
			for _, l := range m.choiceLines(g.ID, c.id) {
				if !l.Add {
					continue // 少糖 −50% changes a row the recipe has; that row says it
				}
				for _, sid := range takes(l.Stock, map[int64]bool{}) {
					add(sid, "choice", c.name)
				}
			}
		}
		if len(g.Uses) == 0 {
			return nil
		}
		g.ChoiceOnly = !slices.ContainsFunc(g.Uses, func(u GoodUse) bool { return u.How != "choice" })
		out.Goods = append(out.Goods, g)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// the ones that take it whatever is chosen first, then those only through a choice
	slices.SortStableFunc(out.Goods, func(x, y *GoodUsing) int {
		if x.ChoiceOnly != y.ChoiceOnly {
			if x.ChoiceOnly {
				return 1
			}
			return -1
		}
		return 0
	})
	return out, nil
}

// GoodsOff takes goods off sale from the stock overview: the menu page's
// 下架 (skipping what the head office has every store sell), marked in
// 上下架记录 as from 库存, the stock items it was for kept in the log.
func (a *App) GoodsOff(ctx context.Context, branchID int64, ids, stockIDs []int64, actor Actor) (*BulkResult, error) {
	stockIDs = slices.Compact(slices.Sorted(slices.Values(stockIDs)))
	if len(stockIDs) == 0 || len(stockIDs) > goodsOffMax {
		return nil, ErrValidation("pick 1 to 200 stock items")
	}
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	var res *BulkResult
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// the log names only the merchant's own stock items (review 5b80f72
		// B08-13: any number sent was written down as the reason)
		var own []int64
		if err := rowsEach(ctx, tx, `SELECT id FROM stock_items WHERE merchant_id=$1 AND id = ANY($2) ORDER BY id`,
			[]any{mid, stockIDs}, func(r pgx.Rows) error {
				var id int64
				err := r.Scan(&id)
				own = append(own, id)
				return err
			}); err != nil {
			return err
		}
		if len(own) == 0 {
			return ErrValidation("pick 1 to 200 stock items")
		}
		if err := saleMark(ctx, tx, staffID(actor), "stock"); err != nil {
			return err
		}
		var err error
		if res, err = bulkItemsTx(ctx, tx, branchID, ids, "unpublish", actor.ID); err != nil {
			return err
		}
		d := res.detail(ids)
		d["stock_item_ids"] = own
		return audit(ctx, tx, branchID, 0, actor, "item.bulk_unpublish", d)
	})
	return res, err
}
