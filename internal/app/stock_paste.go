package app

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/stock"
)

// Writing stock documents on a computer (docs/INVENTORY_FORM_DESIGN.md §14,
// the second batch): rows copied from Excel, a Google sheet or a table in a
// chat and pasted into the grid are put to the merchant's stock items the
// way a delivery note's lines are (matchInvoice: remembered for the
// supplier, the name, the stock item's own code, a barcode); a row put to
// a stock item by hand is remembered for the next time. And the row the
// grid is on says what the stock item has on the way and its last prices.

// pasteRowsMax is how many rows are pasted at a time: 200, as the page
// cuts them (PASTE_MAX in web/src/gridPaste.ts) and
// docs/INVENTORY_FORM_DESIGN.md §14.5 says (review 5b80f72 B07-5: it was a
// receipt's 100 lines, and 150 rows were refused whole; review 21f1e0c
// F05a+F05b-9: the page and the design said 100 all the same).
const pasteRowsMax = 200

// PasteRows puts the rows pasted into a grid to stock items (nothing is
// written). supplierID is the document's supplier, nil for none.
func (a *App) PasteRows(ctx context.Context, branchID int64, supplierID *int64, rows []InvoiceReadLine) ([]InvoiceLine, error) {
	if len(rows) == 0 || len(rows) > pasteRowsMax {
		return nil, ErrValidation("paste 1 to 200 rows")
	}
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	if err := supplierOfMerchant(ctx, a.DB, mid, supplierID); err != nil {
		return nil, err
	}
	return matchInvoice(ctx, a.DB, mid, supplierID, rows)
}

// PasteName is a pasted row's name put to a stock item (and unit) by hand.
type PasteName struct {
	Name        string `json:"name"`
	StockItemID int64  `json:"stock_item_id"`
	UnitID      *int64 `json:"unit_id"`
	// UnitText is the unit word the row was written with ("ctn"), when it
	// had one: the unit picked is kept for the name in that unit, which is
	// how the next paste looks for it. Kept with no unit word, the unit
	// picked for "Coke | ctn" was never used again (review 21f1e0c
	// B05…B08-3)
	UnitText string `json:"unit_text"`
	// QtyChanged: the quantity was written anew by hand too, so one of the
	// unit written is not one of the unit picked ("5 kg" made 5000 g)
	QtyChanged bool `json:"qty_changed"`
}

// pasteUnit is what a pasted row's unit tells for the next time its name
// comes in: the unit word to keep it under, the unit it is and how many of
// that one written is (thousandths). ok false: the unit picked is not known
// to be the one written, and only the stock item is kept, with no unit word.
// Kept as one for one whatever was picked, "Flour | 5 | kg" put to flour
// counted in grams made every later note's 5 kg five grams, unasked (review
// d70f746 B04…B08-2).
func pasteUnit(n PasteName, written, base string, units []noteUnitOpt) (word string, unit *int64, ratio int64, ok bool) {
	if written == "" {
		return "", n.UnitID, stock.Milli, true
	}
	same := func(a, b *int64) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
	u, r, how := noteUnit(written, "", base, units)
	switch {
	case (how == "same" || how == "standard") && same(u, n.UnitID):
		return written, u, r, true
	case how == "ask" && !n.QtyChanged:
		return written, n.UnitID, stock.Milli, true // a word of their own for the unit picked
	}
	u, _, _ = noteUnit("", "", base, units) // the unit a row with none is in
	return "", u, stock.Milli, false
}

// RememberPasteNames keeps the stock items the names pasted were put to,
// for the supplier (nil: for any), as a receipt keeps the names on its
// supplier note (stock_vendor_names). How many one of a unit is that a
// receipt was told (1 kg is 1000 g) is never replaced by one for one.
func (a *App) RememberPasteNames(ctx context.Context, branchID int64, supplierID *int64, names []PasteName) error {
	if len(names) > pasteRowsMax {
		return ErrValidation("at most 200 names at a time")
	}
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return err
	}
	if err := supplierOfMerchant(ctx, a.DB, mid, supplierID); err != nil {
		return err
	}
	var sup int64
	if supplierID != nil {
		sup = *supplierID
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		for _, n := range names {
			name := strings.TrimSpace(n.Name)
			if utf8.RuneCountInString(name) > invoiceNameMax {
				name = string([]rune(name)[:invoiceNameMax])
			}
			key := invoiceKey(name)
			if key == "" {
				continue
			}
			var base string
			err := tx.QueryRow(ctx, `SELECT s.unit FROM stock_items s WHERE s.id=$1 AND s.merchant_id=$2 AND NOT s.archived
				AND ($3::bigint IS NULL OR EXISTS (SELECT 1 FROM stock_units u WHERE u.id=$3 AND u.stock_item_id=s.id))`,
				n.StockItemID, mid, n.UnitID).Scan(&base)
			if isNoRows(err) {
				return ErrValidation("no such stock item or unit")
			} else if err != nil {
				return err
			}
			var units []noteUnitOpt
			if err := rowsEach(ctx, tx, `SELECT id, name, factor, buy_default FROM stock_units WHERE stock_item_id=$1 ORDER BY sort, id`,
				[]any{n.StockItemID}, func(r pgx.Rows) error {
					var u noteUnitOpt
					if err := r.Scan(&u.id, &u.name, &u.factor, &u.buy); err != nil {
						return err
					}
					units = append(units, u)
					return nil
				}); err != nil {
				return err
			}
			unit := strings.TrimSpace(n.UnitText)
			if utf8.RuneCountInString(unit) > 20 {
				unit = string([]rune(unit)[:20])
			}
			unit, unitID, ratio, sure := pasteUnit(n, unit, base, units)
			if _, err := tx.Exec(ctx, `INSERT INTO stock_vendor_names AS n (merchant_id, supplier_key, name_key, unit_key, name, unit_text, stock_item_id, unit_id, ratio)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (merchant_id, supplier_key, name_key, unit_key) DO UPDATE
				SET name=EXCLUDED.name, unit_text=EXCLUDED.unit_text, stock_item_id=EXCLUDED.stock_item_id,
					unit_id=CASE WHEN n.stock_item_id=EXCLUDED.stock_item_id AND (n.ratio<>1000 OR NOT $10) THEN n.unit_id ELSE EXCLUDED.unit_id END,
					ratio=CASE WHEN n.stock_item_id=EXCLUDED.stock_item_id AND (n.ratio<>1000 OR NOT $10) THEN n.ratio ELSE EXCLUDED.ratio END,
					uses=n.uses + 1, used_at=now()`,
				mid, sup, key, unitKey(unit), name, unit, n.StockItemID, unitID, ratio, sure); err != nil {
				return err
			}
		}
		return nil
	})
}

// supplierOfMerchant says a supplier (nil: none) is the merchant's.
func supplierOfMerchant(ctx context.Context, q Querier, merchantID int64, supplierID *int64) error {
	if supplierID == nil {
		return nil
	}
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM suppliers WHERE id=$1 AND merchant_id=$2)`, *supplierID, merchantID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrValidation("no such supplier")
	}
	return nil
}

// ItemBuying is what the grid's right column says of the row's stock item:
// what is on the way (ordered and not come, sent by another store and not
// taken in), and the last three prices it was taken in at here (nil for
// whoever cannot see costs).
type ItemBuying struct {
	OnWay  int64         `json:"on_way"`
	Prices []BuyingPrice `json:"prices"`
	Costs  bool          `json:"costs"`
}

// BuyingPrice is one receipt line: so many of a unit (UnitQty thousandths
// of UnitName, "" the base unit) at Price cents a unit.
type BuyingPrice struct {
	DocNo    string    `json:"doc_no"`
	At       time.Time `json:"at"`
	Supplier string    `json:"supplier"`
	UnitName string    `json:"unit_name"`
	UnitQty  int64     `json:"unit_qty"`
	Price    int64     `json:"price"`
}

// StockItemBuying answers ItemBuying for a stock item of the merchant.
func (a *App) StockItemBuying(ctx context.Context, u *User, branchID, itemID int64) (*ItemBuying, error) {
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	var ok bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_items WHERE id=$1 AND merchant_id=$2)`, itemID, mid).Scan(&ok); err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	way, err := onTheWay(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := &ItemBuying{OnWay: way[itemID], Prices: []BuyingPrice{}, Costs: canCost(u, branchID)}
	if !out.Costs {
		return out, nil
	}
	// the receipts taken in here, not corrected since, the gifts left out
	err = rowsEach(ctx, a.DB, `SELECT d.seq, d.created_at, COALESCE(sp.name, d.supplier_name), l.unit_name, l.unit_qty, l.amount
		FROM stock_doc_lines l JOIN stock_docs d ON d.id = l.doc_id LEFT JOIN suppliers sp ON sp.id = d.supplier_id
		WHERE d.branch_id = $1 AND l.stock_item_id = $2 AND d.kind = 'receive' AND d.status = 'posted'
			AND NOT EXISTS (SELECT 1 FROM stock_docs c WHERE c.corrects = d.id) AND l.unit_qty > 0 AND NOT l.gift
		ORDER BY d.created_at DESC, l.id DESC LIMIT 3`, []any{branchID, itemID}, func(r pgx.Rows) error {
		var p BuyingPrice
		var seq int
		var amt int64
		if err := r.Scan(&seq, &p.At, &p.Supplier, &p.UnitName, &p.UnitQty, &amt); err != nil {
			return err
		}
		p.DocNo = docNo("receive", seq)
		p.Price = roundDiv(amt*1000, p.UnitQty)
		out.Prices = append(out.Prices, p)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// roundDiv is a ÷ b rounded half away from zero (b > 0, a ≥ 0).
func roundDiv(a, b int64) int64 {
	return (2*a + b) / (2 * b)
}
