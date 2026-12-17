package app

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/stock"
)

// Receipts (docs/INVENTORY_DESIGN.md §9.3, direct receipts RK- of the
// first batch), setting a book by hand, the book's moves and the overview.

// setStockQty sets a store's book of a stock item to qty (the quick 限量
// of an item by the piece): the difference is one move, at the average
// cost (KC4) when it goes out, at what it is worth (Level.Worth) when it
// comes in.
func setStockQty(ctx context.Context, tx pgx.Tx, branchID, stockItemID, qty int64, note string, actor Actor) error {
	levels, err := lockLevels(ctx, tx, branchID, []int64{stockItemID})
	if err != nil {
		return err
	}
	l := levels[stockItemID]
	diff := qty - l.Qty
	if diff == 0 {
		return nil
	}
	user := moveUser(actor)
	if diff < 0 {
		_, amt := stock.Out(l.Level, -diff)
		return postMove(ctx, tx, stockMove{branch: branchID, item: stockItemID, kind: "adjust", qty: diff, amount: -amt,
			userID: user, note: note})
	}
	worth := l.Worth(diff)
	_, adj := stock.In(l.Level, diff, worth, false)
	if err := postMove(ctx, tx, stockMove{branch: branchID, item: stockItemID, kind: "adjust", qty: diff, amount: worth,
		userID: user, note: note}); err != nil {
		return err
	}
	if adj != 0 {
		return postMove(ctx, tx, stockMove{branch: branchID, item: stockItemID, kind: "cost_adjust", amount: adj, userID: user, note: note})
	}
	return nil
}

// ---- the book's moves ----

// StockMoveRow is one move for the 库存流水 list.
type StockMoveRow struct {
	ID          int64     `json:"id"`
	At          time.Time `json:"at"`
	Kind        string    `json:"kind"`
	StockItemID int64     `json:"stock_item_id"`
	Name        string    `json:"name"`
	Unit        string    `json:"unit"`
	Qty         int64     `json:"qty"`
	Amount      *int64    `json:"amount"`
	OrderID     *int64    `json:"order_id,omitempty"`
	OrderNo     string    `json:"order_no,omitempty"`
	// OrderSerial is the order's platform-wide number (订单编号), how the
	// open API names it; OrderNo above is the store's (Hippo-5)
	OrderSerial string `json:"-"`
	DocID       *int64 `json:"doc_id,omitempty"`
	DocNo       string `json:"doc_no,omitempty"`
	By          string `json:"by"`
	Note        string `json:"note"`
	// Forced: sold past an empty book of a 卖完就停 item (仍然卖, by By)
	Forced bool `json:"forced,omitempty"`
}

// StockMoveFilter picks moves: a stock item, a kind, before a move (pages).
type StockMoveFilter struct {
	StockItemID int64
	Kind        string
	Before      int64
	Limit       int
}

func (a *App) StockMoves(ctx context.Context, u *User, branchID int64, f StockMoveFilter) ([]StockMoveRow, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 100
	}
	costs := canCost(u, branchID)
	rows, err := a.DB.Query(ctx, `SELECT m.id, m.created_at, m.kind, m.stock_item_id, s.name, s.unit, m.qty, m.amount, m.order_id,
		COALESCE(o.public_no, ''), COALESCE(o.order_no, ''), m.doc_id, COALESCE(d.kind, ''), COALESCE(d.seq, 0), COALESCE(u.display_name, ''), m.note, m.forced
		FROM stock_moves m JOIN stock_items s ON s.id = m.stock_item_id
		LEFT JOIN orders o ON o.id = m.order_id LEFT JOIN stock_docs d ON d.id = m.doc_id LEFT JOIN users u ON u.id = m.user_id
		WHERE m.branch_id=$1 AND ($2 = 0 OR m.stock_item_id=$2) AND ($3 = '' OR m.kind=$3) AND ($4 = 0 OR m.id < $4)
		ORDER BY m.id DESC LIMIT $5`, branchID, f.StockItemID, f.Kind, f.Before, f.Limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (StockMoveRow, error) {
		var m StockMoveRow
		var amt int64
		var dkind string
		var seq int
		if err := r.Scan(&m.ID, &m.At, &m.Kind, &m.StockItemID, &m.Name, &m.Unit, &m.Qty, &amt, &m.OrderID, &m.OrderNo,
			&m.OrderSerial, &m.DocID, &dkind, &seq, &m.By, &m.Note, &m.Forced); err != nil {
			return m, err
		}
		if dkind != "" {
			m.DocNo = docNo(dkind, seq)
		}
		if costs {
			m.Amount = &amt
		}
		return m, nil
	})
}

// ---- the overview (效果图 01) ----

// StockOverview is the 库存总览 page.
type StockOverview struct {
	Settings   InventorySettings `json:"settings"`
	Items      []StockItem       `json:"items"`
	Categories []StockCategory   `json:"categories"`
	Places     []StockPlace      `json:"places"`
	// Counts: low (below the alert), out, negative
	Counts map[string]int `json:"counts"`
	// Amount is what the store's stock is worth (nil without inventory.cost).
	Amount *int64 `json:"amount"`
	// SoldOut are the items sold out by their stock right now (§8).
	SoldOut []StockSoldOut `json:"sold_out"`
	// Platforms the store sells on: to close the items there too.
	Platforms []string `json:"platforms"`
	CanCost   bool     `json:"can_cost"`
	// Expiring are the batches near their expiry or past it (§13), the
	// first to expire first; ExpiryDefault: a new stock item is kept by its
	// expiry unless unticked (a grocery, a bakery)
	Expiring      []StockBatch `json:"expiring"`
	ExpiryDefault bool         `json:"expiry_default"`
	// Stores: how many other stores the merchant has (调拨, §12)
	Stores int `json:"stores"`
	// InvoiceRead: a photo of a delivery note can be read into a receipt
	// (the platform turned it on, §9.3)
	InvoiceRead bool `json:"invoice_read"`
	// CanPay: may pay suppliers (进货付款, not on the workbench): a receipt
	// paid on the spot, a return's money taken back
	CanPay bool `json:"can_pay"`
	// PayLimit: a workbench person may pay a supplier paid on the spot from
	// the drawer when taking its goods in, at most so much at a time
	// (docs/INVENTORY_FORM_DESIGN.md §6, Q3)
	PayLimit *int64 `json:"pay_limit,omitempty"`
	// SeeQty: how much is left shows (on the workbench, ticked 查库存;
	// docs/INVENTORY_FORM_DESIGN.md §12, Q15); without it the stock
	// items come without their levels
	SeeQty bool `json:"see_qty"`
	// Timezone: the store's clock, for the days written on the pages (a
	// receipt's day in the text for the supplier, review 5b80f72 F05a-7)
	Timezone string `json:"timezone"`
}

type StockSoldOut struct {
	ItemID int64  `json:"item_id"`
	Name   string `json:"name"`
	Why    string `json:"why"`
	// Options are choices sold out by themselves (加珍珠) of an item still on sale.
	Options []string `json:"options,omitempty"`
}

func (a *App) StockOverview(ctx context.Context, u *User, branchID int64) (*StockOverview, error) {
	costs := canCost(u, branchID)
	out := &StockOverview{Counts: map[string]int{"low": 0, "out": 0, "negative": 0, "near": 0, "expired": 0},
		SoldOut: []StockSoldOut{}, CanCost: costs, Platforms: []string{}, CanPay: mayPaySuppliers(u, branchID),
		PayLimit: stockPayLimit(u, branchID)}
	var err error
	if out.Settings, err = inventorySettings(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	if out.Items, err = stockItems(ctx, a.DB, branchID, nil, costs); err != nil {
		return nil, err
	}
	if err := markRecentItems(ctx, a.DB, branchID, out.Items); err != nil {
		return nil, err
	}
	way, err := onTheWay(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	last, err := lastCounted(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	for i := range out.Items {
		if l := out.Items[i].Level; l != nil {
			l.OnWay = way[out.Items[i].ID]
			if t, ok := last[out.Items[i].ID]; ok {
				l.LastCounted = &t
			}
		}
	}
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	if out.Categories, err = stockCategories(ctx, a.DB, mid); err != nil {
		return nil, err
	}
	if out.Places, err = stockPlaces(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	var sum int64
	for _, s := range out.Items {
		if s.Level.Unused {
			continue
		}
		switch s.Level.Status {
		case "low", "out", "negative":
			out.Counts[s.Level.Status]++
		}
		if s.Level.Amount != nil {
			sum += *s.Level.Amount
		}
	}
	if costs {
		out.Amount = &sum
	}
	out.SeeQty = u == nil || u.Entry != EntryWork || u.StockCan(branchID, "view")
	// on a blind count being counted: how much is left does not show (27.17)
	hide, err := blindCounted(ctx, a.DB, u, branchID)
	if err != nil {
		return nil, err
	}
	for i := range out.Items {
		if hide[out.Items[i].ID] {
			out.Items[i].Level, out.Items[i].Counting = nil, true
		}
	}
	if !out.SeeQty {
		for i := range out.Items {
			out.Items[i].Level = nil
		}
		for k := range out.Counts {
			out.Counts[k] = 0
		}
	}
	items, err := loadItems(ctx, a.DB, branchID, false)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		var opts []string
		for _, g := range it.Groups {
			for _, o := range g.Options {
				if it.optOutEitherWay(&o) {
					opts = append(opts, o.Name)
				}
			}
		}
		// sold out to go or eaten here (KC8)
		if gone, why := it.outEitherWay(); gone || (len(opts) > 0 && it.Published) {
			out.SoldOut = append(out.SoldOut, StockSoldOut{ItemID: it.ID, Name: it.Name, Why: why, Options: opts})
		}
	}
	if out.Platforms, err = stockPlatformNames(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	// the batches near and past their date, with what is left of each: on
	// the workbench for those who see how much there is, and for those who
	// write off, who clear them with one tap (INVENTORY_FORM_DESIGN §12);
	// nobody else, and no count of them either (review 5b80f72 B07-10)
	out.Expiring = []StockBatch{}
	if out.SeeQty || u.StockCan(branchID, "waste") {
		if out.Expiring, err = expiringBatches(ctx, a.DB, branchID, time.Now()); err != nil {
			return nil, err
		}
		out.Expiring = slices.DeleteFunc(out.Expiring, func(b StockBatch) bool { return hide[b.StockItemID] })
		for _, b := range out.Expiring {
			out.Counts[b.Status]++
		}
	}
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out.ExpiryDefault = b.BusinessType == "mart" || b.BusinessType == "bakery"
	out.Timezone = b.Timezone
	// other stores; transfers to take in (§12); sent ones that came short,
	// for this store to say whether it bears it (G1)
	var in, short int
	if err := a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM branches WHERE merchant_id=$2 AND id <> $1 AND deleted_at IS NULL),
		count(*) FILTER (WHERE other_branch=$1 AND status='sent'), count(*) FILTER (WHERE branch_id=$1 AND loss_state='asked')
		FROM stock_docs WHERE $1 IN (branch_id, other_branch) AND kind = 'transfer'`, branchID, mid).
		Scan(&out.Stores, &in, &short); err != nil {
		return nil, err
	}
	out.Counts["transfer_in"] = in
	out.Counts["transfer_short"] = short
	out.InvoiceRead = out.Settings.Enabled && a.invoiceReading(ctx)
	return out, nil
}

var errNoInventory = Err(http.StatusConflict, "INVENTORY_OFF", "turn inventory on in the settings first")

// LastPrice is what a stock item was last bought at: Amount for Qty base
// thousandths, in UnitID (nil: the base unit). Own: from the supplier asked
// of; else the store's last purchase from anyone. A line given for nothing
// is no purchase (docs/INVENTORY_FORM_DESIGN.md §6, Q2).
type LastPrice struct {
	StockItemID int64  `json:"stock_item_id"`
	Amount      int64  `json:"amount"`
	Qty         int64  `json:"qty"`
	UnitID      *int64 `json:"unit_id,omitempty"`
	Own         bool   `json:"own"`
}

// LastPrices are the prices a receipt starts from: what this supplier was
// last paid for each stock item, or what the store last paid anyone.
func (a *App) LastPrices(ctx context.Context, branchID int64, supplierID *int64) ([]LastPrice, error) {
	out := []LastPrice{}
	err := rowsEach(ctx, a.DB, `WITH own AS (SELECT DISTINCT ON (l.stock_item_id) l.stock_item_id, l.amount, l.qty, l.unit_id
			FROM stock_doc_lines l JOIN stock_docs d ON d.id = l.doc_id
			WHERE d.branch_id = $1 AND d.kind = 'receive' AND d.status = 'posted' AND d.supplier_id = $2
				AND l.qty > 0 AND l.amount > 0 AND NOT l.gift
			ORDER BY l.stock_item_id, d.id DESC, l.id DESC)
		SELECT v.stock_item_id, COALESCE(o.amount, v.last_amt), COALESCE(o.qty, v.last_qty), o.unit_id, o.stock_item_id IS NOT NULL
		FROM stock_levels v LEFT JOIN own o ON o.stock_item_id = v.stock_item_id
		WHERE v.branch_id = $1 AND (o.stock_item_id IS NOT NULL OR v.last_qty > 0 AND v.last_amt > 0)
		ORDER BY v.stock_item_id`, []any{branchID, supplierID}, func(r pgx.Rows) error {
		var p LastPrice
		if err := r.Scan(&p.StockItemID, &p.Amount, &p.Qty, &p.UnitID, &p.Own); err != nil {
			return err
		}
		out = append(out, p)
		return nil
	})
	return out, err
}

// markRecentItems marks the stock items written on a document of the store
// in the last 30 days.
func markRecentItems(ctx context.Context, q Querier, branchID int64, items []StockItem) error {
	recent := map[int64]bool{}
	if err := rowsEach(ctx, q, `SELECT DISTINCT l.stock_item_id FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id
		WHERE d.branch_id = $1 AND d.created_at > now() - interval '30 days'`, []any{branchID}, func(r pgx.Rows) error {
		var id int64
		err := r.Scan(&id)
		recent[id] = true
		return err
	}); err != nil {
		return err
	}
	for i := range items {
		items[i].Recent = recent[items[i].ID]
	}
	return nil
}
