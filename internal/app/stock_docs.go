package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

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

// ---- receipts ----

// ReceiptLineInput is one line of a receipt: so many of a unit (UnitQty
// thousandths of it: 12 boxes is 12000; no UnitID is the base unit) at
// Price cents for one of the unit, or Amount for the line.
type ReceiptLineInput struct {
	StockItemID int64  `json:"stock_item_id"`
	UnitID      *int64 `json:"unit_id"`
	UnitQty     int64  `json:"unit_qty"`
	Price       int64  `json:"price"`
	Amount      *int64 `json:"amount"`
}

type ReceiptInput struct {
	SupplierName string             `json:"supplier_name"`
	Note         string             `json:"note"`
	Lines        []ReceiptLineInput `json:"lines"`
}

// StockDoc is a document of the store's stock (a receipt in this batch).
type StockDoc struct {
	ID           int64          `json:"id"`
	No           string         `json:"no"`
	Kind         string         `json:"kind"`
	Status       string         `json:"status"`
	SupplierName string         `json:"supplier_name"`
	Note         string         `json:"note"`
	Total        *int64         `json:"total"`
	By           string         `json:"by"`
	CreatedAt    time.Time      `json:"created_at"`
	Lines        []StockDocLine `json:"lines"`
	// an opening stock (期初单) can be undone as a whole until UndoUntil
	UndoUntil *time.Time `json:"undo_until,omitempty"`
	VoidedAt  *time.Time `json:"voided_at,omitempty"`
}

type StockDocLine struct {
	StockItemID int64  `json:"stock_item_id"`
	Name        string `json:"name"`
	Unit        string `json:"unit"`
	UnitName    string `json:"unit_name"`
	UnitQty     int64  `json:"unit_qty"`
	Qty         int64  `json:"qty"`
	Amount      *int64 `json:"amount"`
}

var docPrefix = map[string]string{"receive": "RK", "opening": "QC", "count": "PD", "waste": "BS"}

func docNo(kind string, seq int) string {
	return fmt.Sprintf("%s-%04d", docPrefix[kind], seq)
}

const receiptLinesMax = 100

// docLine is a line of goods coming in: so many of a unit as written, in
// base units, and what it cost.
type docLine struct {
	item     int64
	unitID   *int64
	unitName string
	unitQty  int64
	qty, amt int64
}

// postDoc writes a document of goods coming in (a receipt, the opening
// stock) with its next number in the store, and the moves: each line in at
// its cost, the last price set, a book below zero made good with a cost
// adjustment (KC-S3).
func postDoc(ctx context.Context, tx pgx.Tx, branchID int64, kind, supplier, note string, key *string, lines []docLine,
	actor Actor) (int64, error) {
	// one number after another in each store
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('stock_doc'), $1::int)`, int32(branchID)); err != nil {
		return 0, err
	}
	var seq int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(max(seq), 0) + 1 FROM stock_docs WHERE branch_id=$1 AND kind=$2`,
		branchID, kind).Scan(&seq); err != nil {
		return 0, err
	}
	var total int64
	ids := make([]int64, len(lines))
	for i, l := range lines {
		total += l.amt
		ids[i] = l.item
	}
	var docID int64
	if err := tx.QueryRow(ctx, `INSERT INTO stock_docs (branch_id, kind, seq, supplier_name, note, total, idem, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`, branchID, kind, seq, supplier, note, total, key,
		nullID(actor.ID)).Scan(&docID); err != nil {
		return 0, err
	}
	levels, err := lockLevels(ctx, tx, branchID, ids)
	if err != nil {
		return 0, err
	}
	user := moveUser(actor)
	no := docNo(kind, seq)
	for i, l := range lines {
		if _, err := tx.Exec(ctx, `INSERT INTO stock_doc_lines (doc_id, stock_item_id, unit_id, unit_name, unit_qty, qty, amount, sort)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, docID, l.item, l.unitID, l.unitName, l.unitQty, l.qty, l.amt, i); err != nil {
			return 0, err
		}
		lv := levels[l.item]
		var adj int64
		lv.Level, adj = stock.In(lv.Level, l.qty, l.amt, true)
		levels[l.item] = lv
		doc := docID
		if err := postMove(ctx, tx, stockMove{branch: branchID, item: l.item, kind: "receive", qty: l.qty, amount: l.amt,
			docID: &doc, userID: user, note: no}); err != nil {
			return 0, err
		}
		if adj != 0 {
			if err := postMove(ctx, tx, stockMove{branch: branchID, item: l.item, kind: "cost_adjust", amount: adj,
				docID: &doc, userID: user, note: no}); err != nil {
				return 0, err
			}
		}
	}
	return docID, nil
}

// PostReceipt takes goods in (直接入库): each line at its price, the last
// price set, a book below zero made good with a cost adjustment (KC-S3).
// The same idempotency key gives back the same receipt.
func (a *App) PostReceipt(ctx context.Context, u *User, branchID int64, in ReceiptInput, idemKey string, actor Actor) (*StockDoc, error) {
	in.SupplierName = strings.TrimSpace(in.SupplierName)
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.SupplierName) > 60 || utf8.RuneCountInString(in.Note) > 300 {
		return nil, ErrValidation("the supplier is up to 60 characters and the note up to 300")
	}
	if len(in.Lines) == 0 || len(in.Lines) > receiptLinesMax {
		return nil, ErrValidation("a receipt has 1 to 100 lines")
	}
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	var key *string
	if idemKey != "" {
		k := fmt.Sprintf("%d:receive:%s", branchID, idemKey)
		key = &k
	}
	var docID int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if key != nil {
			err := tx.QueryRow(ctx, `SELECT id FROM stock_docs WHERE idem=$1`, *key).Scan(&docID)
			if err == nil {
				return nil
			} else if !isNoRows(err) {
				return err
			}
		}
		type line struct {
			ReceiptLineInput
			unitName string
			qty, amt int64
		}
		lines := make([]line, len(in.Lines))
		for i, x := range in.Lines {
			if x.UnitQty <= 0 || x.UnitQty > 1_000_000_000 || x.Price < 0 || (x.Amount != nil && *x.Amount < 0) {
				return ErrValidation("every line needs how many and a price from 0")
			}
			var factor int64 = stock.Milli
			var unit, uname string
			if err := tx.QueryRow(ctx, `SELECT unit FROM stock_items WHERE id=$1 AND merchant_id=$2 AND NOT archived`,
				x.StockItemID, mid).Scan(&unit); err != nil {
				if isNoRows(err) {
					return ErrValidation("no such stock item")
				}
				return err
			}
			uname = unit
			if x.UnitID != nil {
				err := tx.QueryRow(ctx, `SELECT name, factor FROM stock_units WHERE id=$1 AND stock_item_id=$2`, *x.UnitID, x.StockItemID).
					Scan(&uname, &factor)
				if isNoRows(err) {
					return ErrValidation("no such unit")
				} else if err != nil {
					return err
				}
			}
			l := line{ReceiptLineInput: x, unitName: uname}
			l.qty = stock.MulDiv(x.UnitQty, factor, stock.Milli)
			l.amt = stock.MulDiv(x.UnitQty, x.Price, stock.Milli)
			if x.Amount != nil {
				l.amt = *x.Amount
			}
			if l.qty <= 0 {
				return ErrValidation("every line needs how many")
			}
			lines[i] = l
		}
		dl := make([]docLine, len(lines))
		for i, l := range lines {
			dl[i] = docLine{item: l.StockItemID, unitID: l.UnitID, unitName: l.unitName, unitQty: l.UnitQty, qty: l.qty, amt: l.amt}
		}
		var err error
		if docID, err = postDoc(ctx, tx, branchID, "receive", in.SupplierName, in.Note, key, dl, actor); err != nil {
			return err
		}
		// goods taken in: the checklist's 收货 is done
		var seq int
		if err := tx.QueryRow(ctx, `SELECT seq FROM stock_docs WHERE id=$1`, docID).Scan(&seq); err != nil {
			return err
		}
		if err := tickStockMarks(ctx, tx, branchID, "receive", "", docID, docNo("receive", seq), actor); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	if err != nil {
		return nil, err
	}
	return a.StockDocOne(ctx, u, branchID, docID)
}

func (a *App) StockDocOne(ctx context.Context, u *User, branchID, id int64) (*StockDoc, error) {
	docs, err := stockDocs(ctx, a.DB, branchID, &id, "", 1, canCost(u, branchID))
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 {
		return nil, ErrNotFound
	}
	return &docs[0], nil
}

// StockDocs lists the store's documents of a kind, newest first.
func (a *App) StockDocs(ctx context.Context, u *User, branchID int64, kind string) ([]StockDoc, error) {
	if _, ok := docPrefix[kind]; !ok {
		return nil, ErrValidation("no such kind of document")
	}
	return stockDocs(ctx, a.DB, branchID, nil, kind, 100, canCost(u, branchID))
}

func stockDocs(ctx context.Context, q Querier, branchID int64, id *int64, kind string, limit int, costs bool) ([]StockDoc, error) {
	rows, err := q.Query(ctx, `SELECT d.id, d.kind, d.seq, d.status, d.supplier_name, d.note, d.total, COALESCE(u.display_name, ''), d.created_at,
		d.voided_at FROM stock_docs d LEFT JOIN users u ON u.id = d.created_by
		WHERE d.branch_id=$1 AND ($2::bigint IS NULL OR d.id=$2) AND ($3 = '' OR d.kind=$3) ORDER BY d.id DESC LIMIT $4`,
		branchID, id, kind, limit)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (StockDoc, error) {
		d := StockDoc{Lines: []StockDocLine{}}
		var seq int
		var total int64
		if err := r.Scan(&d.ID, &d.Kind, &seq, &d.Status, &d.SupplierName, &d.Note, &total, &d.By, &d.CreatedAt, &d.VoidedAt); err != nil {
			return d, err
		}
		d.No = docNo(d.Kind, seq)
		if d.Kind == "opening" && d.Status == "posted" {
			until := d.CreatedAt.Add(openingUndoDays * 24 * time.Hour)
			d.UndoUntil = &until
		}
		if costs {
			d.Total = &total
		}
		return d, nil
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	idx := map[int64]int{}
	ids := make([]int64, len(out))
	for i, d := range out {
		idx[d.ID] = i
		ids[i] = d.ID
	}
	lrows, err := q.Query(ctx, `SELECT l.doc_id, l.stock_item_id, s.name, s.unit, l.unit_name, l.unit_qty, l.qty, l.amount
		FROM stock_doc_lines l JOIN stock_items s ON s.id = l.stock_item_id WHERE l.doc_id = ANY($1) ORDER BY l.sort, l.id`, ids)
	if err != nil {
		return nil, err
	}
	defer lrows.Close()
	for lrows.Next() {
		var did, amt int64
		var l StockDocLine
		if err := lrows.Scan(&did, &l.StockItemID, &l.Name, &l.Unit, &l.UnitName, &l.UnitQty, &l.Qty, &amt); err != nil {
			return nil, err
		}
		if costs {
			l.Amount = &amt
		}
		out[idx[did]].Lines = append(out[idx[did]].Lines, l)
	}
	return out, lrows.Err()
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
	DocID       *int64    `json:"doc_id,omitempty"`
	DocNo       string    `json:"doc_no,omitempty"`
	By          string    `json:"by"`
	Note        string    `json:"note"`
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
		COALESCE(o.public_no, ''), m.doc_id, COALESCE(d.kind, ''), COALESCE(d.seq, 0), COALESCE(u.display_name, ''), m.note, m.forced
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
			&m.DocID, &dkind, &seq, &m.By, &m.Note, &m.Forced); err != nil {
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
	out := &StockOverview{Counts: map[string]int{"low": 0, "out": 0, "negative": 0}, SoldOut: []StockSoldOut{}, CanCost: costs,
		Platforms: []string{}}
	var err error
	if out.Settings, err = inventorySettings(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	if out.Items, err = stockItems(ctx, a.DB, branchID, nil, costs); err != nil {
		return nil, err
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
	items, err := loadItems(ctx, a.DB, branchID, false)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		var opts []string
		for _, g := range it.Groups {
			for _, o := range g.Options {
				if o.AutoOut {
					opts = append(opts, o.Name)
				}
			}
		}
		if it.AutoOut || (len(opts) > 0 && it.Published) {
			out.SoldOut = append(out.SoldOut, StockSoldOut{ItemID: it.ID, Name: it.Name, Why: it.OutWhy, Options: opts})
		}
	}
	if out.Platforms, err = stockPlatformNames(ctx, a.DB, branchID); err != nil {
		return nil, err
	}
	return out, nil
}

var errNoInventory = Err(http.StatusConflict, "INVENTORY_OFF", "turn inventory on in the settings first")
