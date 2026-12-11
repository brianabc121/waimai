package app

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/stock"
)

// Inventory (docs/INVENTORY_DESIGN.md). This file is a store's settings,
// the merchant's stock items with their units, categories and the parts of
// a semi-finished item, and the store's places; stock_recipe.go is how an
// item is taken from stock, stock_sell.go what an order takes and gives
// back, stock_avail.go what can still be made, stock_docs.go receipts and
// the book's moves, stock_check.go the KC rules.

// Permissions (§16, Q19).
const (
	PermInventoryDaily    = "inventory.daily"
	PermInventoryManage   = "inventory.manage"
	PermInventoryCost     = "inventory.cost"
	PermInventoryPurchase = "inventory.purchase"
)

// Stock item classes (§5.1).
var stockClasses = []string{"raw", "pack", "semi", "product", "supply"}

// stockUnits are the base units with names in every language (kc.u.*);
// anything else is the merchant's own word.
var stockUnits = []string{"g", "kg", "ml", "l", "pc"}

const (
	stockNameMax  = 60
	stockUnitMax  = 12
	stockUnitsMax = 6
	stockPartsMax = 20
	stockQtyMax   = 1_000_000_000
)

// InventorySettings are a store's (§5.4, §8).
type InventorySettings struct {
	Enabled   bool       `json:"enabled"`
	EnabledAt *time.Time `json:"enabled_at,omitempty"`
	// LeftHint: customers see "仅剩 N 份" from this many down; 0 never.
	LeftHint int `json:"left_hint"`
	// TakeoutExtras is what every delivery or pickup order takes besides
	// its items (a bag, a set of cutlery), once per order.
	TakeoutExtras []StockPart `json:"takeout_extras"`
	// a count's line differs too much from 写下那一刻的账面 at this amount
	// or share (§10); nil keeps what is set, 0 is off
	CountAmount *int64 `json:"count_amount"`
	CountPct    *int   `json:"count_pct"`
	// a waste worth more than this waits for a manager (§11); nil keeps
	// what is set, 0 is off
	WasteApprove *int64 `json:"waste_approve"`
	// a price above the last by this many percent is marked and told
	// (§9.3); nil keeps what is set, 0 never
	PriceAlert *int `json:"price_alert"`
}

const takeoutExtrasMax = 10

func inventorySettings(ctx context.Context, q Querier, branchID int64) (InventorySettings, error) {
	amt, pct, waste, up := int64(50000), 10, int64(50000), 10
	s := InventorySettings{LeftHint: 5, TakeoutExtras: []StockPart{}, CountAmount: &amt, CountPct: &pct, WasteApprove: &waste, PriceAlert: &up}
	var extras []byte
	err := q.QueryRow(ctx, `SELECT enabled, enabled_at, left_hint, takeout_extras, count_amount, count_pct, waste_approve,
		price_alert FROM inventory_settings WHERE branch_id=$1`, branchID).Scan(&s.Enabled, &s.EnabledAt, &s.LeftHint, &extras, s.CountAmount,
		s.CountPct, s.WasteApprove, s.PriceAlert)
	if isNoRows(err) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	_ = json.Unmarshal(extras, &s.TakeoutExtras)
	return s, stockPartNames(ctx, q, s.TakeoutExtras)
}

// stockPartNames names the stock items of parts, in place.
func stockPartNames(ctx context.Context, q Querier, parts []StockPart) error {
	if len(parts) == 0 {
		return nil
	}
	ids := make([]int64, len(parts))
	for i, p := range parts {
		ids[i] = p.StockItemID
	}
	names := map[int64][2]string{}
	if err := rowsEach(ctx, q, `SELECT id, name, unit FROM stock_items WHERE id = ANY($1)`, []any{ids}, func(r pgx.Rows) error {
		var id int64
		var n [2]string
		if err := r.Scan(&id, &n[0], &n[1]); err != nil {
			return err
		}
		names[id] = n
		return nil
	}); err != nil {
		return err
	}
	for i := range parts {
		n := names[parts[i].StockItemID]
		parts[i].Name, parts[i].Unit = n[0], n[1]
	}
	return nil
}

func (a *App) InventorySettings(ctx context.Context, branchID int64) (InventorySettings, error) {
	return inventorySettings(ctx, a.DB, branchID)
}

// SaveInventorySettings turns inventory on or off and sets the hint. Turned
// on the first time, the merchant gets the starter categories and stock
// items of its kind of store (§19), in the store's language.
func (a *App) SaveInventorySettings(ctx context.Context, branchID int64, in InventorySettings, actor Actor) (InventorySettings, error) {
	if in.LeftHint < 0 || in.LeftHint > 99 {
		return InventorySettings{}, ErrValidation("left_hint is 0 to 99")
	}
	if in.CountAmount != nil && (*in.CountAmount < 0 || *in.CountAmount > 1e9) || in.CountPct != nil && (*in.CountPct < 0 || *in.CountPct > 100) {
		return InventorySettings{}, ErrValidation("the line of a count is an amount from 0 and a share of 0 to 100%")
	}
	if in.WasteApprove != nil && (*in.WasteApprove < 0 || *in.WasteApprove > 1e9) {
		return InventorySettings{}, ErrValidation("the line of a waste is an amount from 0")
	}
	if in.PriceAlert != nil && (*in.PriceAlert < 0 || *in.PriceAlert > 100) {
		return InventorySettings{}, ErrValidation("the price mark is 0 to 100%")
	}
	if len(in.TakeoutExtras) > takeoutExtrasMax {
		return InventorySettings{}, ErrValidation("at most 10 things for each takeout order")
	}
	extras := []map[string]int64{}
	seen := map[int64]bool{}
	for _, x := range in.TakeoutExtras {
		if x.Qty <= 0 || x.Qty > stockQtyMax || seen[x.StockItemID] {
			return InventorySettings{}, ErrValidation("each thing a takeout order takes once, more than nothing")
		}
		seen[x.StockItemID] = true
		extras = append(extras, map[string]int64{"stock_item_id": x.StockItemID, "qty": x.Qty})
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if len(extras) > 0 {
			ids := make([]int64, 0, len(extras))
			for id := range seen {
				ids = append(ids, id)
			}
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM stock_items s JOIN branches b ON b.merchant_id = s.merchant_id
				WHERE b.id=$1 AND s.id = ANY($2) AND NOT s.archived`, branchID, ids).Scan(&n); err != nil {
				return err
			}
			if n != len(ids) {
				return ErrNotFound
			}
		}
		ex, _ := json.Marshal(extras)
		if _, err := tx.Exec(ctx, `INSERT INTO inventory_settings (branch_id, enabled, enabled_at, left_hint, takeout_extras, updated_by,
				count_amount, count_pct, waste_approve, price_alert)
			VALUES ($1, $2, CASE WHEN $2 THEN now() END, $3, $5, $4, COALESCE($6, 50000), COALESCE($7, 10), COALESCE($8, 50000), COALESCE($9, 10))
			ON CONFLICT (branch_id) DO UPDATE SET enabled=$2,
				enabled_at = CASE WHEN $2 AND NOT inventory_settings.enabled THEN now() ELSE inventory_settings.enabled_at END,
				left_hint=$3, takeout_extras=$5, updated_by=$4, updated_at=now(),
				count_amount=COALESCE($6, inventory_settings.count_amount), count_pct=COALESCE($7, inventory_settings.count_pct),
				waste_approve=COALESCE($8, inventory_settings.waste_approve), price_alert=COALESCE($9, inventory_settings.price_alert)`,
			branchID, in.Enabled, in.LeftHint, nullID(actor.ID), ex, in.CountAmount, in.CountPct, in.WasteApprove, in.PriceAlert); err != nil {
			return err
		}
		if in.Enabled {
			if err := a.stockStarter(ctx, tx, branchID, actor); err != nil {
				return err
			}
		}
		return branchChanged(ctx, tx, branchID)
	})
	if err != nil {
		return InventorySettings{}, err
	}
	return inventorySettings(ctx, a.DB, branchID)
}

func merchantOfBranch(ctx context.Context, q Querier, branchID int64) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, branchID).Scan(&id)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return id, err
}

// ---- categories and places ----

type StockCategory struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Sort  int    `json:"sort"`
	Count int    `json:"count"`
}

func stockCategories(ctx context.Context, q Querier, merchantID int64) ([]StockCategory, error) {
	rows, err := q.Query(ctx, `SELECT c.id, c.name, c.sort,
		(SELECT count(*) FROM stock_items s WHERE s.category_id = c.id AND NOT s.archived)
		FROM stock_categories c WHERE c.merchant_id=$1 AND NOT c.archived ORDER BY c.sort, c.id`, merchantID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (StockCategory, error) {
		var c StockCategory
		return c, r.Scan(&c.ID, &c.Name, &c.Sort, &c.Count)
	})
}

// SaveStockCategory adds (id 0) or renames a category; archive drops it
// (its items keep no category).
func (a *App) SaveStockCategory(ctx context.Context, branchID, id int64, name string, archive bool) (int64, error) {
	name = strings.TrimSpace(name)
	if !archive && (name == "" || utf8.RuneCountInString(name) > 40) {
		return 0, ErrValidation("a category needs a name of up to 40 characters")
	}
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return 0, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		switch {
		case id == 0:
			return tx.QueryRow(ctx, `INSERT INTO stock_categories (merchant_id, name, sort)
				VALUES ($1, $2, (SELECT COALESCE(max(sort), 0) + 1 FROM stock_categories WHERE merchant_id=$1)) RETURNING id`,
				mid, name).Scan(&id)
		case archive:
			tag, err := tx.Exec(ctx, `UPDATE stock_categories SET archived=true WHERE id=$1 AND merchant_id=$2`, id, mid)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return ErrNotFound
			}
			_, err = tx.Exec(ctx, `UPDATE stock_items SET category_id=NULL WHERE category_id=$1`, id)
			return err
		default:
			tag, err := tx.Exec(ctx, `UPDATE stock_categories SET name=$3 WHERE id=$1 AND merchant_id=$2 AND NOT archived`, id, mid, name)
			if err == nil && tag.RowsAffected() == 0 {
				return ErrNotFound
			}
			return err
		}
	})
	return id, err
}

type StockPlace struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Sort int    `json:"sort"`
}

func stockPlaces(ctx context.Context, q Querier, branchID int64) ([]StockPlace, error) {
	rows, err := q.Query(ctx, `SELECT id, name, sort FROM stock_places WHERE branch_id=$1 AND NOT archived ORDER BY sort, id`, branchID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (StockPlace, error) {
		var p StockPlace
		return p, r.Scan(&p.ID, &p.Name, &p.Sort)
	})
}

// SaveStockPlace adds (id 0), renames or drops a place of the store.
func (a *App) SaveStockPlace(ctx context.Context, branchID, id int64, name string, archive bool) (int64, error) {
	name = strings.TrimSpace(name)
	if !archive && (name == "" || utf8.RuneCountInString(name) > 30) {
		return 0, ErrValidation("a place needs a name of up to 30 characters")
	}
	var err error
	switch {
	case id == 0:
		err = a.DB.QueryRow(ctx, `INSERT INTO stock_places (branch_id, name, sort)
			VALUES ($1, $2, (SELECT COALESCE(max(sort), 0) + 1 FROM stock_places WHERE branch_id=$1)) RETURNING id`,
			branchID, name).Scan(&id)
	case archive:
		err = a.DB.QueryRow(ctx, `UPDATE stock_places SET archived=true WHERE id=$1 AND branch_id=$2 RETURNING id`, id, branchID).Scan(&id)
	default:
		err = a.DB.QueryRow(ctx, `UPDATE stock_places SET name=$3 WHERE id=$1 AND branch_id=$2 AND NOT archived RETURNING id`,
			id, branchID, name).Scan(&id)
	}
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return id, err
}

// ---- stock items ----

// StockUnit is a packing unit: Factor thousandths of the base unit.
type StockUnit struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Factor     int64  `json:"factor"`
	BuyDefault bool   `json:"buy_default"`
	// Barcode is the unit's own code (箱码): scanning it is one of the unit.
	Barcode string `json:"barcode"`
}

// StockPart is one part of a semi-finished item's batch.
type StockPart struct {
	StockItemID int64  `json:"stock_item_id"`
	Name        string `json:"name,omitempty"`
	Unit        string `json:"unit,omitempty"`
	Qty         int64  `json:"qty"`
}

// StockItem is a stock item of the merchant, with the store's book of it
// when read for a store.
type StockItem struct {
	ID          int64  `json:"id"`
	Class       string `json:"class"`
	Name        string `json:"name"`
	CategoryID  *int64 `json:"category_id"`
	Unit        string `json:"unit"`
	SemiMode    string `json:"semi_mode"`
	BatchQty    int64  `json:"batch_qty"`
	StopDefault bool   `json:"stop_default"`
	// kept by its expiry (管保质期, §13): how many days it keeps (nil: the
	// date is written), told so many days before
	Expiry    bool        `json:"expiry"`
	ShelfDays *int        `json:"shelf_days"`
	NearDays  int         `json:"near_days"`
	ForItem   *int64      `json:"for_item,omitempty"`
	Note      string      `json:"note"`
	Archived  bool        `json:"archived,omitempty"`
	Units     []StockUnit `json:"units"`
	Parts     []StockPart `json:"parts"`
	// Barcodes are the codes of one base unit (a product may have several).
	Barcodes []string    `json:"barcodes"`
	Level    *StockLevel `json:"level,omitempty"`
	// Used is how many of the store's items take it (by recipe or by the piece).
	Used int `json:"used"`
}

// StockLevel is one store's book of a stock item. Amounts are nil for
// whoever cannot see costs (inventory.cost).
type StockLevel struct {
	Qty    int64  `json:"qty"`
	Amount *int64 `json:"amount"`
	// LastPrice is the last purchase price of one base unit, in
	// thousandths of a cent (₱0.095 / ml is 9500).
	LastPrice *int64 `json:"last_price"`
	// AvgPrice is the average cost of one base unit, the same way.
	AvgPrice  *int64  `json:"avg_price"`
	Stop      bool    `json:"stop"`
	StopSet   bool    `json:"stop_set"`
	Unused    bool    `json:"unused"`
	AlertQty  *int64  `json:"alert_qty"`
	AlertDays *int    `json:"alert_days"`
	ParQty    *int64  `json:"par_qty"`
	ParDays   *int    `json:"par_days"`
	Places    []int64 `json:"places"`
	RefillTo  *int64  `json:"refill_to"`
	// DailyUse is the average use a day over the last 28 days, in
	// thousandths (worked out each day by stock_daily); with AlertDays it
	// says how many days the book lasts.
	DailyUse *int64 `json:"daily_use"`
	// Status: ok, low (below the alert), out (0), negative; made for a
	// prepared item made as it is sold (its ingredients are taken), which
	// keeps no book of its own while it has none
	Status string `json:"status"`
	// Pending is what orders took that the kitchen has not finished.
	Pending int64 `json:"pending"`
}

// unitPrice is the price of one base unit in thousandths of a cent.
func unitPrice(amt, qty int64) int64 {
	return stock.MulDiv(amt, stock.Milli*1000, qty)
}

func levelStatus(l *StockLevel) string {
	switch {
	case l.Qty < 0:
		return "negative"
	case l.Qty == 0:
		return "out"
	case l.AlertQty != nil && l.Qty < *l.AlertQty:
		return "low"
	case l.AlertDays != nil && l.DailyUse != nil && *l.DailyUse > 0 && l.Qty < int64(*l.AlertDays)**l.DailyUse:
		return "low"
	}
	return "ok"
}

// StockItemInput writes a stock item; the store's settings go with it for
// the store it is written in.
type StockItemInput struct {
	Class       string `json:"class"`
	Name        string `json:"name"`
	CategoryID  *int64 `json:"category_id"`
	Unit        string `json:"unit"`
	SemiMode    string `json:"semi_mode"`
	BatchQty    int64  `json:"batch_qty"`
	StopDefault bool   `json:"stop_default"`
	// 管保质期 (§13); nil: off for a new one, as it was for one written before
	Expiry    *bool       `json:"expiry"`
	ShelfDays *int        `json:"shelf_days"`
	NearDays  *int        `json:"near_days"`
	Note      string      `json:"note"`
	Units     []StockUnit `json:"units"`
	Parts     []StockPart `json:"parts"`
	Barcodes  []string    `json:"barcodes"`
	// this store's
	Stop      *bool   `json:"stop"`
	AlertQty  *int64  `json:"alert_qty"`
	AlertDays *int    `json:"alert_days"`
	ParQty    *int64  `json:"par_qty"`
	ParDays   *int    `json:"par_days"`
	Places    []int64 `json:"places"`
	Unused    bool    `json:"unused"`
}

func (in *StockItemInput) clean() error {
	in.Name = strings.TrimSpace(in.Name)
	in.Unit = strings.TrimSpace(in.Unit)
	in.Note = strings.TrimSpace(in.Note)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > stockNameMax {
		return ErrValidation("a stock item needs a name of up to 60 characters")
	}
	if !slices.Contains(stockClasses, in.Class) {
		return ErrValidation("class is raw, pack, semi, product or supply")
	}
	if in.Unit == "" || utf8.RuneCountInString(in.Unit) > stockUnitMax {
		return ErrValidation("a base unit of up to 12 characters")
	}
	if utf8.RuneCountInString(in.Note) > 200 {
		return ErrValidation("the note is up to 200 characters")
	}
	if in.SemiMode == "" {
		in.SemiMode = "expand"
	}
	if in.SemiMode != "expand" && in.SemiMode != "stock" {
		return ErrValidation("semi_mode is expand or stock")
	}
	if len(in.Units) > stockUnitsMax {
		return ErrValidation("at most 6 packing units")
	}
	seen := map[string]bool{}
	for i := range in.Units {
		u := &in.Units[i]
		u.Name = strings.TrimSpace(u.Name)
		if u.Name == "" || utf8.RuneCountInString(u.Name) > stockUnitMax || u.Factor <= 0 || seen[u.Name] || u.Name == in.Unit {
			return ErrValidation("every packing unit needs its own name and how many base units it is")
		}
		seen[u.Name] = true
	}
	if in.Class != "semi" {
		in.Parts, in.BatchQty, in.SemiMode = nil, 0, "expand"
	} else if len(in.Parts) > 0 && in.BatchQty <= 0 {
		return ErrValidation("say how much one batch makes")
	}
	if len(in.Parts) > stockPartsMax {
		return ErrValidation("at most 20 parts")
	}
	for _, p := range in.Parts {
		if p.Qty <= 0 {
			return ErrValidation("every part needs how much of it")
		}
	}
	if in.ShelfDays != nil && (*in.ShelfDays < 0 || *in.ShelfDays > 3650) {
		return ErrValidation("it keeps 0 to 3650 days")
	}
	if in.NearDays != nil && (*in.NearDays < 0 || *in.NearDays > 60) {
		return ErrValidation("told 0 to 60 days before it expires")
	}
	if (in.AlertQty != nil && *in.AlertQty < 0) || (in.ParQty != nil && *in.ParQty < 0) ||
		(in.AlertDays != nil && (*in.AlertDays < 1 || *in.AlertDays > 60)) || (in.ParDays != nil && (*in.ParDays < 1 || *in.ParDays > 90)) {
		return ErrValidation("the alert and par levels are a quantity or a number of days")
	}
	return nil
}

// SaveStockItem creates (id 0) or changes a stock item of the merchant and
// its settings in this store. The base unit cannot change while a recipe
// uses it or the book has moves (§6.2).
func (a *App) SaveStockItem(ctx context.Context, branchID, id int64, in StockItemInput, actor Actor) (int64, error) {
	if err := in.clean(); err != nil {
		return 0, err
	}
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return 0, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if in.CategoryID != nil {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_categories WHERE id=$1 AND merchant_id=$2 AND NOT archived)`,
				*in.CategoryID, mid).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return ErrValidation("no such category")
			}
		}
		if id == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO stock_items (merchant_id, class, name, category_id, unit, semi_mode, batch_qty,
				stop_default, note, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`,
				mid, in.Class, in.Name, in.CategoryID, in.Unit, in.SemiMode, in.BatchQty, in.StopDefault, in.Note,
				nullID(actor.ID)).Scan(&id); err != nil {
				return err
			}
			if err := saveStockExpiry(ctx, tx, id, in); err != nil {
				return err
			}
		} else {
			var unit string
			err := tx.QueryRow(ctx, `SELECT unit FROM stock_items WHERE id=$1 AND merchant_id=$2 FOR UPDATE`, id, mid).Scan(&unit)
			if isNoRows(err) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			if unit != in.Unit {
				var used bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_moves WHERE stock_item_id=$1)
					OR EXISTS (SELECT 1 FROM recipe_lines WHERE stock_item_id=$1)
					OR EXISTS (SELECT 1 FROM option_stock_lines WHERE stock_item_id=$1)
					OR EXISTS (SELECT 1 FROM stock_semi_parts WHERE part_id=$1 OR semi_id=$1)`, id).Scan(&used); err != nil {
					return err
				}
				if used {
					return Err(http.StatusConflict, "STOCK_UNIT_USED", "the base unit cannot change once it is used")
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE stock_items SET class=$2, name=$3, category_id=$4, unit=$5, semi_mode=$6, batch_qty=$7,
				stop_default=$8, note=$9, updated_at=now() WHERE id=$1`, id, in.Class, in.Name, in.CategoryID, in.Unit, in.SemiMode,
				in.BatchQty, in.StopDefault, in.Note); err != nil {
				return err
			}
			if err := saveStockExpiry(ctx, tx, id, in); err != nil {
				return err
			}
		}
		units, err := saveStockUnits(ctx, tx, id, in.Units)
		if err != nil {
			return err
		}
		if err := saveStockBarcodes(ctx, tx, mid, id, in.Barcodes, in.Units, units); err != nil {
			return err
		}
		if err := saveStockParts(ctx, tx, mid, id, in.Parts); err != nil {
			return err
		}
		if err := saveStockLevelSettings(ctx, tx, branchID, id, in); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	return id, err
}

// saveStockExpiry writes 管保质期 (§13): turned on, every store's book is
// held in a batch of no date to start with; turned off, the batches go.
// Left out (nil), it stays as it was.
func saveStockExpiry(ctx context.Context, tx pgx.Tx, id int64, in StockItemInput) error {
	if in.Expiry == nil {
		return nil
	}
	var was bool
	if err := tx.QueryRow(ctx, `SELECT expiry FROM stock_items WHERE id=$1`, id).Scan(&was); err != nil {
		return err
	}
	near := 3
	if in.NearDays != nil {
		near = *in.NearDays
	}
	shelf := in.ShelfDays
	if !*in.Expiry {
		shelf = nil
	}
	if _, err := tx.Exec(ctx, `UPDATE stock_items SET expiry=$2, shelf_days=$3, near_days=$4 WHERE id=$1`, id, *in.Expiry, shelf, near); err != nil {
		return err
	}
	switch {
	case *in.Expiry && !was:
		return startBatches(ctx, tx, id)
	case !*in.Expiry && was:
		return stopBatches(ctx, tx, id)
	}
	return nil
}

// saveStockUnits writes the packing units; it returns their ids, in order.
func saveStockUnits(ctx context.Context, tx pgx.Tx, id int64, units []StockUnit) ([]int64, error) {
	keep := []int64{}
	for i, u := range units {
		uid := u.ID
		if uid != 0 {
			tag, err := tx.Exec(ctx, `UPDATE stock_units SET name=$3, factor=$4, buy_default=$5, sort=$6 WHERE id=$1 AND stock_item_id=$2`,
				uid, id, u.Name, u.Factor, u.BuyDefault, i)
			if err != nil {
				return nil, err
			}
			if tag.RowsAffected() == 0 {
				uid = 0
			}
		}
		if uid == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO stock_units (stock_item_id, name, factor, buy_default, sort)
				VALUES ($1,$2,$3,$4,$5) RETURNING id`, id, u.Name, u.Factor, u.BuyDefault, i).Scan(&uid); err != nil {
				return nil, err
			}
		}
		keep = append(keep, uid)
	}
	// a unit a receipt was written in stays as its name on the line
	if _, err := tx.Exec(ctx, `UPDATE stock_doc_lines SET unit_id=NULL WHERE unit_id IN
		(SELECT id FROM stock_units WHERE stock_item_id=$1 AND NOT (id = ANY($2)))`, id, keep); err != nil {
		return nil, err
	}
	_, err := tx.Exec(ctx, `DELETE FROM stock_units WHERE stock_item_id=$1 AND NOT (id = ANY($2))`, id, keep)
	return keep, err
}

var barcodeRe = regexp.MustCompile(`^[0-9A-Za-z.-]{4,32}$`)

// saveStockBarcodes replaces the codes of a stock item: base being those of
// one base unit, and each packing unit's own (unitIDs the units' ids in
// order). A code another stock item of the merchant has is refused.
func saveStockBarcodes(ctx context.Context, tx pgx.Tx, merchantID, id int64, base []string, units []StockUnit, unitIDs []int64) error {
	type code struct {
		code string
		unit *int64
	}
	var codes []code
	seen := map[string]bool{}
	add := func(c string, unit *int64) error {
		c = strings.TrimSpace(c)
		if c == "" {
			return nil
		}
		if !barcodeRe.MatchString(c) {
			return ErrValidation("a barcode is 4 to 32 letters and digits")
		}
		if seen[c] {
			return ErrValidation("a barcode is written once")
		}
		seen[c] = true
		codes = append(codes, code{c, unit})
		return nil
	}
	for _, c := range base {
		if err := add(c, nil); err != nil {
			return err
		}
	}
	for i, u := range units {
		uid := unitIDs[i]
		if err := add(u.Barcode, &uid); err != nil {
			return err
		}
	}
	if len(codes) > 20 {
		return ErrValidation("at most 20 barcodes")
	}
	if _, err := tx.Exec(ctx, `DELETE FROM stock_barcodes WHERE stock_item_id=$1`, id); err != nil {
		return err
	}
	for _, c := range codes {
		var other string
		err := tx.QueryRow(ctx, `SELECT s.name FROM stock_barcodes b JOIN stock_items s ON s.id = b.stock_item_id
			WHERE b.merchant_id=$1 AND b.code=$2`, merchantID, c.code).Scan(&other)
		if err == nil {
			return ErrD(http.StatusConflict, "BARCODE_TAKEN", "another stock item has this barcode",
				map[string]any{"code": c.code, "name": other})
		} else if !isNoRows(err) {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO stock_barcodes (merchant_id, code, stock_item_id, unit_id) VALUES ($1,$2,$3,$4)`,
			merchantID, c.code, id, c.unit); err != nil {
			return err
		}
	}
	return nil
}

// BarcodeHit is what a scanned code names: a stock item, maybe in a unit.
type BarcodeHit struct {
	StockItemID int64  `json:"stock_item_id"`
	Name        string `json:"name"`
	Unit        string `json:"unit"`
	UnitID      *int64 `json:"unit_id"`
	UnitName    string `json:"unit_name"`
	// Factor is how many thousandths of the base unit one scan is.
	Factor int64 `json:"factor"`
}

// StockBarcode looks a scanned code up among the merchant's stock items.
func (a *App) StockBarcode(ctx context.Context, branchID int64, code string) (*BarcodeHit, error) {
	code = strings.TrimSpace(code)
	if !barcodeRe.MatchString(code) {
		return nil, ErrNotFound
	}
	var h BarcodeHit
	err := a.DB.QueryRow(ctx, `SELECT s.id, s.name, s.unit, b.unit_id, COALESCE(u.name, ''), COALESCE(u.factor, 1000)
		FROM stock_barcodes b JOIN stock_items s ON s.id = b.stock_item_id JOIN branches br ON br.merchant_id = b.merchant_id
		LEFT JOIN stock_units u ON u.id = b.unit_id WHERE br.id=$1 AND b.code=$2 AND NOT s.archived`, branchID, code).
		Scan(&h.StockItemID, &h.Name, &h.Unit, &h.UnitID, &h.UnitName, &h.Factor)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return &h, err
}

func saveStockParts(ctx context.Context, tx pgx.Tx, merchantID, id int64, parts []StockPart) error {
	if _, err := tx.Exec(ctx, `DELETE FROM stock_semi_parts WHERE semi_id=$1`, id); err != nil {
		return err
	}
	for i, p := range parts {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_items WHERE id=$1 AND merchant_id=$2 AND id <> $3)`,
			p.StockItemID, merchantID, id).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrValidation("a part must be another stock item of the merchant")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO stock_semi_parts (semi_id, part_id, qty, sort) VALUES ($1,$2,$3,$4)
			ON CONFLICT (semi_id, part_id) DO UPDATE SET qty = stock_semi_parts.qty + EXCLUDED.qty`, id, p.StockItemID, p.Qty, i); err != nil {
			return err
		}
	}
	if len(parts) == 0 {
		return nil
	}
	semis, err := loadSemis(ctx, tx, merchantID, false)
	if err != nil {
		return err
	}
	if stock.Loops(id, semis) {
		return Err(http.StatusUnprocessableEntity, "STOCK_SEMI_LOOP", "a semi-finished item cannot be made of itself, and goes two levels deep at most")
	}
	return nil
}

// loadSemis are the merchant's semi-finished items with their parts; only
// those taken from their parts when sold, unless all.
func loadSemis(ctx context.Context, q Querier, merchantID int64, expandOnly bool) (map[int64]stock.Semi, error) {
	rows, err := q.Query(ctx, `SELECT s.id, s.batch_qty, p.part_id, p.qty FROM stock_items s JOIN stock_semi_parts p ON p.semi_id = s.id
		WHERE s.merchant_id=$1 AND s.class='semi' AND (s.semi_mode='expand' OR NOT $2) ORDER BY s.id, p.sort`, merchantID, expandOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]stock.Semi{}
	for rows.Next() {
		var id, batch, part, qty int64
		if err := rows.Scan(&id, &batch, &part, &qty); err != nil {
			return nil, err
		}
		s := out[id]
		s.Batch = batch
		s.Parts = append(s.Parts, stock.Part{Stock: part, Qty: qty})
		out[id] = s
	}
	return out, rows.Err()
}

func saveStockLevelSettings(ctx context.Context, tx pgx.Tx, branchID, id int64, in StockItemInput) error {
	places := []int64{}
	for _, p := range in.Places {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_places WHERE id=$1 AND branch_id=$2 AND NOT archived)`,
			p, branchID).Scan(&ok); err != nil {
			return err
		}
		if ok && !slices.Contains(places, p) {
			places = append(places, p)
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO stock_levels (branch_id, stock_item_id, stop, alert_qty, alert_days, par_qty, par_days, places, unused)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (branch_id, stock_item_id) DO UPDATE SET stop=$3, alert_qty=$4, alert_days=$5, par_qty=$6, par_days=$7,
			places=$8, unused=$9, updated_at=now()`,
		branchID, id, in.Stop, in.AlertQty, in.AlertDays, in.ParQty, in.ParDays, places, in.Unused)
	return err
}

// ArchiveStockItem drops a stock item the store's items no longer take.
func (a *App) ArchiveStockItem(ctx context.Context, branchID, id int64) error {
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var used bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM recipe_lines r JOIN menu_items i ON i.id = r.item_id
				WHERE r.stock_item_id=$1 AND NOT i.archived)
			OR EXISTS (SELECT 1 FROM menu_item_stock m JOIN menu_items i ON i.id = m.item_id WHERE m.stock_item_id=$1 AND NOT i.archived)
			OR EXISTS (SELECT 1 FROM option_stock_lines WHERE stock_item_id=$1)
			OR EXISTS (SELECT 1 FROM stock_semi_parts WHERE part_id=$1)`, id).Scan(&used); err != nil {
			return err
		}
		if used {
			return Err(http.StatusConflict, "STOCK_ITEM_USED", "items or recipes still take it")
		}
		tag, err := tx.Exec(ctx, `UPDATE stock_items SET archived=true, updated_at=now() WHERE id=$1 AND merchant_id=$2`, id, mid)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
}

// stockItems are the merchant's stock items, with this store's book of
// each (costs only for who may see them).
func stockItems(ctx context.Context, q Querier, branchID int64, ids []int64, costs bool) ([]StockItem, error) {
	mid, err := merchantOfBranch(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT s.id, s.class, s.name, s.category_id, s.unit, s.semi_mode, s.batch_qty, s.stop_default,
		s.expiry, s.shelf_days, s.near_days, s.for_item, s.note, s.archived,
		COALESCE(l.qty, 0), COALESCE(l.amount, 0), COALESCE(l.last_amt, 0), COALESCE(l.last_qty, 0),
		l.stop, COALESCE(l.unused, false), l.alert_qty, l.alert_days, l.par_qty, l.par_days, COALESCE(l.places, '{}'), l.refill_to, l.daily_use,
		(SELECT count(*) FROM menu_items i WHERE i.branch_id=$1 AND NOT i.archived AND (
			EXISTS (SELECT 1 FROM recipe_lines r WHERE r.item_id = i.id AND r.stock_item_id = s.id)
			OR EXISTS (SELECT 1 FROM menu_item_stock m WHERE m.item_id = i.id AND m.stock_item_id = s.id)))
		FROM stock_items s LEFT JOIN stock_levels l ON l.stock_item_id = s.id AND l.branch_id=$1
		WHERE s.merchant_id=$2 AND (NOT s.archived OR $3::bigint[] IS NOT NULL) AND ($3::bigint[] IS NULL OR s.id = ANY($3))
		ORDER BY s.name, s.id`, branchID, mid, ids)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (StockItem, error) {
		var s StockItem
		var l StockLevel
		var amt, lastAmt, lastQty int64
		var stop *bool
		if err := r.Scan(&s.ID, &s.Class, &s.Name, &s.CategoryID, &s.Unit, &s.SemiMode, &s.BatchQty, &s.StopDefault,
			&s.Expiry, &s.ShelfDays, &s.NearDays, &s.ForItem, &s.Note, &s.Archived, &l.Qty, &amt, &lastAmt, &lastQty, &stop, &l.Unused, &l.AlertQty, &l.AlertDays,
			&l.ParQty, &l.ParDays, &l.Places, &l.RefillTo, &l.DailyUse, &s.Used); err != nil {
			return s, err
		}
		l.Stop, l.StopSet = s.StopDefault, stop != nil
		if stop != nil {
			l.Stop = *stop
		}
		if costs {
			l.Amount = &amt
			if lastQty > 0 {
				p := unitPrice(lastAmt, lastQty)
				l.LastPrice = &p
			}
			if l.Qty > 0 {
				p := unitPrice(amt, l.Qty)
				l.AvgPrice = &p
			}
		}
		l.Status = levelStatus(&l)
		if s.Class == "semi" && s.SemiMode == "expand" && l.Qty == 0 {
			l.Status = "made"
		}
		s.Level = &l
		s.Units, s.Parts, s.Barcodes = []StockUnit{}, []StockPart{}, []string{}
		return s, nil
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	byID := map[int64]*StockItem{}
	all := make([]int64, len(out))
	for i := range out {
		byID[out[i].ID] = &out[i]
		all[i] = out[i].ID
	}
	urows, err := q.Query(ctx, `SELECT id, stock_item_id, name, factor, buy_default FROM stock_units
		WHERE stock_item_id = ANY($1) ORDER BY sort, id`, all)
	if err != nil {
		return nil, err
	}
	for urows.Next() {
		var u StockUnit
		var sid int64
		if err := urows.Scan(&u.ID, &sid, &u.Name, &u.Factor, &u.BuyDefault); err != nil {
			urows.Close()
			return nil, err
		}
		byID[sid].Units = append(byID[sid].Units, u)
	}
	urows.Close()
	// the codes: of a unit on the unit, of the base unit on the item
	if err := rowsEach(ctx, q, `SELECT stock_item_id, unit_id, code FROM stock_barcodes WHERE stock_item_id = ANY($1) ORDER BY id`,
		[]any{all}, func(r pgx.Rows) error {
			var sid int64
			var unit *int64
			var code string
			if err := r.Scan(&sid, &unit, &code); err != nil {
				return err
			}
			it := byID[sid]
			if unit == nil {
				it.Barcodes = append(it.Barcodes, code)
				return nil
			}
			for i := range it.Units {
				if it.Units[i].ID == *unit {
					it.Units[i].Barcode = code
				}
			}
			return nil
		}); err != nil {
		return nil, err
	}
	prows, err := q.Query(ctx, `SELECT p.semi_id, p.part_id, s.name, s.unit, p.qty FROM stock_semi_parts p
		JOIN stock_items s ON s.id = p.part_id WHERE p.semi_id = ANY($1) ORDER BY p.sort`, all)
	if err != nil {
		return nil, err
	}
	defer prows.Close()
	for prows.Next() {
		var p StockPart
		var sid int64
		if err := prows.Scan(&sid, &p.StockItemID, &p.Name, &p.Unit, &p.Qty); err != nil {
			return nil, err
		}
		byID[sid].Parts = append(byID[sid].Parts, p)
	}
	if err := prows.Err(); err != nil {
		return nil, err
	}
	// what orders took that the kitchen has not finished (§7.2, §10)
	pend, err := stockPending(ctx, q, branchID, all)
	if err != nil {
		return nil, err
	}
	for id, n := range pend {
		byID[id].Level.Pending = n
	}
	return out, nil
}

// stockPending is what open orders took that is not made yet: still in
// the cupboard though the book has it out.
func stockPending(ctx context.Context, q Querier, branchID int64, ids []int64) (map[int64]int64, error) {
	rows, err := q.Query(ctx, `SELECT m.stock_item_id, -sum(m.qty) FROM stock_moves m JOIN order_items oi ON oi.id = m.order_item_id
		WHERE m.branch_id=$1 AND m.stock_item_id = ANY($2) AND m.kind IN ('sale', 'sale_back')
			AND oi.prep_status IN ('pending', 'preparing') AND m.created_at > now() - interval '1 day'
		GROUP BY m.stock_item_id`, branchID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int64{}
	for rows.Next() {
		var id, n int64
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		if n > 0 {
			out[id] = n
		}
	}
	return out, rows.Err()
}

// StockItemOne is one stock item for its form.
func (a *App) StockItemOne(ctx context.Context, u *User, branchID, id int64) (*StockItem, error) {
	out, err := stockItems(ctx, a.DB, branchID, []int64{id}, canCost(u, branchID))
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return &out[0], nil
}

// The workbench shows quantities only (§15): no costs there, whoever signs in.
func canCost(u *User, branchID int64) bool {
	return u == nil || u.Entry != EntryWork && u.Can(branchID, PermInventoryCost)
}

// StockDaily reports whether the person may do the store's 库存日常 on the
// workbench: take goods in and look at the quantities (§15).
func (u *User) StockDaily(branchID int64) bool {
	for _, r := range u.Roles {
		if r.BranchID == branchID {
			return r.StockDaily
		}
	}
	return false
}

// ---- the starter set (§19) ----

type stockStarterItem struct {
	key   string
	class string
	name  bi
	cat   string
	unit  string
	units []stockStarterUnit
	stop  bool
	batch int64
	parts []stockStarterPart
}

type stockStarterUnit struct {
	name   bi
	factor int64
	buy    bool
}

type stockStarterPart struct {
	key string
	qty int64
}

type stockStarterSet struct {
	types []string
	cats  []struct {
		key  string
		name bi
	}
	items []stockStarterItem
}

func stockCat(key, zh, en string) struct {
	key  string
	name bi
} {
	return struct {
		key  string
		name bi
	}{key, bi{zh, en}}
}

const stockKg = 1000 * stock.Milli

var (
	unitBox   = stockStarterUnit{bi{"盒", "box"}, stockKg, true}
	unitCase  = stockStarterUnit{bi{"箱", "case"}, 1000 * stock.Milli, true}
	unitBag   = stockStarterUnit{bi{"袋", "bag"}, stockKg, true}
	unitPack  = stockStarterUnit{bi{"包", "pack"}, 100 * stock.Milli, true}
	unitTray  = stockStarterUnit{bi{"盘", "tray"}, 30 * stock.Milli, true}
	unitDrum  = stockStarterUnit{bi{"桶", "drum"}, 5 * stockKg, true}
	unitSack  = stockStarterUnit{bi{"袋", "sack"}, 25 * stockKg, true}
	unitPouch = stockStarterUnit{bi{"包", "pack"}, 500 * stock.Milli, true}
)

var stockStarters = []stockStarterSet{
	{types: []string{"tea"},
		cats: []struct {
			key  string
			name bi
		}{stockCat("tea", "茶和咖啡", "Tea and coffee"), stockCat("dairy", "乳品", "Dairy"), stockCat("syrup", "糖和配料", "Sugar and toppings"),
			stockCat("fruit", "水果", "Fruit"), stockCat("pack", "包材", "Packaging")},
		items: []stockStarterItem{
			{key: "black_tea", class: "raw", name: bi{"红茶叶", "Black tea leaves"}, cat: "tea", unit: "g", units: []stockStarterUnit{unitPouch}},
			{key: "green_tea", class: "raw", name: bi{"绿茶叶", "Green tea leaves"}, cat: "tea", unit: "g", units: []stockStarterUnit{unitPouch}},
			{key: "milk", class: "raw", name: bi{"鲜奶", "Fresh milk"}, cat: "dairy", unit: "ml", units: []stockStarterUnit{unitBox}},
			{key: "syrup", class: "raw", name: bi{"果糖", "Fructose syrup"}, cat: "syrup", unit: "ml", units: []stockStarterUnit{unitBox}},
			{key: "raw_pearl", class: "raw", name: bi{"生珍珠", "Tapioca pearls (raw)"}, cat: "syrup", unit: "g", units: []stockStarterUnit{unitBag}},
			{key: "brown_sugar", class: "raw", name: bi{"黑糖", "Brown sugar"}, cat: "syrup", unit: "g", units: []stockStarterUnit{unitBag}},
			{key: "pearl", class: "semi", name: bi{"熟珍珠", "Cooked pearls"}, cat: "syrup", unit: "g", batch: 2 * stockKg,
				parts: []stockStarterPart{{"raw_pearl", 900 * stock.Milli}, {"brown_sugar", 120 * stock.Milli}}},
			{key: "cup_m", class: "pack", name: bi{"杯子 · 中", "Cup · medium"}, cat: "pack", unit: "pc", units: []stockStarterUnit{unitCase}},
			{key: "cup_l", class: "pack", name: bi{"杯子 · 大", "Cup · large"}, cat: "pack", unit: "pc", units: []stockStarterUnit{unitCase}},
			{key: "lid", class: "pack", name: bi{"杯盖", "Lid"}, cat: "pack", unit: "pc", units: []stockStarterUnit{unitCase}},
			{key: "straw", class: "pack", name: bi{"吸管", "Straw"}, cat: "pack", unit: "pc", units: []stockStarterUnit{unitPack}},
			{key: "bag", class: "pack", name: bi{"袋子", "Bag"}, cat: "pack", unit: "pc", units: []stockStarterUnit{unitPack}},
		}},
	{types: []string{"quick", "full", ""},
		cats: []struct {
			key  string
			name bi
		}{stockCat("meat", "肉类", "Meat"), stockCat("veg", "蔬菜", "Vegetables"), stockCat("staple", "米面粮油", "Rice, noodles and oil"),
			stockCat("season", "调料干货", "Seasonings"), stockCat("drink", "饮料", "Drinks"), stockCat("pack", "包材", "Packaging")},
		items: []stockStarterItem{
			{key: "chicken_leg", class: "raw", name: bi{"鸡腿", "Chicken leg"}, cat: "meat", unit: "pc", units: []stockStarterUnit{{bi{"箱", "case"}, 40 * stock.Milli, true}}},
			{key: "pork", class: "raw", name: bi{"猪肉", "Pork"}, cat: "meat", unit: "g", units: []stockStarterUnit{{bi{"千克", "kg"}, stockKg, true}}},
			{key: "rice", class: "raw", name: bi{"大米", "Rice"}, cat: "staple", unit: "g", units: []stockStarterUnit{unitSack}},
			{key: "oil", class: "raw", name: bi{"食用油", "Cooking oil"}, cat: "staple", unit: "ml", units: []stockStarterUnit{unitDrum}},
			{key: "egg", class: "raw", name: bi{"鸡蛋", "Eggs"}, cat: "staple", unit: "pc", units: []stockStarterUnit{unitTray}},
			{key: "box", class: "pack", name: bi{"打包盒", "Takeout box"}, cat: "pack", unit: "pc", units: []stockStarterUnit{unitPack}},
			{key: "bag", class: "pack", name: bi{"袋子", "Bag"}, cat: "pack", unit: "pc", units: []stockStarterUnit{unitPack}},
			{key: "cutlery", class: "pack", name: bi{"一次性餐具", "Disposable cutlery"}, cat: "pack", unit: "pc", units: []stockStarterUnit{unitPack}},
		}},
	{types: []string{"bakery"},
		cats: []struct {
			key  string
			name bi
		}{stockCat("flour", "面粉和糖", "Flour and sugar"), stockCat("dairy", "乳品和蛋", "Dairy and eggs"), stockCat("pack", "包材", "Packaging")},
		items: []stockStarterItem{
			{key: "flour", class: "raw", name: bi{"面粉", "Flour"}, cat: "flour", unit: "g", units: []stockStarterUnit{unitSack}},
			{key: "sugar", class: "raw", name: bi{"白糖", "Sugar"}, cat: "flour", unit: "g", units: []stockStarterUnit{unitBag}},
			{key: "butter", class: "raw", name: bi{"黄油", "Butter"}, cat: "dairy", unit: "g", units: []stockStarterUnit{unitPouch}},
			{key: "egg", class: "raw", name: bi{"鸡蛋", "Eggs"}, cat: "dairy", unit: "pc", units: []stockStarterUnit{unitTray}},
			{key: "milk", class: "raw", name: bi{"牛奶", "Milk"}, cat: "dairy", unit: "ml", units: []stockStarterUnit{unitBox}},
			{key: "bread_bag", class: "pack", name: bi{"面包袋", "Bread bag"}, cat: "pack", unit: "pc", units: []stockStarterUnit{unitPack}},
		}},
	{types: []string{"mart"},
		cats: []struct {
			key  string
			name bi
		}{stockCat("drink", "饮料", "Drinks"), stockCat("snack", "零食", "Snacks"), stockCat("grocery", "粮油调料", "Groceries"),
			stockCat("daily", "日用品", "Household")},
	},
}

// stockStarter gives a merchant with no stock items yet the starter set of
// its kind of store; services and parcels get a category for supplies. An
// item already limited by the piece (its own stock item) does not count.
func (a *App) stockStarter(ctx context.Context, tx pgx.Tx, branchID int64, actor Actor) error {
	b, err := readBranch(ctx, tx, branchID)
	if err != nil {
		return err
	}
	var has bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_items WHERE merchant_id=$1 AND for_item IS NULL)
		OR EXISTS (SELECT 1 FROM stock_categories WHERE merchant_id=$1)`, b.MerchantID).Scan(&has); err != nil {
		return err
	}
	if has {
		return nil
	}
	en := !strings.HasPrefix(b.MenuLang, "zh")
	pick := func(t bi) string {
		if en {
			return t[1]
		}
		return t[0]
	}
	var set *stockStarterSet
	for i := range stockStarters {
		if slices.Contains(stockStarters[i].types, b.BusinessType) {
			set = &stockStarters[i]
		}
	}
	if set == nil {
		set = &stockStarterSet{cats: []struct {
			key  string
			name bi
		}{stockCat("supply", "耗材", "Supplies"), stockCat("product", "商品", "Products")}}
	}
	cats := map[string]int64{}
	for i, c := range set.cats {
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO stock_categories (merchant_id, name, sort) VALUES ($1,$2,$3) RETURNING id`,
			b.MerchantID, pick(c.name), i).Scan(&id); err != nil {
			return err
		}
		cats[c.key] = id
	}
	ids := map[string]int64{}
	for _, it := range set.items {
		var catID *int64
		if id, ok := cats[it.cat]; ok {
			catID = &id
		}
		// kept by its expiry (§13): a grocery's and a bakery's, and dairy and
		// meat everywhere
		expiry := it.class != "pack" && (b.BusinessType == "mart" || b.BusinessType == "bakery" || it.cat == "dairy" || it.cat == "meat")
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO stock_items (merchant_id, class, name, category_id, unit, batch_qty, stop_default, created_by, expiry)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, b.MerchantID, it.class, pick(it.name), catID, it.unit, it.batch, it.stop,
			nullID(actor.ID), expiry).Scan(&id); err != nil {
			return err
		}
		ids[it.key] = id
		for j, u := range it.units {
			if _, err := tx.Exec(ctx, `INSERT INTO stock_units (stock_item_id, name, factor, buy_default, sort) VALUES ($1,$2,$3,$4,$5)`,
				id, pick(u.name), u.factor, u.buy, j); err != nil {
				return err
			}
		}
	}
	for _, it := range set.items {
		for j, p := range it.parts {
			if _, err := tx.Exec(ctx, `INSERT INTO stock_semi_parts (semi_id, part_id, qty, sort) VALUES ($1,$2,$3,$4)`,
				ids[it.key], ids[p.key], p.qty, j); err != nil {
				return err
			}
		}
	}
	return nil
}
