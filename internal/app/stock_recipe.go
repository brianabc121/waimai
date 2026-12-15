package app

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/stock"
)

// How an item is taken from stock (docs/INVENTORY_DESIGN.md §6): not at
// all, by the piece (the item is a stock item of its own, the old "限量"),
// or by its recipe, with the specs, what the template choices add or
// change, and semi-finished items taken from their parts.

const recipeLinesMax = 40

// stockModel is what a store's items take from stock, read once.
type stockModel struct {
	branchID   int64
	merchantID int64
	settings   InventorySettings
	// modes: menu item → how it is taken
	modes map[int64]itemStockMode
	// rows: menu item → its recipe (only while inventory is on)
	rows map[int64][]stock.RecipeLine
	// opts: template choice → what it does to the recipe
	opts map[int64][]stock.OptLine
	// own: menu item → template choice → the item's own rows for it, in
	// place of the template's (maybe none: the choice takes nothing there)
	own   map[int64]map[int64][]stock.OptLine
	semis map[int64]stock.Semi
}

type itemStockMode struct {
	mode  string
	stock int64
}

// loadStockModel reads how the items are taken from stock; items nil is all
// of the store's.
func loadStockModel(ctx context.Context, q Querier, branchID int64, items []int64) (*stockModel, error) {
	m := &stockModel{branchID: branchID, modes: map[int64]itemStockMode{}, rows: map[int64][]stock.RecipeLine{},
		opts: map[int64][]stock.OptLine{}, own: map[int64]map[int64][]stock.OptLine{}}
	var err error
	if m.settings, err = inventorySettings(ctx, q, branchID); err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT m.item_id, m.mode, COALESCE(m.stock_item_id, 0) FROM menu_item_stock m
		JOIN menu_items i ON i.id = m.item_id WHERE i.branch_id=$1 AND ($2::bigint[] IS NULL OR m.item_id = ANY($2))`, branchID, items)
	if err != nil {
		return nil, err
	}
	// recipe: the items taken by their recipe; taken: every item taken from
	// stock, whose choices take what they add (by the piece too, B06-13)
	var recipe, taken []int64
	for rows.Next() {
		var id int64
		var x itemStockMode
		if err := rows.Scan(&id, &x.mode, &x.stock); err != nil {
			rows.Close()
			return nil, err
		}
		if x.mode == "recipe" && !m.settings.Enabled {
			continue // a recipe is only taken while the store manages inventory (Q2)
		}
		m.modes[id] = x
		taken = append(taken, id)
		if x.mode == "recipe" {
			recipe = append(recipe, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// what a choice takes is, like a recipe, only taken while the store
	// manages inventory
	if len(taken) == 0 || !m.settings.Enabled {
		return m, nil
	}
	rows, err = q.Query(ctx, `SELECT item_id, stock_item_id, COALESCE(spec_id, 0), qty, channel FROM recipe_lines
		WHERE item_id = ANY($1) ORDER BY sort, id`, recipe)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var r stock.RecipeLine
		if err := rows.Scan(&id, &r.Stock, &r.Spec, &r.Qty, &r.Only); err != nil {
			rows.Close()
			return nil, err
		}
		m.rows[id] = append(m.rows[id], r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = q.Query(ctx, `SELECT o.template_item_id, o.stock_item_id, o.mode = 'add', o.qty, o.pct, o.channel
		FROM option_stock_lines o JOIN option_template_items x ON x.id = o.template_item_id
		JOIN option_templates t ON t.id = x.template_id WHERE t.branch_id=$1 AND o.item_id IS NULL`, branchID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var o stock.OptLine
		if err := rows.Scan(&o.Choice, &o.Stock, &o.Add, &o.Qty, &o.Pct, &o.Only); err != nil {
			rows.Close()
			return nil, err
		}
		m.opts[o.Choice] = append(m.opts[o.Choice], o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// the items' own rows for a choice (§6.2 个别商品单独改)
	rows, err = q.Query(ctx, `SELECT c.item_id, c.template_item_id, o.stock_item_id, o.mode = 'add', o.qty, o.pct, o.channel
		FROM item_choice_stock c LEFT JOIN option_stock_lines o ON o.item_id = c.item_id AND o.template_item_id = c.template_item_id
		WHERE c.item_id = ANY($1) ORDER BY o.id`, taken)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var item, choice int64
		var st *int64
		var add *bool
		var qty *int64
		var pct *int
		var only *string
		if err := rows.Scan(&item, &choice, &st, &add, &qty, &pct, &only); err != nil {
			rows.Close()
			return nil, err
		}
		if m.own[item] == nil {
			m.own[item] = map[int64][]stock.OptLine{}
		}
		lines := m.own[item][choice]
		if st != nil {
			lines = append(lines, stock.OptLine{Choice: choice, Stock: *st, Add: *add, Qty: *qty, Pct: *pct, Only: *only})
		}
		m.own[item][choice] = lines
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if m.merchantID, err = merchantOfBranch(ctx, q, branchID); err != nil {
		return nil, err
	}
	m.semis, err = loadSemis(ctx, q, m.merchantID, true)
	return m, err
}

// need is what one portion of an item takes, chosen being the template
// choices picked (priced options and free tags alike) with their portions.
func (m *stockModel) need(itemID int64, chosen map[int64]int, takeout bool) map[int64]int64 {
	x, ok := m.modes[itemID]
	if !ok {
		return nil
	}
	if x.mode == "count" {
		// one of it, and what the choices picked add (加 rows; a 调整 % row
		// changes a recipe's row, and by the piece there is none): the same
		// rows avail reads to say a choice has run out (review 5b80f72 B06-13)
		adds := map[int64]int64{}
		for c, n := range chosen {
			if n <= 0 {
				continue
			}
			for id, q := range addsFor(m.choiceLines(itemID, c), takeout) {
				adds[id] += q * int64(n)
			}
		}
		need := stock.Expand(adds, m.semis)
		need[x.stock] += stock.Milli
		return need
	}
	var opts []stock.OptLine
	for c := range chosen {
		opts = append(opts, m.choiceLines(itemID, c)...)
	}
	return stock.Need(m.rows[itemID], opts, chosen, takeout, m.semis)
}

// choiceLines is what a template choice does to an item's recipe: the
// item's own rows when it has them, else the template's.
func (m *stockModel) choiceLines(itemID, choice int64) []stock.OptLine {
	if own, ok := m.own[itemID][choice]; ok {
		return own
	}
	return m.opts[choice]
}

// takeout: what a recipe's "外卖、自取才扣" rows are for.
func takeout(service string) bool {
	return service == "delivery" || service == "pickup"
}

// ---- the item form's 用料 tab ----

// RecipeRow is one row of an item's recipe: per portion, for one spec (a
// choice of a 选规格 template) or for every spec (nil).
type RecipeRow struct {
	StockItemID int64  `json:"stock_item_id"`
	SpecID      *int64 `json:"spec_id"`
	Qty         int64  `json:"qty"`
	YieldPct    *int   `json:"yield_pct"`
	Only        string `json:"only"`
	Name        string `json:"name,omitempty"`
	Unit        string `json:"unit,omitempty"`
}

// RecipeChoice is a template choice the item offers, with what it does to
// the recipe: written on the template (§6.2), or the item's own (Own; Base
// is then the template's, to go back to).
type RecipeChoice struct {
	ID       int64            `json:"id"`
	Name     string           `json:"name"`
	Group    string           `json:"group"`
	Spec     bool             `json:"spec"`
	Lines    []OptionStockRow `json:"lines"`
	Own      bool             `json:"own"`
	Base     []OptionStockRow `json:"base"`
	Cost     *int64           `json:"cost,omitempty"`
	Left     *int64           `json:"left,omitempty"`
	Template int64            `json:"template_id"`
}

// ItemStock is the 用料 tab of an item.
type ItemStock struct {
	Enabled bool `json:"enabled"`
	// HQ: a head office good's, what the head office handed down (none,
	// count, recipe): the store sets only how many it has (§7.7)
	HQ          string         `json:"hq,omitempty"`
	Mode        string         `json:"mode"` // "", count, recipe
	StockItemID *int64         `json:"stock_item_id"`
	Qty         int64          `json:"qty"` // by the piece: the book
	RefillTo    *int64         `json:"refill_to"`
	Stop        bool           `json:"stop"`
	Lines       []RecipeRow    `json:"lines"`
	Choices     []RecipeChoice `json:"choices"`
	// Cost of one portion for every spec ("" = no spec), nil without the
	// permission; Left how many can be made (nil: nothing stops it).
	Cost    map[string]int64 `json:"cost,omitempty"`
	Left    map[string]int64 `json:"left,omitempty"`
	NoPrice []string         `json:"no_price"`
	// Items are the stock items a row can take (the merchant's, not those
	// of other items sold by the piece).
	Items []StockPick `json:"items"`
	// Counts are what a store good can be sold by the piece out of (§27.19):
	// its own (Own, made when first wanted) or one the store has already
	Counts    []CountPick `json:"counts"`
	ItemName  string      `json:"item_name"`
	ItemPrice int64       `json:"item_price"`
}

// CountPick is a stock item a good can be sold by the piece out of, with
// this store's book of it (thousandths) and whether it stops selling.
type CountPick struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Unit  string `json:"unit"`
	Class string `json:"class"`
	Qty   int64  `json:"qty"`
	Stop  bool   `json:"stop"`
	Own   bool   `json:"own,omitempty"`
}

// pieceSources: the item's own stock item (stopped or not) and the
// merchant's others that stand for no item and have a book (not a
// semi-finished item made as it is used); 成品 first.
func pieceSources(ctx context.Context, q Querier, branchID, itemID int64) ([]CountPick, error) {
	rows, err := q.Query(ctx, `SELECT s.id, s.name, s.unit, s.class, COALESCE(l.qty, 0), COALESCE(l.stop, s.stop_default), s.for_item IS NOT NULL
		FROM stock_items s JOIN branches b ON b.merchant_id = s.merchant_id
		LEFT JOIN stock_levels l ON l.stock_item_id = s.id AND l.branch_id = b.id
		WHERE b.id=$1 AND s.for_hq_item IS NULL AND (s.for_item=$2
			OR s.for_item IS NULL AND NOT s.archived AND NOT (s.class = 'semi' AND s.semi_mode = 'expand'))
		ORDER BY s.for_item IS NULL, s.class <> 'product', s.name, s.id`, branchID, itemID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (CountPick, error) {
		var x CountPick
		return x, r.Scan(&x.ID, &x.Name, &x.Unit, &x.Class, &x.Qty, &x.Stop, &x.Own)
	})
}

// ItemStockInput writes the 用料 tab. By the piece: StockItemID names the
// stock item (0 the item's own, made named as the item; or one of Counts),
// Qty sets the book to so many base units (nil leaves it), RefillTo is
// 每天补到 N 份.
type ItemStockInput struct {
	Mode        string      `json:"mode"`
	StockItemID int64       `json:"stock_item_id"`
	Qty         *int64      `json:"qty"`
	RefillTo    *int64      `json:"refill_to"`
	Lines       []RecipeRow `json:"lines"`
	// Choices: what the template choices do for this item alone (nil
	// leaves them); Own false goes back to the template's.
	Choices []ItemChoiceInput `json:"choices"`
}

// ItemChoiceInput is an item's own 用料 for a template choice (§6.2: 个别
// 商品单独改, as an item's own price of a choice).
type ItemChoiceInput struct {
	ID    int64            `json:"id"`
	Own   bool             `json:"own"`
	Lines []OptionStockRow `json:"lines"`
}

func (a *App) ItemStockTab(ctx context.Context, u *User, branchID, itemID int64) (*ItemStock, error) {
	out := &ItemStock{Lines: []RecipeRow{}, Choices: []RecipeChoice{}, NoPrice: []string{}}
	var archived bool
	var hq bool
	err := a.DB.QueryRow(ctx, `SELECT name, price, archived, hq_item_id IS NOT NULL, hq_stock FROM menu_items WHERE id=$1 AND branch_id=$2`,
		itemID, branchID).Scan(&out.ItemName, &out.ItemPrice, &archived, &hq, &out.HQ)
	if isNoRows(err) || archived {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if hq && out.HQ == "" {
		out.HQ = "none"
	} else if !hq {
		out.HQ = ""
	}
	set, err := inventorySettings(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out.Enabled = set.Enabled
	if out.Items, err = StockPicks(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	out.Counts = []CountPick{}
	if out.HQ == "" {
		if out.Counts, err = pieceSources(ctx, a.DB, branchID, itemID); err != nil {
			return nil, err
		}
	}
	var sid *int64
	err = a.DB.QueryRow(ctx, `SELECT mode, stock_item_id FROM menu_item_stock WHERE item_id=$1`, itemID).Scan(&out.Mode, &sid)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	out.StockItemID = sid
	if sid != nil {
		var stop *bool
		var def bool
		if err := a.DB.QueryRow(ctx, `SELECT COALESCE(l.qty, 0), l.refill_to, l.stop, s.stop_default FROM stock_items s
			LEFT JOIN stock_levels l ON l.stock_item_id = s.id AND l.branch_id=$2 WHERE s.id=$1`, *sid, branchID).
			Scan(&out.Qty, &out.RefillTo, &stop, &def); err != nil {
			return nil, err
		}
		out.Stop = def
		if stop != nil {
			out.Stop = *stop
		}
	}
	rows, err := a.DB.Query(ctx, `SELECT r.stock_item_id, r.spec_id, r.qty, r.yield_pct, r.channel, s.name, s.unit
		FROM recipe_lines r JOIN stock_items s ON s.id = r.stock_item_id WHERE r.item_id=$1 ORDER BY r.sort, r.id`, itemID)
	if err != nil {
		return nil, err
	}
	out.Lines, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (RecipeRow, error) {
		var x RecipeRow
		return x, r.Scan(&x.StockItemID, &x.SpecID, &x.Qty, &x.YieldPct, &x.Only, &x.Name, &x.Unit)
	})
	if err != nil {
		return nil, err
	}
	if out.Choices, err = itemChoices(ctx, a.DB, itemID); err != nil {
		return nil, err
	}
	if out.Mode != "recipe" || !set.Enabled {
		return out, nil
	}
	// what one portion costs and how many can be made, per spec
	m, err := loadStockModel(ctx, a.DB, branchID, []int64{itemID})
	if err != nil {
		return nil, err
	}
	levels, err := readLevels(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	costs := canCost(u, branchID)
	names := map[int64]string{}
	for _, l := range out.Lines {
		names[l.StockItemID] = l.Name
	}
	price := func(need map[int64]int64) (int64, bool) {
		var sum int64
		priced := true
		for id, q := range need {
			l := levels[id]
			if l.LastQty == 0 && l.Qty <= 0 {
				priced = false
				if n := names[id]; n != "" && !slices.Contains(out.NoPrice, n) {
					out.NoPrice = append(out.NoPrice, n)
				}
			}
			sum += l.Level.Worth(q)
		}
		return sum, priced
	}
	out.Cost, out.Left = map[string]int64{}, map[string]int64{}
	specs := []int64{0}
	for _, c := range out.Choices {
		if c.Spec {
			specs = append(specs, c.ID)
		}
	}
	for _, sp := range specs {
		chosen := map[int64]int{}
		if sp != 0 {
			chosen[sp] = 1
		}
		key := ""
		if sp != 0 {
			key = jsonID(sp)
		}
		need := m.need(itemID, chosen, false)
		if costs {
			c, _ := price(need)
			out.Cost[key] = c
		}
		if left, ok := leftOf(need, levels); ok {
			out.Left[key] = left
		}
	}
	for i := range out.Choices {
		c := &out.Choices[i]
		if c.Spec {
			continue
		}
		need := stock.Expand(addsOf(m.choiceLines(itemID, c.ID)), m.semis)
		if len(need) == 0 {
			continue
		}
		if costs {
			v, _ := price(need)
			c.Cost = &v
		}
		if left, ok := leftOf(need, levels); ok {
			c.Left = &left
		}
	}
	if !costs {
		out.Cost = nil
	}
	return out, nil
}

func jsonID(id int64) string {
	b, _ := json.Marshal(id)
	return string(b)
}

func addsOf(opts []stock.OptLine) map[int64]int64 {
	out := map[int64]int64{}
	for _, o := range opts {
		if o.Add {
			out[o.Stock] += o.Qty
		}
	}
	return out
}

// itemChoices are the template choices an item offers (priced options and
// free tags), the specs first.
func itemChoices(ctx context.Context, q Querier, itemID int64) ([]RecipeChoice, error) {
	rows, err := q.Query(ctx, `SELECT x.id, x.name, t.title, t.purpose = 'spec', t.id
		FROM menu_item_option_templates l JOIN option_templates t ON t.id = l.template_id
		JOIN option_template_items x ON x.template_id = t.id
		WHERE l.item_id=$1 AND x.active AND t.purpose IN ('spec', 'addon', 'flavor')
		ORDER BY t.purpose <> 'spec', l.sort, x.sort, x.id`, itemID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (RecipeChoice, error) {
		c := RecipeChoice{Lines: []OptionStockRow{}, Base: []OptionStockRow{}}
		return c, r.Scan(&c.ID, &c.Name, &c.Group, &c.Spec, &c.Template)
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	ids := make([]int64, len(out))
	for i, c := range out {
		ids[i] = c.ID
	}
	base, err := optionStockRows(ctx, q, ids, 0)
	if err != nil {
		return nil, err
	}
	own, err := optionStockRows(ctx, q, ids, itemID)
	if err != nil {
		return nil, err
	}
	rows, err = q.Query(ctx, `SELECT template_item_id FROM item_choice_stock WHERE item_id=$1`, itemID)
	if err != nil {
		return nil, err
	}
	mine, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	for i := range out {
		c := &out[i]
		if l, ok := base[c.ID]; ok {
			c.Base = l
		}
		c.Lines = c.Base
		if slices.Contains(mine, c.ID) {
			c.Own = true
			c.Lines = []OptionStockRow{}
			if l, ok := own[c.ID]; ok {
				c.Lines = l
			}
		}
	}
	return out, nil
}

// levelInfo is a book with its 卖完就停 and what transfers on the way hold
// of it (待扣减, not there to sell or make with).
type levelInfo struct {
	stock.Level
	Held int64
	Stop bool
	Name string
}

// Avail is what is there to sell or make with: the book less what is held.
func (l levelInfo) Avail() int64 { return l.Qty - l.Held }

// readLevels are the store's books of every stock item of the merchant.
func readLevels(ctx context.Context, q Querier, branchID int64) (map[int64]levelInfo, error) {
	rows, err := q.Query(ctx, `SELECT s.id, s.name, COALESCE(l.qty, 0), COALESCE(l.amount, 0), COALESCE(l.last_amt, 0),
		COALESCE(l.last_qty, 0), COALESCE(l.stop, s.stop_default), COALESCE(l.held, 0)
		FROM stock_items s JOIN branches b ON b.merchant_id = s.merchant_id
		LEFT JOIN stock_levels l ON l.stock_item_id = s.id AND l.branch_id = b.id WHERE b.id=$1`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]levelInfo{}
	for rows.Next() {
		var id int64
		var l levelInfo
		if err := rows.Scan(&id, &l.Name, &l.Qty, &l.Amount, &l.LastAmt, &l.LastQty, &l.Stop, &l.Held); err != nil {
			return nil, err
		}
		out[id] = l
	}
	return out, rows.Err()
}

// leftOf is how many portions of need the books can make, counting only
// what stops selling when it runs out (§8); false when nothing does.
func leftOf(need map[int64]int64, levels map[int64]levelInfo) (int64, bool) {
	left, found := int64(0), false
	for id, q := range need {
		l, ok := levels[id]
		if !ok || !l.Stop || q <= 0 {
			continue
		}
		n := stock.Left(l.Avail(), q)
		if !found || n < left {
			left = n
		}
		found = true
	}
	return left, found
}

// SaveItemStock writes the 用料 tab.
func (a *App) SaveItemStock(ctx context.Context, branchID, itemID int64, in ItemStockInput, actor Actor) error {
	if in.Mode != "" && in.Mode != "count" && in.Mode != "recipe" {
		return ErrValidation("mode is count, recipe or nothing")
	}
	if (in.Qty != nil && (*in.Qty < 0 || *in.Qty > 1_000_000)) || (in.RefillTo != nil && (*in.RefillTo < 0 || *in.RefillTo > 1_000_000)) {
		return ErrValidation("a number of pieces from 0")
	}
	if len(in.Lines) > recipeLinesMax {
		return ErrValidation("at most 40 recipe rows")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var name, kind string
		var archived bool
		err := tx.QueryRow(ctx, `SELECT name, kind, archived FROM menu_items WHERE id=$1 AND branch_id=$2 FOR UPDATE`, itemID, branchID).
			Scan(&name, &kind, &archived)
		if isNoRows(err) || archived {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		// a head office good: its 用料 is the head office's (§7.7)
		if h, err := storeHQStock(ctx, tx, branchID, itemID); err != nil {
			return err
		} else if h != nil {
			if err := saveHQItemStock(ctx, tx, branchID, itemID, in, h, actor); err != nil {
				return err
			}
			return branchChanged(ctx, tx, branchID)
		}
		switch {
		case in.Mode == "" || kind == ItemGoods:
		case kind == ItemService && in.Mode == "recipe":
			// a service's consumables (耗材), taken when it is paid
		default:
			return ErrValidation("only goods, and the consumables of a service, are taken from stock")
		}
		mid, err := merchantOfBranch(ctx, tx, branchID)
		if err != nil {
			return err
		}
		var was *int64 // the stock item it was taken from by the piece
		if err := tx.QueryRow(ctx, `SELECT (SELECT stock_item_id FROM menu_item_stock WHERE item_id=$1 AND mode='count')`, itemID).
			Scan(&was); err != nil {
			return err
		}
		switch in.Mode {
		case "":
			if _, err := tx.Exec(ctx, `DELETE FROM menu_item_stock WHERE item_id=$1`, itemID); err != nil {
				return err
			}
		case "count":
			sid, err := itemCount(ctx, tx, branchID, mid, itemID, name, in.StockItemID, actor)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE stock_levels SET refill_to=$3, updated_at=now() WHERE branch_id=$1 AND stock_item_id=$2`,
				branchID, sid, scaleMilli(in.RefillTo)); err != nil {
				return err
			}
			if in.Qty != nil {
				if err := setStockQty(ctx, tx, branchID, sid, *in.Qty*stock.Milli, "item:"+jsonID(itemID), actor); err != nil {
					return err
				}
			}
		case "recipe":
			if _, err := tx.Exec(ctx, `INSERT INTO menu_item_stock (item_id, mode, updated_by) VALUES ($1, 'recipe', $2)
				ON CONFLICT (item_id) DO UPDATE SET mode='recipe', stock_item_id=NULL, updated_by=$2, updated_at=now()`,
				itemID, nullID(actor.ID)); err != nil {
				return err
			}
		}
		if was != nil {
			if err := dropRefill(ctx, tx, branchID, *was); err != nil {
				return err
			}
		}
		if err := dropOwnStock(ctx, tx, itemID); err != nil {
			return err
		}
		if err := saveRecipe(ctx, tx, mid, itemID, in.Lines); err != nil {
			return err
		}
		if err := saveItemChoices(ctx, tx, mid, itemID, in.Choices); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
}

// saveItemChoices writes the item's own 用料 of the choices it offers.
func saveItemChoices(ctx context.Context, tx pgx.Tx, merchantID, itemID int64, in []ItemChoiceInput) error {
	if len(in) > 100 {
		return ErrValidation("at most 100 choices")
	}
	seen := map[int64]bool{}
	for _, c := range in {
		if seen[c.ID] {
			return ErrValidation("a choice is written once")
		}
		seen[c.ID] = true
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM option_template_items x
			JOIN option_templates t ON t.id = x.template_id AND t.purpose IN ('spec', 'addon', 'flavor')
			JOIN menu_item_option_templates l ON l.template_id = t.id AND l.item_id = $2 WHERE x.id=$1)`,
			c.ID, itemID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrValidation("a choice must be one the item offers")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM item_choice_stock WHERE item_id=$1 AND template_item_id=$2`, itemID, c.ID); err != nil {
			return err
		}
		if !c.Own {
			c.Lines = nil
		} else if _, err := tx.Exec(ctx, `INSERT INTO item_choice_stock (item_id, template_item_id) VALUES ($1, $2)`,
			itemID, c.ID); err != nil {
			return err
		}
		if err := saveChoiceStock(ctx, tx, merchantID, c.ID, itemID, c.Lines); err != nil {
			return err
		}
	}
	return nil
}

// itemCount makes an item taken by the piece: sid names its stock item, 0
// the item's own (made once, renamed with it). The store's book of it is
// made too.
func itemCount(ctx context.Context, tx pgx.Tx, branchID, merchantID, itemID int64, name string, sid int64, actor Actor) (int64, error) {
	if sid != 0 {
		// one the store has already, a received 椰子水 (§6.1, 27.19): not
		// the own one of another item or of a head office good, nor a
		// semi-finished item made as it is used (it has no book)
		var forItem *int64
		var hq, archived, expand bool
		err := tx.QueryRow(ctx, `SELECT for_item, for_hq_item IS NOT NULL, archived, class = 'semi' AND semi_mode = 'expand'
			FROM stock_items WHERE id=$1 AND merchant_id=$2`, sid, merchantID).Scan(&forItem, &hq, &archived, &expand)
		if isNoRows(err) {
			return 0, ErrValidation("no such stock item")
		} else if err != nil {
			return 0, err
		}
		switch {
		case forItem != nil && *forItem == itemID:
			sid = 0 // its own, made again if it was stopped
		case forItem != nil || hq:
			return 0, Err(http.StatusConflict, "STOCK_ITEM_OWN", "that stock item stands for another item")
		case archived:
			return 0, ErrValidation("no such stock item")
		case expand:
			return 0, errSemiExpand
		}
	}
	if sid == 0 {
		err := tx.QueryRow(ctx, `SELECT id FROM stock_items WHERE for_item=$1`, itemID).Scan(&sid)
		if isNoRows(err) {
			err = tx.QueryRow(ctx, `INSERT INTO stock_items (merchant_id, class, name, unit, stop_default, for_item, created_by)
				VALUES ($1, 'product', $2, 'pc', true, $3, $4) RETURNING id`, merchantID, clipRunes(name, stockNameMax), itemID,
				nullID(actor.ID)).Scan(&sid)
		}
		if err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, `UPDATE stock_items SET archived=false WHERE id=$1`, sid); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO menu_item_stock (item_id, mode, stock_item_id, updated_by) VALUES ($1, 'count', $2, $3)
		ON CONFLICT (item_id) DO UPDATE SET mode='count', stock_item_id=$2, updated_by=$3, updated_at=now()`,
		itemID, sid, nullID(actor.ID)); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM recipe_lines WHERE item_id=$1`, itemID); err != nil {
		return 0, err
	}
	_, err := tx.Exec(ctx, `INSERT INTO stock_levels (branch_id, stock_item_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, branchID, sid)
	return sid, err
}

var errSemiExpand = Err(http.StatusConflict, "STOCK_SEMI_EXPAND", "a semi-finished item made as it is used has no book to sell from")

var errLimitRecipe = Err(http.StatusConflict, "STOCK_LIMIT_RECIPE", "the item is taken from stock by its recipe: how many are left is what its parts make")

// setItemLimit is the quick 限量 of the menu list and the Excel import: so
// many left by the piece, or (nil) not limited any more.
func setItemLimit(ctx context.Context, tx pgx.Tx, branchID, itemID int64, n *int64, actor Actor) error {
	if h, err := storeHQStock(ctx, tx, branchID, itemID); err != nil {
		return err
	} else if h != nil {
		return hqLimit(ctx, tx, branchID, itemID, n, h, actor)
	}
	if n == nil {
		var was int64
		err := tx.QueryRow(ctx, `DELETE FROM menu_item_stock WHERE item_id=$1 AND mode='count' RETURNING stock_item_id`, itemID).Scan(&was)
		if isNoRows(err) {
			return nil
		} else if err != nil {
			return err
		}
		if err := dropRefill(ctx, tx, branchID, was); err != nil {
			return err
		}
		return dropOwnStock(ctx, tx, itemID)
	}
	var name, kind string
	if err := tx.QueryRow(ctx, `SELECT name, kind FROM menu_items WHERE id=$1 AND branch_id=$2`, itemID, branchID).Scan(&name, &kind); err != nil {
		return wrap("limit: the item", err)
	}
	if kind != ItemGoods {
		return ErrValidation("only goods are limited")
	}
	mid, err := merchantOfBranch(ctx, tx, branchID)
	if err != nil {
		return err
	}
	// an item taken by its recipe keeps the recipe: so many left of it is
	// what its parts make, and going over to the piece is done in 用料,
	// where it is seen that the recipe goes (review 5b80f72 B06-8)
	var sid int64
	var mode string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(stock_item_id, 0), mode FROM menu_item_stock WHERE item_id=$1`, itemID).Scan(&sid, &mode); err != nil && !isNoRows(err) {
		return err
	}
	if mode == "recipe" {
		return errLimitRecipe
	}
	if mode != "count" {
		sid = 0
	}
	if sid, err = itemCount(ctx, tx, branchID, mid, itemID, name, sid, actor); err != nil {
		return err
	}
	return setStockQty(ctx, tx, branchID, sid, *n*stock.Milli, "item:"+jsonID(itemID), actor)
}

// dropRefill takes 每天补到 N 份 off a stock item no item of the store is
// taken from by the piece any more: it was that item's, and nothing else
// could ever take it off (codex review 08d6ec0 M04).
func dropRefill(ctx context.Context, tx pgx.Tx, branchID, stockItemID int64) error {
	_, err := tx.Exec(ctx, `UPDATE stock_levels l SET refill_to=NULL, updated_at=now()
		WHERE l.branch_id=$1 AND l.stock_item_id=$2 AND l.refill_to IS NOT NULL AND NOT EXISTS (`+refillUserSQL+`)`, branchID, stockItemID)
	return err
}

// dropOwnStock stops (停用) the stock item made for an item sold by the
// piece once nothing takes it and nothing is left of it (§27.19): the item
// went over to its recipe, to nothing, or to a stock item the store has
// already, and its own one stands empty in the overview as a second 椰子水
// nobody sells. Not while any book of it holds something, nor while an
// order that took from it is still open (rejecting or cancelling it gives
// back to it). Taking it by the piece again makes it again (itemCount).
func dropOwnStock(ctx context.Context, tx pgx.Tx, itemID int64) error {
	_, err := tx.Exec(ctx, `UPDATE stock_items s SET archived=true, updated_at=now() WHERE s.for_item=$1 AND NOT s.archived
		AND NOT EXISTS (SELECT 1 FROM menu_item_stock m WHERE m.stock_item_id = s.id)
		AND NOT EXISTS (SELECT 1 FROM recipe_lines r WHERE r.stock_item_id = s.id)
		AND NOT EXISTS (SELECT 1 FROM option_stock_lines o WHERE o.stock_item_id = s.id)
		AND NOT EXISTS (SELECT 1 FROM stock_levels l WHERE l.stock_item_id = s.id AND (l.qty <> 0 OR l.amount <> 0 OR l.held <> 0))
		AND NOT EXISTS (SELECT 1 FROM stock_moves v JOIN orders o ON o.id = v.order_id
			WHERE v.stock_item_id = s.id AND v.kind = 'sale' AND o.acceptance_status NOT IN ('rejected', 'cancelled')
			AND o.completed_at IS NULL AND o.closed_at IS NULL)`, itemID)
	return err
}

// refillUserSQL is an item of the store of the level l still taken from
// its stock item by the piece.
const refillUserSQL = `SELECT 1 FROM menu_item_stock ms JOIN menu_items i ON i.id = ms.item_id
	WHERE ms.stock_item_id = l.stock_item_id AND ms.mode = 'count' AND i.branch_id = l.branch_id AND NOT i.archived`

func scaleMilli(n *int64) *int64 {
	if n == nil {
		return nil
	}
	v := *n * stock.Milli
	return &v
}

// saveRecipe replaces an item's recipe rows; a spec must be a choice of a
// 选规格 template the item uses.
func saveRecipe(ctx context.Context, tx pgx.Tx, merchantID, itemID int64, lines []RecipeRow) error {
	if _, err := tx.Exec(ctx, `DELETE FROM recipe_lines WHERE item_id=$1`, itemID); err != nil {
		return err
	}
	seen := map[[2]int64]bool{}
	for i, r := range lines {
		if r.Qty < 0 || r.Qty > 1_000_000_000 {
			return ErrValidation("a recipe row needs how much of it")
		}
		if r.Only != "" && r.Only != "takeout" && r.Only != "dine_in" {
			return ErrValidation("only is takeout, dine_in or nothing")
		}
		if r.YieldPct != nil && (*r.YieldPct < 1 || *r.YieldPct > 100) {
			return ErrValidation("the yield is 1 to 100%")
		}
		var spec int64
		if r.SpecID != nil {
			spec = *r.SpecID
		}
		k := [2]int64{r.StockItemID, spec}
		if seen[k] {
			return ErrValidation("a stock item is in the recipe once for each spec")
		}
		seen[k] = true
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_items WHERE id=$1 AND merchant_id=$2 AND NOT archived)`,
			r.StockItemID, merchantID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrValidation("a recipe row must be a stock item of the merchant")
		}
		if r.SpecID != nil {
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM option_template_items x
				JOIN option_templates t ON t.id = x.template_id AND t.purpose = 'spec'
				JOIN menu_item_option_templates l ON l.template_id = t.id AND l.item_id = $2 WHERE x.id=$1)`,
				*r.SpecID, itemID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return ErrValidation("a spec must be one the item offers")
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO recipe_lines (item_id, spec_id, stock_item_id, qty, yield_pct, channel, sort)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`, itemID, r.SpecID, r.StockItemID, r.Qty, r.YieldPct, r.Only, i); err != nil {
			return err
		}
	}
	return nil
}

// ---- what a template's choice does (§6.2) ----

// OptionStockRow is what a template choice adds (加珍珠 +40 g) or changes
// (少糖 −50%).
type OptionStockRow struct {
	StockItemID int64  `json:"stock_item_id"`
	Mode        string `json:"mode"` // add, adjust
	Qty         int64  `json:"qty"`
	Pct         int    `json:"pct"`
	Only        string `json:"only"`
	Name        string `json:"name,omitempty"`
	Unit        string `json:"unit,omitempty"`
}

// optionStockRows are the stock rows of the choices: the template's (item
// 0) or an item's own.
func optionStockRows(ctx context.Context, q Querier, choices []int64, itemID int64) (map[int64][]OptionStockRow, error) {
	rows, err := q.Query(ctx, `SELECT o.template_item_id, o.stock_item_id, o.mode, o.qty, o.pct, o.channel, s.name, s.unit
		FROM option_stock_lines o JOIN stock_items s ON s.id = o.stock_item_id
		WHERE o.template_item_id = ANY($1) AND COALESCE(o.item_id, 0) = $2 ORDER BY o.id`, choices, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]OptionStockRow{}
	for rows.Next() {
		var id int64
		var r OptionStockRow
		if err := rows.Scan(&id, &r.StockItemID, &r.Mode, &r.Qty, &r.Pct, &r.Only, &r.Name, &r.Unit); err != nil {
			return nil, err
		}
		out[id] = append(out[id], r)
	}
	return out, rows.Err()
}

// TemplateStockChoice is a choice of a template with its stock rows.
type TemplateStockChoice struct {
	ID    int64            `json:"id"`
	Name  string           `json:"name"`
	Lines []OptionStockRow `json:"lines"`
}

// StockPick is a stock item to choose in a recipe or a choice's 用料.
type StockPick struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Unit  string `json:"unit"`
	Class string `json:"class"`
	// NoPiece: a recipe can take it, a good sold by the piece cannot (a
	// semi-finished item made as it is used has no book); the head office's
	NoPiece bool `json:"no_piece,omitempty"`
}

// StockPicks are the merchant's stock items a recipe can take: not the
// ones that stand for an item sold by the piece.
func StockPicks(ctx context.Context, q Querier, branchID int64) ([]StockPick, error) {
	rows, err := q.Query(ctx, `SELECT s.id, s.name, s.unit, s.class FROM stock_items s JOIN branches b ON b.merchant_id = s.merchant_id
		WHERE b.id=$1 AND NOT s.archived AND s.for_item IS NULL AND s.for_hq_item IS NULL ORDER BY s.class, s.name, s.id`, branchID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (StockPick, error) {
		var x StockPick
		return x, r.Scan(&x.ID, &x.Name, &x.Unit, &x.Class)
	})
}

// TemplateStock is the 用料 of a template's choices.
func (a *App) TemplateStock(ctx context.Context, branchID, templateID int64) ([]TemplateStockChoice, error) {
	rows, err := a.DB.Query(ctx, `SELECT x.id, x.name FROM option_template_items x JOIN option_templates t ON t.id = x.template_id
		WHERE t.id=$1 AND t.branch_id=$2 ORDER BY x.sort, x.id`, templateID, branchID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (TemplateStockChoice, error) {
		c := TemplateStockChoice{Lines: []OptionStockRow{}}
		return c, r.Scan(&c.ID, &c.Name)
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	ids := make([]int64, len(out))
	for i, c := range out {
		ids[i] = c.ID
	}
	lines, err := optionStockRows(ctx, a.DB, ids, 0)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if l, ok := lines[out[i].ID]; ok {
			out[i].Lines = l
		}
	}
	return out, nil
}

// SaveTemplateStock replaces the stock rows of a template's choices.
func (a *App) SaveTemplateStock(ctx context.Context, branchID, templateID int64, in []TemplateStockChoice) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var purpose string
		err := tx.QueryRow(ctx, `SELECT purpose FROM option_templates WHERE id=$1 AND branch_id=$2`, templateID, branchID).Scan(&purpose)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if purpose != "addon" && purpose != "flavor" && purpose != "spec" {
			return ErrValidation("notes take nothing from stock")
		}
		var hq bool
		if err := tx.QueryRow(ctx, `SELECT hq_template_id IS NOT NULL FROM option_templates WHERE id=$1`, templateID).Scan(&hq); err != nil {
			return err
		}
		if hq {
			return errHQTemplate
		}
		mid, err := merchantOfBranch(ctx, tx, branchID)
		if err != nil {
			return err
		}
		for _, c := range in {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM option_template_items WHERE id=$1 AND template_id=$2)`,
				c.ID, templateID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return ErrValidation("a choice of another template")
			}
			if err := saveChoiceStock(ctx, tx, mid, c.ID, 0, c.Lines); err != nil {
				return err
			}
		}
		return branchChanged(ctx, tx, branchID)
	})
}

// saveChoiceStock replaces the stock rows of a choice: the template's (item
// 0) or an item's own.
func saveChoiceStock(ctx context.Context, tx pgx.Tx, merchantID, choice, itemID int64, lines []OptionStockRow) error {
	if len(lines) > 10 {
		return ErrValidation("at most 10 stock rows for a choice")
	}
	if _, err := tx.Exec(ctx, `DELETE FROM option_stock_lines WHERE template_item_id=$1 AND COALESCE(item_id, 0)=$2`, choice, itemID); err != nil {
		return err
	}
	for _, l := range lines {
		l.Mode = strings.TrimSpace(l.Mode)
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
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_items WHERE id=$1 AND merchant_id=$2 AND NOT archived)`,
			l.StockItemID, merchantID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrValidation("no such stock item")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO option_stock_lines (template_item_id, item_id, stock_item_id, mode, qty, pct, channel)
			VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (template_item_id, (COALESCE(item_id, 0)), stock_item_id)
			DO UPDATE SET mode=$4, qty=$5, pct=$6, channel=$7`,
			choice, nullID(itemID), l.StockItemID, l.Mode, l.Qty, l.Pct, l.Only); err != nil {
			return err
		}
	}
	return nil
}

// renameItemStock keeps the stock item made for an item (by the piece)
// named as the item.
func renameItemStock(ctx context.Context, tx pgx.Tx, itemID int64, name string) error {
	_, err := tx.Exec(ctx, `UPDATE stock_items SET name=$2, updated_at=now() WHERE for_item=$1 AND name <> $2`, itemID, clipRunes(name, stockNameMax))
	return err
}

var errStockShort = func(items []int64, why []string) error {
	return ErrD(http.StatusConflict, "ITEM_UNAVAILABLE", "some items just sold out", map[string]any{"item_ids": items, "short": why})
}
