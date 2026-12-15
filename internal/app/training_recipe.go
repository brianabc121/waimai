package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
)

// A recipe card's ingredient table from the good's recipe (docs/
// INVENTORY_DESIGN.md Q20, docs/TRAINING_DESIGN.md §5.2): the recipe stays
// the numbers stock takes; the card is text a person writes ("少许"), so the
// editor takes the recipe over once and keeps a signature of it, and says
// so when the recipe changed since.

// RecipeTable is a good's recipe as an ingredient table: a column a size
// (the specs its rows are for; none when every size takes the same), a row
// a stock item, an amount a column (nil: not in that size); the choices'
// stock (加珍珠 +40 g, 少糖 −50%) after.
type RecipeTable struct {
	ItemID int64            `json:"item_id"`
	Cols   []string         `json:"cols"`
	Rows   []RecipeTableRow `json:"rows"`
	Sig    string           `json:"sig"`
}

type RecipeTableRow struct {
	Name string `json:"name"`
	Unit string `json:"unit"`
	// only for takeout (delivery and pickup) or dine-in
	Only string `json:"only,omitempty"`
	// a choice's: its name; Add (so much more) or Pct (the recipe's row
	// changed by so many percent)
	Choice string   `json:"choice,omitempty"`
	Pct    *int     `json:"pct,omitempty"`
	Qty    []*int64 `json:"qty"`
}

var errNoRecipe = Err(http.StatusUnprocessableEntity, "RECIPE_NONE", "this good is not taken from stock by a recipe")

// ItemRecipeTable is the good's recipe as an ingredient table.
func (a *App) ItemRecipeTable(ctx context.Context, branchID, itemID int64) (*RecipeTable, error) {
	tab, err := a.ItemStockTab(ctx, nil, branchID, itemID)
	if err != nil {
		return nil, err
	}
	if tab.Mode != "recipe" || len(tab.Lines) == 0 {
		return nil, errNoRecipe
	}
	out := &RecipeTable{ItemID: itemID, Cols: []string{}, Rows: []RecipeTableRow{}}
	// a column for every size once any size has rows of its own: the sizes
	// without take the row for every size (B17b-6), as stock does
	anySpec := false
	for _, l := range tab.Lines {
		anySpec = anySpec || l.SpecID != nil
	}
	var specs []int64
	if anySpec {
		for _, c := range tab.Choices {
			if c.Spec && len(specs) < trainingTableCols {
				specs = append(specs, c.ID)
				out.Cols = append(out.Cols, firstRunes(c.Name, trainingColMax))
			}
		}
	}
	n := max(1, len(specs))
	type acc struct {
		name, unit string
		base       []RecipeRow // the rows for every size
		by         map[int64][]RecipeRow
	}
	var order []int64
	rows := map[int64]*acc{}
	for _, l := range tab.Lines {
		r, ok := rows[l.StockItemID]
		if !ok {
			r = &acc{name: l.Name, unit: l.Unit, by: map[int64][]RecipeRow{}}
			rows[l.StockItemID] = r
			order = append(order, l.StockItemID)
		}
		if l.SpecID == nil {
			r.base = append(r.base, l)
		} else {
			r.by[*l.SpecID] = append(r.by[*l.SpecID], l)
		}
	}
	// what a size takes of it, for dine-in or takeout: the size's row beats
	// the row for every size (stock.Need), each only where its channel is
	pick := func(ls []RecipeRow, takeout bool) *int64 {
		for _, l := range ls {
			if l.Only == "" || (l.Only == "takeout") == takeout {
				q := l.Qty
				return &q
			}
		}
		return nil
	}
	cells := func(r *acc, takeout bool) []*int64 {
		qty := make([]*int64, n)
		for j := range n {
			if j < len(specs) {
				if q := pick(r.by[specs[j]], takeout); q != nil {
					qty[j] = q
					continue
				}
			}
			qty[j] = pick(r.base, takeout)
		}
		return qty
	}
	same := func(a, b []*int64) bool {
		for j := range a {
			if (a[j] == nil) != (b[j] == nil) || (a[j] != nil && *a[j] != *b[j]) {
				return false
			}
		}
		return true
	}
	some := func(q []*int64) bool {
		for _, x := range q {
			if x != nil {
				return true
			}
		}
		return false
	}
	for _, id := range order {
		r := rows[id]
		dine, out2 := cells(r, false), cells(r, true)
		// one row when dine-in and takeout take the same; else a row for
		// each, so a takeout-only row is not shown as always (B17b-6)
		if same(dine, out2) {
			out.Rows = append(out.Rows, RecipeTableRow{Name: r.name, Unit: r.unit, Qty: dine})
			continue
		}
		if some(dine) {
			out.Rows = append(out.Rows, RecipeTableRow{Name: r.name, Unit: r.unit, Only: "dine_in", Qty: dine})
		}
		if some(out2) {
			out.Rows = append(out.Rows, RecipeTableRow{Name: r.name, Unit: r.unit, Only: "takeout", Qty: out2})
		}
	}
	for _, c := range tab.Choices {
		if c.Spec {
			continue
		}
		for _, l := range c.Lines {
			row := RecipeTableRow{Name: l.Name, Unit: l.Unit, Only: l.Only, Choice: c.Name, Qty: make([]*int64, n)}
			if l.Mode == "adjust" {
				p := l.Pct
				row.Pct = &p
			} else {
				q := l.Qty
				for j := range n {
					row.Qty[j] = &q
				}
			}
			out.Rows = append(out.Rows, row)
		}
	}
	if len(out.Rows) > trainingTableRows {
		out.Rows = out.Rows[:trainingTableRows]
	}
	b, err := json.Marshal(struct {
		C []string
		R []RecipeTableRow
	}{out.Cols, out.Rows})
	if err != nil {
		return nil, err
	}
	h := sha256.Sum256(b)
	out.Sig = hex.EncodeToString(h[:6])
	return out, nil
}
