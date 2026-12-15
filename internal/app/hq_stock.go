package app

// What the head office's goods take from stock (docs/CHAIN_DESIGN.md §7.7,
// second batch, second half, part three; 用料, docs/INVENTORY_DESIGN.md §6):
// not at all, by the piece, or by recipe, with what template choices add or
// change. Written at the head office (on the good and on its templates'
// choices) and handed down with the good; locked at the stores. Stock items
// are the merchant's already; how many a store has stays the store's: it sets
// how many of a good sold by the piece it has (仅剩 N 份) and 每天补到 N 份.
//
// "售罄、仅剩 N 份门店永远能点" (§7.3): where the head office says "not from
// stock", or says "by recipe" and the store does not manage inventory (so the
// recipe is not taken there), the store may still sell so many and no more of
// a good: its own stock item for that good (for_item), as a store good. The
// recipe rows stay; they are taken again from the day the store manages
// inventory, or the head office hands the good down while it does.

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

var errHQStock = Err(http.StatusConflict, "HQ_STOCK", "the head office writes what this good takes from stock: the store sets only how many it has")

// HQStock is a head office good's 用料: Mode "" (not from stock), count (by
// the piece: StockItemID a stock item of the merchant's, 0 the good's own, one
// for the whole chain) or recipe (Lines, a spec being a choice of a head
// office 选规格 template the good uses; Choices its own rows for template
// choices, in place of the template's, maybe none).
type HQStock struct {
	Mode        string          `json:"mode"`
	StockItemID int64           `json:"stock_item_id"`
	Lines       []RecipeRow     `json:"lines"`
	Choices     []HQChoiceStock `json:"choices"`
}

// HQChoiceStock is a head office good's own 用料 of a template choice.
type HQChoiceStock struct {
	ID    int64            `json:"id"`
	Lines []OptionStockRow `json:"lines"`
}

// liveStock keeps of a good's 用料 what its templates still offer: a recipe
// row for a spec it no longer has, or its own rows for a choice it no longer
// has, are left out.
func liveStock(tpls map[int64]*OptionTemplate, in *HQItemInput) {
	st := &in.Stock
	if st.Lines == nil {
		st.Lines = []RecipeRow{}
	}
	if st.Choices == nil {
		st.Choices = []HQChoiceStock{}
	}
	spec, choice := map[int64]bool{}, map[int64]bool{}
	for _, id := range in.Templates {
		if t := tpls[id]; t != nil {
			for _, x := range t.Items {
				choice[x.ID] = true
				if t.Purpose == PurposeSpec {
					spec[x.ID] = true
				}
			}
		}
	}
	st.Lines = slices.DeleteFunc(st.Lines, func(r RecipeRow) bool { return r.SpecID != nil && !spec[*r.SpecID] })
	st.Choices = slices.DeleteFunc(st.Choices, func(c HQChoiceStock) bool { return !choice[c.ID] })
}

// cleanHQStock checks a head office good's 用料 as the store's 用料 tab
// does (SaveItemStock): stock items of the merchant's that stand for no good,
// a spec of a 选规格 template of the good's, so much once for each spec.
func cleanHQStock(ctx context.Context, q Querier, merchantID, id int64, in *HQItemInput) error {
	st := &in.Stock
	st.Mode = strings.TrimSpace(st.Mode)
	switch st.Mode {
	case "":
		*st = HQStock{}
	case "count":
		st.Lines, st.Choices = nil, nil
		if st.StockItemID != 0 {
			var expand bool
			err := q.QueryRow(ctx, `SELECT class = 'semi' AND semi_mode = 'expand' FROM stock_items WHERE id=$1 AND merchant_id=$2 AND NOT archived
				AND for_item IS NULL AND (for_hq_item IS NULL OR for_hq_item=$3)`, st.StockItemID, merchantID, id).Scan(&expand)
			if isNoRows(err) {
				return ErrValidation("no such stock item")
			} else if err != nil {
				return err
			}
			// made as it is used, it has no book at any store to sell from:
			// as a store's own good is told (itemCount; review 5b80f72 B08-2)
			if expand {
				return errSemiExpand
			}
		}
	case "recipe":
		st.StockItemID = 0
	default:
		return ErrValidation("mode is count, recipe or nothing")
	}
	if st.Lines == nil {
		st.Lines = []RecipeRow{}
	}
	if st.Choices == nil {
		st.Choices = []HQChoiceStock{}
	}
	if st.Mode != "recipe" {
		return nil
	}
	if len(st.Lines) > recipeLinesMax {
		return ErrValidation("at most 40 recipe rows")
	}
	if len(st.Choices) > 100 {
		return ErrValidation("at most 100 choices")
	}
	list, err := loadHQTemplates(ctx, q, merchantID)
	if err != nil {
		return err
	}
	tpls := hqTemplateMap(list)
	spec, choice := map[int64]bool{}, map[int64]bool{}
	for _, tid := range in.Templates {
		if t := tpls[tid]; t != nil {
			for _, x := range t.Items {
				choice[x.ID] = true
				if t.Purpose == PurposeSpec {
					spec[x.ID] = true
				}
			}
		}
	}
	ids := []int64{}
	seen := map[[2]int64]bool{}
	for i := range st.Lines {
		r := &st.Lines[i]
		r.Name, r.Unit = "", ""
		if r.Qty < 0 || r.Qty > 1_000_000_000 {
			return ErrValidation("a recipe row needs how much of it")
		}
		if r.Only != "" && r.Only != "takeout" && r.Only != "dine_in" {
			return ErrValidation("only is takeout, dine_in or nothing")
		}
		if r.YieldPct != nil && (*r.YieldPct < 1 || *r.YieldPct > 100) {
			return ErrValidation("the yield is 1 to 100%")
		}
		var sp int64
		if r.SpecID != nil {
			if !spec[*r.SpecID] {
				return ErrValidation("a spec must be one the item offers")
			}
			sp = *r.SpecID
		}
		k := [2]int64{r.StockItemID, sp}
		if seen[k] {
			return ErrValidation("a stock item is in the recipe once for each spec")
		}
		seen[k] = true
		ids = append(ids, r.StockItemID)
	}
	done := map[int64]bool{}
	for i := range st.Choices {
		c := &st.Choices[i]
		if !choice[c.ID] {
			return ErrValidation("a choice must be one the item offers")
		}
		if done[c.ID] {
			return ErrValidation("a choice is written once")
		}
		done[c.ID] = true
		if c.Lines == nil {
			c.Lines = []OptionStockRow{}
		}
		if err := cleanOptRows(c.Lines); err != nil {
			return err
		}
		for _, l := range c.Lines {
			ids = append(ids, l.StockItemID)
		}
	}
	return stockItemsOK(ctx, q, merchantID, ids)
}

// cleanOptRows checks what a choice adds or changes, as saveChoiceStock does.
func cleanOptRows(lines []OptionStockRow) error {
	if len(lines) > 10 {
		return ErrValidation("at most 10 stock rows for a choice")
	}
	seen := map[int64]bool{}
	for i := range lines {
		l := &lines[i]
		l.Mode, l.Name, l.Unit = strings.TrimSpace(l.Mode), "", ""
		switch {
		case l.Mode == "add" && l.Qty > 0 && l.Qty <= stockQtyMax:
			l.Pct = 0
		case l.Mode == "adjust" && l.Pct >= -100 && l.Pct <= 100 && l.Pct != 0:
			l.Qty = 0
		default:
			return ErrValidation("a choice adds so much, or changes the recipe by a percentage")
		}
		if l.Only != "" && l.Only != "takeout" && l.Only != "dine_in" {
			return ErrValidation("only is takeout, dine_in or nothing")
		}
		if seen[l.StockItemID] {
			return ErrValidation("a stock item is in a choice's rows once")
		}
		seen[l.StockItemID] = true
	}
	return nil
}

// stockItemsOK says the stock items are the merchant's, not taken out and
// not standing for a good sold by the piece.
func stockItemsOK(ctx context.Context, q Querier, merchantID int64, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	var n int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM stock_items WHERE id = ANY($1) AND merchant_id=$2 AND NOT archived
		AND for_item IS NULL AND for_hq_item IS NULL`, ids, merchantID).Scan(&n); err != nil {
		return err
	}
	uniq := map[int64]bool{}
	for _, id := range ids {
		uniq[id] = true
	}
	if n != len(uniq) {
		return ErrValidation("a recipe row must be a stock item of the merchant")
	}
	return nil
}

// keepLiveStock keeps of a version's 用料 the stock items still there to be
// taken: a row of one taken out since is left out, and a good sold by the
// piece as one goes back to its own.
func keepLiveStock(ctx context.Context, tx pgx.Tx, merchantID int64, now *HQItem, in *HQItemInput) error {
	st := &in.Stock
	var self int64
	if now != nil {
		self = now.ID
	}
	live := map[int64]bool{}
	if err := rowsEach(ctx, tx, `SELECT id FROM stock_items WHERE merchant_id=$1 AND NOT archived AND for_item IS NULL
		AND for_hq_item IS NULL`, []any{merchantID}, func(r pgx.Rows) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		live[id] = true
		return nil
	}); err != nil {
		return err
	}
	if st.Mode == "count" && st.StockItemID != 0 && !live[st.StockItemID] {
		var own bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_items WHERE id=$1 AND for_hq_item=$2 AND NOT archived)`,
			st.StockItemID, self).Scan(&own); err != nil {
			return err
		}
		if !own {
			st.StockItemID = 0
		}
	}
	st.Lines = slices.DeleteFunc(st.Lines, func(r RecipeRow) bool { return !live[r.StockItemID] })
	for i := range st.Choices {
		st.Choices[i].Lines = slices.DeleteFunc(st.Choices[i].Lines, func(l OptionStockRow) bool { return !live[l.StockItemID] })
	}
	return nil
}

// ownHQStock makes (or names again) the stock item a head office good sold
// by the piece is, one for the chain.
func ownHQStock(ctx context.Context, tx pgx.Tx, merchantID, id int64, name string, byID int64) (int64, error) {
	var sid int64
	err := tx.QueryRow(ctx, `UPDATE stock_items SET name=$2, archived=false, updated_at=now() WHERE for_hq_item=$1 RETURNING id`,
		id, clipRunes(name, stockNameMax)).Scan(&sid)
	if isNoRows(err) {
		err = tx.QueryRow(ctx, `INSERT INTO stock_items (merchant_id, class, name, unit, stop_default, for_hq_item, created_by)
			VALUES ($1, 'product', $2, 'pc', true, $3, $4) RETURNING id`, merchantID, clipRunes(name, stockNameMax), id, nullID(byID)).Scan(&sid)
	}
	return sid, err
}

// ---- the head office's templates: what their choices take ----

// HQTemplateStock is the 用料 of a head office template's choices, in the
// shape of the store's (TemplateStock).
func (a *App) HQTemplateStock(ctx context.Context, s *HQScope, id int64) ([]TemplateStockChoice, error) {
	if !s.Can(PermHQItems) {
		return nil, errHQForbidden
	}
	out := []TemplateStockChoice{}
	names, err := merchantStockNames(ctx, a.DB, s.MerchantID)
	if err != nil {
		return nil, err
	}
	n := 0
	err = rowsEach(ctx, a.DB, `SELECT x.id, x.name, x.stock FROM hq_option_template_items x JOIN hq_option_templates t ON t.id = x.template_id
		WHERE t.id=$1 AND t.merchant_id=$2 AND NOT t.archived AND NOT x.removed ORDER BY x.sort, x.id`, []any{id, s.MerchantID}, func(r pgx.Rows) error {
		c := TemplateStockChoice{}
		var raw []byte
		if err := r.Scan(&c.ID, &c.Name, &raw); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &c.Lines); err != nil {
			return err
		}
		if c.Lines == nil {
			c.Lines = []OptionStockRow{}
		}
		for i := range c.Lines {
			nm := names[c.Lines[i].StockItemID]
			c.Lines[i].Name, c.Lines[i].Unit = nm[0], nm[1]
		}
		out = append(out, c)
		n++
		return nil
	})
	if err == nil && n == 0 {
		var ok bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hq_option_templates WHERE id=$1 AND merchant_id=$2 AND NOT archived)`,
			id, s.MerchantID).Scan(&ok); err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrNotFound
		}
	}
	return out, err
}

// merchantStockNames are the merchant's stock items' names and units.
func merchantStockNames(ctx context.Context, q Querier, merchantID int64) (map[int64][2]string, error) {
	out := map[int64][2]string{}
	err := rowsEach(ctx, q, `SELECT id, name, unit FROM stock_items WHERE merchant_id=$1`, []any{merchantID}, func(r pgx.Rows) error {
		var id int64
		var n [2]string
		if err := r.Scan(&id, &n[0], &n[1]); err != nil {
			return err
		}
		out[id] = n
		return nil
	})
	return out, err
}

// HQSaveTemplateStock replaces the 用料 of a head office template's choices;
// the goods using it wait to be handed down.
func (a *App) HQSaveTemplateStock(ctx context.Context, s *HQScope, by *User, id int64, in []TemplateStockChoice) error {
	if !s.Can(PermHQItems) {
		return errHQForbidden
	}
	ids := []int64{}
	for i := range in {
		if in[i].Lines == nil {
			in[i].Lines = []OptionStockRow{}
		}
		if err := cleanOptRows(in[i].Lines); err != nil {
			return err
		}
		for _, l := range in[i].Lines {
			ids = append(ids, l.StockItemID)
		}
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hq_option_templates WHERE id=$1 AND merchant_id=$2 AND NOT archived)`,
			id, s.MerchantID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		if err := stockItemsOK(ctx, tx, s.MerchantID, ids); err != nil {
			return err
		}
		for _, c := range in {
			tag, err := tx.Exec(ctx, `UPDATE hq_option_template_items SET stock=$3 WHERE id=$1 AND template_id=$2 AND NOT removed`, c.ID, id, jsonOf(c.Lines))
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrValidation("a choice of another template")
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE hq_option_templates SET updated_by=$2, updated_at=now() WHERE id=$1`, id, by.ID); err != nil {
			return err
		}
		if err := touchHQUsers(ctx, tx, s.MerchantID, id); err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "templates.stock", map[string]any{"id": id})
	})
}

// loadHQChoiceStock reads what the head office's template choices take.
func loadHQChoiceStock(ctx context.Context, q Querier, merchantID int64) (map[int64][]OptionStockRow, error) {
	out := map[int64][]OptionStockRow{}
	err := rowsEach(ctx, q, `SELECT x.id, x.stock FROM hq_option_template_items x JOIN hq_option_templates t ON t.id = x.template_id
		WHERE t.merchant_id=$1 AND NOT t.archived AND NOT x.removed AND x.stock <> '[]'`, []any{merchantID}, func(r pgx.Rows) error {
		var id int64
		var raw []byte
		if err := r.Scan(&id, &raw); err != nil {
			return err
		}
		var l []OptionStockRow
		if err := json.Unmarshal(raw, &l); err != nil {
			return err
		}
		if len(l) > 0 {
			out[id] = l
		}
		return nil
	})
	return out, err
}

// sameOptRows compares choice rows as the head office writes them.
func sameOptRows(a, b []OptionStockRow) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.StockItemID != y.StockItemID || x.Mode != y.Mode || x.Qty != y.Qty || x.Pct != y.Pct || x.Only != y.Only {
			return false
		}
	}
	return true
}

// writeOptRows replaces a store choice's rows: the template's (item 0) or a
// store good's own. The head office checked them.
func writeOptRows(ctx context.Context, tx pgx.Tx, choice, itemID int64, lines []OptionStockRow) error {
	if _, err := tx.Exec(ctx, `DELETE FROM option_stock_lines WHERE template_item_id=$1 AND COALESCE(item_id, 0)=$2`, choice, itemID); err != nil {
		return err
	}
	for _, l := range lines {
		if _, err := tx.Exec(ctx, `INSERT INTO option_stock_lines (template_item_id, item_id, stock_item_id, mode, qty, pct, channel)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`, choice, nullID(itemID), l.StockItemID, l.Mode, l.Qty, l.Pct, l.Only); err != nil {
			return err
		}
	}
	return nil
}

// ---- a store's copy ----

// hqStockAt is how a store's copy of a good is taken from stock, in the head
// office's terms (its specs and choices): what the head office handed down
// (Mode) and how the store takes it (Row: "" not at all, own (the store's
// own 仅剩 N 份), count (by the piece, Stock), recipe).
type hqStockAt struct {
	Mode    string       `json:"mode"`
	Row     string       `json:"row"`
	Stock   int64        `json:"stock_item_id,omitempty"`
	Lines   []hqRecipeAt `json:"lines,omitempty"`
	Choices []hqChoiceAt `json:"choices,omitempty"`
}

type hqRecipeAt struct {
	Stock int64  `json:"stock_item_id"`
	Spec  int64  `json:"spec,omitempty"`
	Qty   int64  `json:"qty"`
	Yield *int   `json:"yield_pct,omitempty"`
	Only  string `json:"only,omitempty"`
}

type hqChoiceAt struct {
	Choice int64            `json:"choice"`
	Lines  []OptionStockRow `json:"lines"`
}

// loadCopyStock reads how the stores' copies are taken from stock, and which
// stores manage inventory.
func loadCopyStock(ctx context.Context, q Querier, b *hqBook) error {
	b.invOn = map[int64]bool{}
	if err := rowsEach(ctx, q, `SELECT s.branch_id FROM inventory_settings s JOIN branches b ON b.id = s.branch_id
		WHERE b.merchant_id=$1 AND s.enabled`, []any{b.merchantID}, func(r pgx.Rows) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		b.invOn[id] = true
		return nil
	}); err != nil {
		return err
	}
	b.ownStock = map[int64]int64{}
	if err := rowsEach(ctx, q, `SELECT for_hq_item, id FROM stock_items WHERE merchant_id=$1 AND for_hq_item IS NOT NULL`,
		[]any{b.merchantID}, func(r pgx.Rows) error {
			var h, id int64
			if err := r.Scan(&h, &id); err != nil {
				return err
			}
			b.ownStock[h] = id
			return nil
		}); err != nil {
		return err
	}
	byItem := map[int64]*hqCopyRow{}
	for _, c := range b.copies {
		c.stock = hqStockAt{Mode: c.hqStock}
		byItem[c.ItemID] = c
	}
	if len(byItem) == 0 {
		return nil
	}
	if err := rowsEach(ctx, q, `SELECT m.item_id, m.mode, COALESCE(m.stock_item_id, 0), COALESCE(s.for_item = m.item_id, false)
		FROM menu_item_stock m JOIN menu_items i ON i.id = m.item_id JOIN branches b ON b.id = i.branch_id
		LEFT JOIN stock_items s ON s.id = m.stock_item_id
		WHERE b.merchant_id=$1 AND i.hq_item_id IS NOT NULL`, []any{b.merchantID}, func(r pgx.Rows) error {
		var id, sid int64
		var mode string
		var own bool
		if err := r.Scan(&id, &mode, &sid, &own); err != nil {
			return err
		}
		if c := byItem[id]; c != nil {
			switch {
			case mode == "recipe":
				c.stock.Row = "recipe"
			case own:
				c.stock.Row = "own"
			default:
				c.stock.Row, c.stock.Stock = "count", sid
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if err := rowsEach(ctx, q, `SELECT r.item_id, r.stock_item_id, COALESCE(x.hq_item_id, CASE WHEN r.spec_id IS NULL THEN 0 ELSE -1 END),
			r.qty, r.yield_pct, r.channel
		FROM recipe_lines r JOIN menu_items i ON i.id = r.item_id JOIN branches b ON b.id = i.branch_id
		LEFT JOIN option_template_items x ON x.id = r.spec_id
		WHERE b.merchant_id=$1 AND i.hq_item_id IS NOT NULL ORDER BY r.sort, r.id`, []any{b.merchantID}, func(r pgx.Rows) error {
		var id int64
		var l hqRecipeAt
		if err := r.Scan(&id, &l.Stock, &l.Spec, &l.Qty, &l.Yield, &l.Only); err != nil {
			return err
		}
		if c := byItem[id]; c != nil {
			c.stock.Lines = append(c.stock.Lines, l)
		}
		return nil
	}); err != nil {
		return err
	}
	// the goods' own rows for choices, in the head office's order of them
	return rowsEach(ctx, q, `SELECT c.item_id, COALESCE(x.hq_item_id, -1), o.stock_item_id, o.mode, o.qty, o.pct, o.channel
		FROM item_choice_stock c JOIN menu_items i ON i.id = c.item_id JOIN branches b ON b.id = i.branch_id
		JOIN option_template_items x ON x.id = c.template_item_id
		LEFT JOIN option_stock_lines o ON o.item_id = c.item_id AND o.template_item_id = c.template_item_id
		WHERE b.merchant_id=$1 AND i.hq_item_id IS NOT NULL ORDER BY c.item_id, x.hq_item_id, o.id`, []any{b.merchantID},
		func(r pgx.Rows) error {
			var id, choice int64
			var st, qty *int64
			var mode, only *string
			var pct *int
			if err := r.Scan(&id, &choice, &st, &mode, &qty, &pct, &only); err != nil {
				return err
			}
			c := byItem[id]
			if c == nil {
				return nil
			}
			n := len(c.stock.Choices)
			if n == 0 || c.stock.Choices[n-1].Choice != choice {
				c.stock.Choices = append(c.stock.Choices, hqChoiceAt{Choice: choice, Lines: []OptionStockRow{}})
				n++
			}
			if st != nil {
				c.stock.Choices[n-1].Lines = append(c.stock.Choices[n-1].Lines,
					OptionStockRow{StockItemID: *st, Mode: *mode, Qty: *qty, Pct: *pct, Only: *only})
			}
			return nil
		})
}

// stockLine is how handing good it down makes store s take it from stock,
// and whether that changes anything there.
func (b *hqBook) stockLine(it *HQItem, s *HQItemsStore, cp *hqCopyRow) (hqStockAt, bool) {
	st := it.Stock
	w := hqStockAt{Mode: st.Mode}
	var cur *hqStockAt
	if cp != nil {
		cur = &cp.stock
	}
	switch st.Mode {
	case "":
		if cur != nil && cur.Row == "own" {
			w.Row = "own"
		}
	case "count":
		w.Row, w.Stock = "count", st.StockItemID
		if w.Stock == 0 {
			w.Stock = b.ownStock[it.ID]
		}
	case "recipe":
		w.Row = "recipe"
		if cur != nil && cur.Row == "own" && !b.invOn[s.ID] {
			w.Row = "own"
		}
		for _, r := range st.Lines {
			l := hqRecipeAt{Stock: r.StockItemID, Qty: r.Qty, Yield: r.YieldPct, Only: r.Only}
			if r.SpecID != nil {
				l.Spec = *r.SpecID
			}
			w.Lines = append(w.Lines, l)
		}
		ch := slices.Clone(st.Choices)
		slices.SortFunc(ch, func(x, y HQChoiceStock) int { return int(x.ID - y.ID) })
		for _, c := range ch {
			lines := c.Lines
			if lines == nil {
				lines = []OptionStockRow{}
			}
			w.Choices = append(w.Choices, hqChoiceAt{Choice: c.ID, Lines: lines})
		}
	}
	if cur == nil {
		return w, false
	}
	return w, string(jsonOf(w)) != string(jsonOf(*cur))
}

// applyStock writes how a store's copy is taken from stock as the head office
// handed it down (ln.after.Stock), its template copies in step already
// (applyOptions).
func applyStock(ctx context.Context, tx pgx.Tx, b *hqBook, ln *HQPublishLine) error {
	w := ln.after.Stock
	item := ln.MenuItemID
	if w == nil {
		return nil
	}
	// what the store has now: a good linked (关联) keeps its own 仅剩 N 份 as a copy does
	var row string
	var was, own int64
	err := tx.QueryRow(ctx, `SELECT m.mode, COALESCE(m.stock_item_id, 0), COALESCE((SELECT id FROM stock_items WHERE for_item=$1), 0)
		FROM menu_item_stock m WHERE m.item_id=$1`, item).Scan(&row, &was, &own)
	if err != nil && !isNoRows(err) {
		return err
	}
	isOwn := row == "count" && was != 0 && was == own
	keepOwn := isOwn && (w.Mode == "" || w.Mode == "recipe" && !b.invOn[ln.BranchID])
	// what was written is what the store has now (a linked good's own 仅剩 N 份 too)
	switch {
	case keepOwn:
		w.Row = "own"
	case w.Mode == "":
		w.Row = ""
	default:
		w.Row = w.Mode
	}
	if _, err := tx.Exec(ctx, `UPDATE menu_items SET hq_stock=$2 WHERE id=$1`, item, w.Mode); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM recipe_lines WHERE item_id=$1`, item); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM option_stock_lines WHERE item_id=$1`, item); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM item_choice_stock WHERE item_id=$1`, item); err != nil {
		return err
	}
	switch {
	case keepOwn:
	case w.Mode == "":
		if _, err := tx.Exec(ctx, `DELETE FROM menu_item_stock WHERE item_id=$1`, item); err != nil {
			return err
		}
	case w.Mode == "count":
		sid := w.Stock
		if sid == 0 {
			if sid, err = ownHQStock(ctx, tx, b.merchantID, ln.ItemID, ln.item.Name, 0); err != nil {
				return err
			}
			b.ownStock[ln.ItemID] = sid
			w.Stock = sid
		}
		if _, err := tx.Exec(ctx, `INSERT INTO menu_item_stock (item_id, mode, stock_item_id) VALUES ($1, 'count', $2)
			ON CONFLICT (item_id) DO UPDATE SET mode='count', stock_item_id=$2, updated_by=NULL, updated_at=now()`, item, sid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO stock_levels (branch_id, stock_item_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			ln.BranchID, sid); err != nil {
			return err
		}
	default:
		if _, err := tx.Exec(ctx, `INSERT INTO menu_item_stock (item_id, mode) VALUES ($1, 'recipe')
			ON CONFLICT (item_id) DO UPDATE SET mode='recipe', stock_item_id=NULL, updated_by=NULL, updated_at=now()`, item); err != nil {
			return err
		}
	}
	if was != 0 && !keepOwn && (w.Mode != "count" || w.Stock != was) {
		if err := dropRefill(ctx, tx, ln.BranchID, was); err != nil {
			return err
		}
	}
	if w.Mode != "recipe" {
		return nil
	}
	// the head office's specs and choices are the store's copies' (choice → template copy)
	storeChoice := func(hq int64) int64 {
		if t := b.choiceTpl[hq]; t != 0 {
			if d := b.copyDone[[2]int64{t, ln.BranchID}]; d != nil {
				return d.byHQ[hq]
			}
		}
		return 0
	}
	for i, r := range w.Lines {
		var spec *int64
		if r.Spec != 0 {
			id := storeChoice(r.Spec)
			if id == 0 {
				continue
			}
			spec = &id
		}
		if _, err := tx.Exec(ctx, `INSERT INTO recipe_lines (item_id, spec_id, stock_item_id, qty, yield_pct, channel, sort)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`, item, spec, r.Stock, r.Qty, r.Yield, r.Only, i); err != nil {
			return err
		}
	}
	for _, c := range w.Choices {
		id := storeChoice(c.Choice)
		if id == 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO item_choice_stock (item_id, template_item_id) VALUES ($1, $2)`, item, id); err != nil {
			return err
		}
		if err := writeOptRows(ctx, tx, id, item, c.Lines); err != nil {
			return err
		}
	}
	return nil
}

// ---- at the store ----

// hqStockHere is what a store may do with the 用料 of a head office good it
// sells (its own 仅剩 N 份 where the head office's recipe is not taken).
type hqStockHere struct {
	mode  string // what the head office handed down
	invOn bool
	row   string // "", count, recipe
	stock int64  // by the piece: the stock item
	own   bool   // the store's own 仅剩 N 份
}

// storeHQStock reads it; nil: the store's own good.
func storeHQStock(ctx context.Context, tx pgx.Tx, branchID, itemID int64) (*hqStockHere, error) {
	var hq bool
	h := &hqStockHere{}
	if err := tx.QueryRow(ctx, `SELECT i.hq_item_id IS NOT NULL, i.hq_stock, COALESCE(s.enabled, false), COALESCE(m.mode, ''),
			COALESCE(m.stock_item_id, 0), COALESCE(k.for_item = i.id, false)
		FROM menu_items i LEFT JOIN inventory_settings s ON s.branch_id = i.branch_id
		LEFT JOIN menu_item_stock m ON m.item_id = i.id LEFT JOIN stock_items k ON k.id = m.stock_item_id
		WHERE i.id=$1 AND i.branch_id=$2`, itemID, branchID).Scan(&hq, &h.mode, &h.invOn, &h.row, &h.stock, &h.own); err != nil {
		return nil, wrap("stock: the item", err)
	}
	if !hq {
		return nil, nil
	}
	return h, nil
}

// ownLimitOK says whether the store may sell only so many of it: the head
// office's recipe is not taken here, or it takes nothing from stock.
func (h *hqStockHere) ownLimitOK() bool {
	return h.mode == "" || h.mode == "recipe" && !h.invOn
}

// hqOwnLimit makes the store sell only so many of a head office good (its
// own stock item, as a store good's 限量), the head office's recipe rows
// kept.
func hqOwnLimit(ctx context.Context, tx pgx.Tx, branchID, itemID int64, actor Actor) (int64, error) {
	mid, err := merchantOfBranch(ctx, tx, branchID)
	if err != nil {
		return 0, err
	}
	var sid int64
	err = tx.QueryRow(ctx, `SELECT id FROM stock_items WHERE for_item=$1`, itemID).Scan(&sid)
	if isNoRows(err) {
		err = tx.QueryRow(ctx, `INSERT INTO stock_items (merchant_id, class, name, unit, stop_default, for_item, created_by)
			SELECT $1, 'product', left(name, $4), 'pc', true, id, $3 FROM menu_items WHERE id=$2 RETURNING id`,
			mid, itemID, nullID(actor.ID), stockNameMax).Scan(&sid)
	}
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE stock_items SET archived=false WHERE id=$1`, sid); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO menu_item_stock (item_id, mode, stock_item_id, updated_by) VALUES ($1, 'count', $2, $3)
		ON CONFLICT (item_id) DO UPDATE SET mode='count', stock_item_id=$2, updated_by=$3, updated_at=now()`,
		itemID, sid, nullID(actor.ID)); err != nil {
		return 0, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO stock_levels (branch_id, stock_item_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, branchID, sid)
	return sid, err
}

// hqOwnLimitOff ends the store's own 仅剩 N 份 of a head office good: back to
// the head office's recipe, or to nothing from stock.
func hqOwnLimitOff(ctx context.Context, tx pgx.Tx, branchID, itemID int64, h *hqStockHere) error {
	if !h.own {
		return nil
	}
	var err error
	if h.mode == "recipe" {
		_, err = tx.Exec(ctx, `UPDATE menu_item_stock SET mode='recipe', stock_item_id=NULL, updated_at=now() WHERE item_id=$1`, itemID)
	} else {
		_, err = tx.Exec(ctx, `DELETE FROM menu_item_stock WHERE item_id=$1`, itemID)
	}
	if err != nil {
		return err
	}
	return dropRefill(ctx, tx, branchID, h.stock)
}

// hqLimit is the quick 限量 (menu list, Excel) of a head office good: how many
// of the head office's stock item the store has, or the store's own 仅剩 N 份
// where it may.
func hqLimit(ctx context.Context, tx pgx.Tx, branchID, itemID int64, n *int64, h *hqStockHere, actor Actor) error {
	switch {
	case h.mode == "count" && h.row == "count":
		if n == nil {
			return errHQStock
		}
		return setStockQty(ctx, tx, branchID, h.stock, *n*1000, "item:"+jsonID(itemID), actor)
	case !h.ownLimitOK():
		return errHQStock
	case n == nil:
		return hqOwnLimitOff(ctx, tx, branchID, itemID, h)
	}
	sid, err := hqOwnLimit(ctx, tx, branchID, itemID, actor)
	if err != nil {
		return err
	}
	return setStockQty(ctx, tx, branchID, sid, *n*1000, "item:"+jsonID(itemID), actor)
}

// saveHQItemStock is the store's 用料 tab of a head office good: only how
// many it has (and 每天补到 N 份), or its own 仅剩 N 份 where it may.
func saveHQItemStock(ctx context.Context, tx pgx.Tx, branchID, itemID int64, in ItemStockInput, h *hqStockHere, actor Actor) error {
	sid := h.stock
	switch {
	case h.mode == "count" && h.row == "count":
		if in.Mode != "count" {
			return errHQStock
		}
	case h.mode == "recipe" && h.invOn:
		// the head office's recipe is taken here: nothing for the store to set
		return errHQStock
	case in.Mode == "count":
		if !h.ownLimitOK() {
			return errHQStock
		}
		var err error
		if sid, err = hqOwnLimit(ctx, tx, branchID, itemID, actor); err != nil {
			return err
		}
	case in.Mode == "" || in.Mode == "recipe" && h.mode == "recipe":
		if in.Mode == "" && h.mode == "recipe" {
			return errHQStock
		}
		return hqOwnLimitOff(ctx, tx, branchID, itemID, h)
	default:
		return errHQStock
	}
	if _, err := tx.Exec(ctx, `UPDATE stock_levels SET refill_to=$3, updated_at=now() WHERE branch_id=$1 AND stock_item_id=$2`,
		branchID, sid, scaleMilli(in.RefillTo)); err != nil {
		return err
	}
	if in.Qty != nil {
		return setStockQty(ctx, tx, branchID, sid, *in.Qty*1000, "item:"+jsonID(itemID), actor)
	}
	return nil
}

// hqRecipesBack puts the head office's recipes back where the store sold only
// so many of a good while it did not manage inventory: it does now.
func hqRecipesBack(ctx context.Context, tx pgx.Tx, branchID int64) error {
	rows, err := tx.Query(ctx, `UPDATE menu_item_stock m SET mode='recipe', stock_item_id=NULL, updated_at=now()
		FROM menu_items i, stock_items s
		WHERE i.id = m.item_id AND s.id = m.stock_item_id AND i.branch_id=$1 AND i.hq_stock = 'recipe' AND m.mode = 'count'
			AND s.for_item = i.id
		RETURNING s.id`, branchID)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := dropRefill(ctx, tx, branchID, id); err != nil {
			return err
		}
	}
	return nil
}

// HQStockPicks are the merchant's stock items a head office good's 用料 can
// take: not those standing for a good sold by the piece.
func (a *App) HQStockPicks(ctx context.Context, s *HQScope) ([]StockPick, error) {
	if !s.Can(PermHQItems) {
		return nil, errHQForbidden
	}
	rows, err := a.DB.Query(ctx, `SELECT id, name, unit, class, class = 'semi' AND semi_mode = 'expand' FROM stock_items
		WHERE merchant_id=$1 AND NOT archived AND for_item IS NULL AND for_hq_item IS NULL ORDER BY class, name, id`, s.MerchantID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (StockPick, error) {
		var x StockPick
		return x, r.Scan(&x.ID, &x.Name, &x.Unit, &x.Class, &x.NoPiece)
	})
}
