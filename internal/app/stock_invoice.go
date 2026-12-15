package app

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/stock"
)

// Supplier notes (供应商票据拍照识别, docs/INVOICE_SCAN_DESIGN.md v0.2;
// first read in docs/INVENTORY_DESIGN.md §9.3, Q16): the platform's switch
// and how many notes a store may have read a day; the names on suppliers'
// notes and pasted rows put to the merchant's stock items. The reading
// itself is stock_notes.go.

// StockPlatform is the platform's switch for reading supplier notes: on
// unless turned off (Q2), so many a store a day (0: off).
type StockPlatform struct {
	InvoiceOn bool `json:"invoice_on"`
	NoteDay   int  `json:"note_day"`
	// Line: a picture model is set up (MENU_VISION_MODEL, or the tests'
	// stand-in)
	Line bool `json:"line"`
}

const invoiceNameMax = 80

func (a *App) stockPlatform(ctx context.Context) (StockPlatform, error) {
	p := StockPlatform{InvoiceOn: true, NoteDay: 30}
	err := a.DB.QueryRow(ctx, `SELECT invoice_on, note_day FROM stock_platform`).Scan(&p.InvoiceOn, &p.NoteDay)
	if err != nil && !isNoRows(err) {
		return p, err
	}
	p.Line = a.noteReader() != nil
	return p, nil
}

// invoiceReading says whether a store may have notes read now.
func (a *App) invoiceReading(ctx context.Context) bool {
	p, err := a.stockPlatform(ctx)
	return err == nil && p.InvoiceOn && p.NoteDay > 0 && p.Line
}

// AdminSaveStockPlatform turns reading supplier notes on or off and sets
// how many a store may have read a day.
func (a *App) AdminSaveStockPlatform(ctx context.Context, actor AdminActor, in StockPlatform) (*StockPlatform, error) {
	if in.NoteDay < 0 || in.NoteDay > 500 {
		return nil, ErrValidation("a store may have 0 to 500 notes read a day")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE stock_platform SET invoice_on=$1, note_day=$2, updated_at=now(), updated_by=$3`,
			in.InvoiceOn, in.NoteDay, nullID(actor.ID)); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "stock.invoice", "stock_platform", 0,
			map[string]any{"invoice_on": in.InvoiceOn, "note_day": in.NoteDay})
	})
	if err != nil {
		return nil, err
	}
	p, err := a.stockPlatform(ctx)
	return &p, err
}

// InvoiceReadLine is a row pasted into a grid (as a note's line was read):
// numbers as written.
type InvoiceReadLine struct {
	Name   string `json:"name"`
	Qty    string `json:"qty"`
	Unit   string `json:"unit"`
	Price  string `json:"price"`
	Amount string `json:"amount"`
}

// InvoiceLine is a pasted row made ready for the document: so many
// (thousandths) of the unit (UnitID, nil the base unit) at Price cents for
// one; Amount the row's. Match says how the stock item was found:
// remembered (put to it before), name (a stock item of that name), code,
// barcode, "" (none: someone picks). UnitSure: the unit was remembered or
// its name is the row's.
type InvoiceLine struct {
	Name        string `json:"name"`
	UnitText    string `json:"unit_text"`
	UnitQty     int64  `json:"unit_qty"`
	Price       *int64 `json:"price"`
	Amount      *int64 `json:"amount"`
	StockItemID int64  `json:"stock_item_id"`
	UnitID      *int64 `json:"unit_id"`
	Match       string `json:"match"`
	UnitSure    bool   `json:"unit_sure"`
}

// invoiceKey folds a name on a note for finding it again: case and spaces.
func invoiceKey(s string) string {
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	if utf8.RuneCountInString(s) > invoiceNameMax {
		s = string([]rune(s)[:invoiceNameMax])
	}
	return s
}

// matchInvoice puts each line of a note (or of rows pasted into the grid)
// to a stock item: remembered for the supplier (or any), else one whose name
// is the line's, else one whose own code or barcode it is; and to a unit:
// remembered, a packing unit's barcode, else the item's unit (base or
// packing) of the name written.
func matchInvoice(ctx context.Context, q Querier, merchantID int64, supplierID *int64, lines []InvoiceReadLine) ([]InvoiceLine, error) {
	type unit struct {
		id     *int64
		name   string
		factor int64
	}
	type item struct {
		name, base string
		units      []unit
	}
	items := map[int64]*item{}
	byName := map[string]int64{}
	byCode := map[string]int64{}
	if err := rowsEach(ctx, q, `SELECT s.id, s.name, s.unit, s.code FROM stock_items s WHERE s.merchant_id=$1 AND NOT s.archived ORDER BY s.id`,
		[]any{merchantID}, func(r pgx.Rows) error {
			var id int64
			var code string
			it := &item{}
			if err := r.Scan(&id, &it.name, &it.base, &code); err != nil {
				return err
			}
			items[id] = it
			if k := invoiceKey(it.name); byName[k] == 0 {
				byName[k] = id
			}
			if code != "" {
				byCode[strings.ToLower(code)] = id
			}
			return nil
		}); err != nil {
		return nil, err
	}
	type coded struct {
		item int64
		unit *int64
	}
	byBarcode := map[string]coded{}
	if err := rowsEach(ctx, q, `SELECT b.code, b.stock_item_id, b.unit_id FROM stock_barcodes b JOIN stock_items s ON s.id = b.stock_item_id
		WHERE b.merchant_id=$1 AND NOT s.archived`, []any{merchantID}, func(r pgx.Rows) error {
		var c string
		var x coded
		if err := r.Scan(&c, &x.item, &x.unit); err != nil {
			return err
		}
		byBarcode[c] = x
		return nil
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, q, `SELECT u.id, u.stock_item_id, u.name, u.factor FROM stock_units u JOIN stock_items s ON s.id = u.stock_item_id
		WHERE s.merchant_id=$1 AND NOT s.archived ORDER BY u.sort, u.id`, []any{merchantID}, func(r pgx.Rows) error {
		var id, sid int64
		var u unit
		if err := r.Scan(&id, &sid, &u.name, &u.factor); err != nil {
			return err
		}
		u.id = &id
		if it := items[sid]; it != nil {
			it.units = append(it.units, u)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	var sup int64
	if supplierID != nil {
		sup = *supplierID
	}
	out := make([]InvoiceLine, 0, len(lines))
	for _, l := range lines {
		name := strings.TrimSpace(l.Name)
		if utf8.RuneCountInString(name) > invoiceNameMax {
			name = string([]rune(name)[:invoiceNameMax])
		}
		x := InvoiceLine{Name: name, UnitText: strings.TrimSpace(l.Unit)}
		if n, ok := decimalOf(l.Qty, stock.Milli); ok {
			x.UnitQty = n
		}
		if p, ok := decimalOf(l.Price, 100); ok {
			x.Price = &p
		}
		if a, ok := decimalOf(l.Amount, 100); ok {
			x.Amount = &a
			if x.Price == nil && x.UnitQty > 0 {
				p := stock.MulDiv(a, stock.Milli, x.UnitQty)
				x.Price = &p
			}
		}
		key := invoiceKey(name)
		remembered := false
		if key != "" {
			// the name as it was taken before, in the unit this row is written
			// in first. Its unit is this row's only when it was kept for the
			// same unit and one of that is one of it: a row has no room for
			// "1 kg is 1000 g", so anything else leaves the unit to be found
			// by its name below, or picked by hand (review 5b80f72 B07-3)
			var sid, ratio int64
			var uid *int64
			var uk string
			err := q.QueryRow(ctx, `SELECT stock_item_id, unit_id, ratio, unit_key FROM stock_vendor_names n
				WHERE merchant_id=$1 AND name_key=$2 AND EXISTS (SELECT 1 FROM stock_items s WHERE s.id = n.stock_item_id AND NOT s.archived)
				ORDER BY (supplier_key = $3) DESC, (unit_key = $4) DESC, used_at DESC LIMIT 1`, merchantID, key, sup, unitKey(x.UnitText)).
				Scan(&sid, &uid, &ratio, &uk)
			if err == nil {
				x.StockItemID, x.Match = sid, "remembered"
				if uk == unitKey(x.UnitText) && ratio == stock.Milli {
					x.UnitID, x.UnitSure, remembered = uid, true, true
				}
			} else if !isNoRows(err) {
				return nil, err
			}
		}
		if x.StockItemID == 0 && key != "" {
			if id := byName[key]; id != 0 {
				x.StockItemID, x.Match = id, "name"
			}
		}
		if x.StockItemID == 0 && key != "" {
			if id := byCode[key]; id != 0 {
				x.StockItemID, x.Match = id, "code"
			} else if c, ok := byBarcode[name]; ok {
				x.StockItemID, x.Match = c.item, "barcode"
				if c.unit != nil && x.UnitText == "" {
					// a packing unit's barcode: so many of that unit
					x.UnitID, x.UnitSure, remembered = c.unit, true, true
				}
			}
		}
		if it := items[x.StockItemID]; it != nil && !remembered {
			// the unit of the name written: the base unit or a packing unit
			x.UnitID, x.UnitSure = nil, false
			w := strings.ToLower(x.UnitText)
			switch {
			case w != "" && strings.ToLower(it.base) == w:
				x.UnitSure = true
			default:
				for _, u := range it.units {
					if w != "" && strings.ToLower(u.name) == w {
						x.UnitID, x.UnitSure = u.id, true
						break
					}
				}
			}
		}
		out = append(out, x)
	}
	return out, nil
}

// rememberInvoiceNames keeps, for each line of a receipt with a name on the
// note, the stock item, unit and how many of it one of the note's unit is
// (§6.3, §6.4), for the supplier: the next note of the same name and unit
// is taken as it without asking. Said again, it is said for the next time.
func rememberInvoiceNames(ctx context.Context, tx pgx.Tx, merchantID int64, supplierID *int64, lines []docLine, actor Actor) error {
	var sup int64
	if supplierID != nil {
		sup = *supplierID
	}
	for _, l := range lines {
		key := invoiceKey(l.invoiceName)
		if key == "" {
			continue
		}
		ratio := l.ratio
		if ratio <= 0 {
			ratio = stock.Milli
		}
		if _, err := tx.Exec(ctx, `INSERT INTO stock_vendor_names (merchant_id, supplier_key, name_key, unit_key, name, unit_text,
				stock_item_id, unit_id, ratio, confirmed_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT (merchant_id, supplier_key, name_key, unit_key) DO UPDATE
			SET name=EXCLUDED.name, unit_text=EXCLUDED.unit_text, stock_item_id=EXCLUDED.stock_item_id, unit_id=EXCLUDED.unit_id,
				ratio=EXCLUDED.ratio, uses=stock_vendor_names.uses + 1, used_at=now()`,
			merchantID, sup, key, unitKey(l.noteUnit), l.invoiceName, l.noteUnit, l.item, l.unitID, ratio, nullID(actor.ID)); err != nil {
			return err
		}
	}
	return nil
}
