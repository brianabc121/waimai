package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/stock"
)

// Receipts (docs/INVENTORY_DESIGN.md §9.3): goods taken in directly
// (直接入库: the market, a supplier that just came, what the owner bought)
// or against a purchase order (按订货单收: what came of each line, something
// else instead, refused at the door), with the delivery note's photos, a
// line of fees, a mark on a price above the last; from a supplier, what the
// store owes it is booked (supplier_bill, BALANCE_CHECK.md W38). Within 7
// days a stock manager may correct one (更正): the old one goes back out at
// what it came in at, its bill is reversed, the correction comes in as a
// receipt of its own; the old one is never changed but for its status.

// ReceiptLineInput is one line of a receipt: so many of a unit (UnitQty
// thousandths of it: 12 boxes is 12000; no UnitID is the base unit) at
// Price cents for one of the unit, or Amount for the line. Against an
// order, OrderLine is the line it fills (another stock item than ordered is
// something else instead) and a line with no price and no amount is at the
// order's price; Rejected is how many were refused at the door (not taken
// in, thousandths of the unit).
type ReceiptLineInput struct {
	StockItemID int64  `json:"stock_item_id"`
	UnitID      *int64 `json:"unit_id"`
	UnitQty     int64  `json:"unit_qty"`
	Price       int64  `json:"price"`
	Amount      *int64 `json:"amount"`
	OrderLine   *int64 `json:"order_line"`
	Rejected    int64  `json:"rejected"`
	// a stock item kept by its expiry (§13): the expiry on the goods, or the
	// day they were made (+ its shelf days); neither: today + its shelf days
	ExpiresOn string `json:"expires_on"`
	MadeOn    string `json:"made_on"`
	// the line's name on the delivery note (as read off its photo, §9.3):
	// remembered against the stock item and unit it was taken in as
	InvoiceName string `json:"invoice_name"`
	// against an order (docs/INVENTORY_FORM_DESIGN.md §5): how much less
	// came than was still to come (少送, thousandths of the unit), apart from
	// what was refused; why it was refused and its photos (the workbench
	// must show one)
	Short        int64   `json:"short"`
	RejectReason string  `json:"reject_reason"`
	PhotoIDs     []int64 `json:"photo_ids"`
	// given for nothing (送的, §6): at ₱0, the only way a line is (KC16)
	Gift bool `json:"gift"`
	// a line of a note read (docs/INVOICE_SCAN_DESIGN.md §6.4): the unit
	// written on the note and how many (thousandths) of UnitID one of it
	// is, remembered with InvoiceName for the next note
	NoteUnit string `json:"note_unit"`
	Ratio    int64  `json:"ratio"`
}

type ReceiptInput struct {
	SupplierName string             `json:"supplier_name"`
	SupplierID   *int64             `json:"supplier_id"`
	OrderID      *int64             `json:"order_id"`
	Fee          int64              `json:"fee"`
	Note         string             `json:"note"`
	PhotoIDs     []int64            `json:"photo_ids"`
	Lines        []ReceiptLineInput `json:"lines"`
	// paid on the spot (现结, 进货付款): from the drawer, by transfer or by
	// the owner, all or part of it
	Pay *ReceiptPay `json:"pay"`
	// what a staff purchase bought (一并入库, §9.7): no supplier, no bill
	StaffRequestID *int64 `json:"staff_request_id"`
	// what is still to come of the order will not come (不要了, §5): the
	// order is closed once this is taken in
	CloseOrder bool `json:"close_order"`
	// the template it was made from (§13, goods in without an order)
	TemplateID *int64 `json:"template_id"`
	// the supplier note it was read off (docs/INVOICE_SCAN_DESIGN.md): its
	// number as on the note; a whole-note discount (negative) or tax added
	// below the lines (positive), shared into the lines (KC17); another note
	// of a number taken in already, said by an owner or manager (Q5, W54)
	NoteID *int64 `json:"note_id"`
	NoteNo string `json:"note_no"`
	Adjust int64  `json:"adjust"`
	DupOK  bool   `json:"dup_ok"`
	// lines of the note not taken in, there being no stock item for them
	// yet (这行不入库, §6.3): whoever manages stock is told to make them
	Skipped []string `json:"skipped"`
}

// books is the hash of what this receipt (fix: the one it corrects) does to
// the books: its prices, fees and lines, not its photos, note, payment and
// template, nor what is remembered off a supplier's note (sentBooks).
func (in ReceiptInput) books(fix *int64) []byte {
	ls := slices.Clone(in.Lines)
	for i := range ls {
		ls[i].PhotoIDs, ls[i].InvoiceName, ls[i].NoteUnit, ls[i].Ratio = nil, "", "", 0
	}
	return sentBooks([]any{in.SupplierName, in.SupplierID, in.OrderID, in.Fee, in.StaffRequestID, in.CloseOrder, in.Adjust, fix}, ls)
}

// ReceiptPay is what was paid for a receipt when it came.
type ReceiptPay struct {
	Way    string `json:"way"`
	Amount int64  `json:"amount"`
	Ref    string `json:"ref"`
	// the receipt of the money (a workbench person paying from the drawer
	// must show one, docs/INVENTORY_FORM_DESIGN.md §6)
	PhotoIDs []int64 `json:"photo_ids"`
}

// StockDoc is a document of the store's stock: a receipt, an opening, a
// purchase order, a return to a supplier.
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
	// from a supplier (Market: the built-in 菜市场 / 零买)
	SupplierID *int64 `json:"supplier_id,omitempty"`
	Market     bool   `json:"market,omitempty"`
	// a receipt of an order
	OrderID *int64 `json:"order_id,omitempty"`
	OrderNo string `json:"order_no,omitempty"`
	// a correction: the receipt it took the place of; a corrected receipt:
	// the one that took its place
	Corrects    *int64 `json:"corrects,omitempty"`
	CorrectsNo  string `json:"corrects_no,omitempty"`
	CorrectedNo string `json:"corrected_no,omitempty"`
	// the fees of a receipt (nil without inventory.cost)
	Fee *int64 `json:"fee,omitempty"`
	// an order: the day it should come; when it was sent
	DeliverOn *string    `json:"deliver_on,omitempty"`
	SentAt    *time.Time `json:"sent_at,omitempty"`
	Photos    []int64    `json:"photos,omitempty"`
	// a receipt may be corrected until then
	FixUntil *time.Time `json:"fix_until,omitempty"`
	// what a staff purchase bought (一并入库); paid on the spot when it came
	// (money moves not undone, costs only)
	StaffRequestID *int64 `json:"staff_request_id,omitempty"`
	Paid           *int64 `json:"paid,omitempty"`
	// a receipt (docs/INVENTORY_FORM_DESIGN.md §7): paid on the spot how
	// (cash from the drawer, bank, the owner's pocket), by whom, with the
	// photos of the money's receipt; for a month's supplier the day it falls
	// due; when what was off was looked at and by whom; its order still waits
	// for the rest
	PayWay    string     `json:"pay_way,omitempty"`
	PayBy     string     `json:"pay_by,omitempty"`
	PayPhotos []int64    `json:"pay_photos,omitempty"`
	DueOn     string     `json:"due_on,omitempty"`
	SeenAt    *time.Time `json:"seen_at,omitempty"`
	SeenBy    string     `json:"seen_by,omitempty"`
	OrderOpen bool       `json:"order_open,omitempty"`
	// the template it was made from (docs/INVENTORY_FORM_DESIGN.md §13)
	TemplateID *int64 `json:"template_id,omitempty"`
	// read off a supplier note: its number; what was shared into the lines
	// (costs only, KC17); said to be another note of a number taken in
	NoteID  *int64 `json:"note_id,omitempty"`
	NoteNo  string `json:"note_no,omitempty"`
	Adjust  *int64 `json:"adjust,omitempty"`
	DupBy   string `json:"dup_by,omitempty"`
	payMove *int64
}

type StockDocLine struct {
	ID          int64  `json:"id,omitempty"`
	StockItemID int64  `json:"stock_item_id"`
	Name        string `json:"name"`
	Unit        string `json:"unit"`
	UnitID      *int64 `json:"unit_id,omitempty"`
	UnitName    string `json:"unit_name"`
	UnitQty     int64  `json:"unit_qty"`
	Qty         int64  `json:"qty"`
	Amount      *int64 `json:"amount"`
	// a receipt line of an order line; what was ordered when something else
	// came; refused at the door (base thousandths)
	OrderLine  *int64 `json:"order_line,omitempty"`
	SubFor     *int64 `json:"sub_for,omitempty"`
	SubForName string `json:"sub_for_name,omitempty"`
	Rejected   int64  `json:"rejected,omitempty"`
	// OrderUnitID is the unit the order line it fills was ordered in: what
	// a line that came as something else goes back to when the correction
	// unticks it (the page has no order open then, and fell back on the
	// item's buying unit: 24 瓶 ordered became 24 箱, review 21f1e0c
	// F05a+F05b-6). 0: the item's base unit; left out when the line fills
	// no order line (24 bottles ordered in bottles, the base unit, became
	// 24 cases the same way, review d70f746 B04…B08-3)
	OrderUnitID *int64 `json:"order_unit_id,omitempty"`
	// the price of one of the unit; more than the last price by so many
	// percent; what a supplier took a returned line back at (costs only)
	Price   *int64 `json:"price,omitempty"`
	PriceUp *int   `json:"price_up,omitempty"`
	Bill    *int64 `json:"bill,omitempty"`
	Reason  string `json:"reason,omitempty"`
	// an order line: what came of it so far (base thousandths); Subbed:
	// something else came instead
	Received *int64 `json:"received,omitempty"`
	Subbed   bool   `json:"subbed,omitempty"`
	// the expiry written on a receipt line; a write-off line's batch
	ExpiresOn string `json:"expires_on,omitempty"`
	BatchID   *int64 `json:"batch_id,omitempty"`
	// a transfer line: what the other store took in (base thousandths) and
	// at what (costs only)
	Got       *int64 `json:"got,omitempty"`
	GotAmount *int64 `json:"got_amount,omitempty"`
	// a receipt line: its name on the delivery note
	InvoiceName string `json:"invoice_name,omitempty"`
	// a receipt line against an order: how much less came (base
	// thousandths), why what was refused was refused, its photos; goods
	// given for nothing (docs/INVENTORY_FORM_DESIGN.md §5, §6)
	Short        int64   `json:"short,omitempty"`
	RejectReason string  `json:"reject_reason,omitempty"`
	Photos       []int64 `json:"photos,omitempty"`
	Gift         bool    `json:"gift,omitempty"`
	// what the line got of its note's discount or tax, in Amount (costs only)
	Alloc *int64 `json:"alloc,omitempty"`
	// an order line with no price (0): whoever takes it in writes the one
	// on the delivery note (the workbench sees no prices)
	NoPrice bool `json:"no_price,omitempty"`
}

var docPrefix = map[string]string{"receive": "RK", "opening": "QC", "count": "PD", "waste": "BS", "order": "DH", "return": "TG", "make": "SC", "transfer": "DB"}

func docNo(kind string, seq int) string {
	return fmt.Sprintf("%s-%04d", docPrefix[kind], seq)
}

const (
	receiptLinesMax = 100
	receiptPhotoMax = 3
	// a receipt may be corrected for this long (§9.3)
	receiptFixDays = 7
)

var (
	errFixLate = Err(http.StatusConflict, "STOCK_FIX_LATE", "a receipt can be corrected within 7 days of taking the goods in")
	// a receipt photo of money paid from the drawer on the workbench
	errPayPhoto = Err(http.StatusUnprocessableEntity, "PAY_PHOTO", "take a photo of the receipt of the money")
	// on the workbench, what came wrong is shown (§5, Q5)
	errNotePhoto   = Err(http.StatusUnprocessableEntity, "NOTE_PHOTO", "something is off: take a photo of the delivery note")
	errRejectPhoto = Err(http.StatusUnprocessableEntity, "REJECT_PHOTO", "take a photo of what was refused")
)

// rejectReasonMax is how long the store's reason for refusing goods is.
const rejectReasonMax = 40

// errPriceRequired: a line taken in at nothing that is not marked given for
// nothing (KC16, docs/INVENTORY_FORM_DESIGN.md §6, Q2).
func errPriceRequired(line int) error {
	return ErrD(http.StatusUnprocessableEntity, "PRICE_REQUIRED", "write the price or the amount on the delivery note; goods given for nothing are marked so",
		map[string]any{"line": line})
}

// errAmountBig: a line's price or amount beyond what any delivery costs,
// a slip of the hand (a barcode scanned into the price, review 5b80f72
// B07-16) that would stand as a receipt and a debt of that size.
func errAmountBig(line int) error {
	return ErrD(http.StatusUnprocessableEntity, "STOCK_AMOUNT_BIG", "a price or an amount this large is a slip: look at the line again",
		map[string]any{"line": line, "n": line + 1})
}

// stockPayLimit is how much a workbench person may pay a supplier from the
// drawer at a time when taking its goods in (nil: may not).
func stockPayLimit(u *User, branchID int64) *int64 {
	if u == nil || u.Entry != EntryWork {
		return nil
	}
	for _, r := range u.Roles {
		if r.BranchID == branchID && r.Role == "staff" && slices.Contains(r.StockActs, "receive") {
			return r.StockPayLimit
		}
	}
	return nil
}

// docLine is a line of goods coming in: so many of a unit as written, in
// base units, and what it cost; of an order line, with what was refused.
type docLine struct {
	item      int64
	unitID    *int64
	unitName  string
	unitQty   int64
	qty, amt  int64
	orderLine *int64
	subFor    *int64
	rejected  int64
	price     *int64
	priceUp   *int
	// the expiry of goods of a stock item kept by it (nil: not known)
	expires *string
	// its name on the delivery note; the unit written there and how many
	// (thousandths) of the line's unit one of it is (remembered, §6.4)
	invoiceName string
	noteUnit    string
	ratio       int64
	// what it got of the note's whole-note discount or tax (KC17), in amt
	alloc int64
	// less than was still to come, why refused, its photos; given for nothing
	short        int64
	rejectReason *string
	photos       []int64
	gift         bool
	// base thousandths in one of the unit
	factor int64
}

// docHead is what a document of goods coming in says besides its lines.
type docHead struct {
	kind, supplierName, note string
	supplierID, orderID      *int64
	corrects                 *int64
	fee                      int64
	key                      *string
	// what was sent under the key (stockDocSent)
	sent, books []byte
	// the lines' photos were taken by this person (nil: anyone's)
	photoBy *int64
	// the supplier note it was read off
	paper noteIn
}

// postDoc writes a document of goods coming in (a receipt, the opening
// stock) with its next number in the store, and the moves: each line in at
// its cost, the last price set, a book below zero made good with a cost
// adjustment (KC-S3). A line all refused at the door moves nothing.
func postDoc(ctx context.Context, tx pgx.Tx, branchID int64, h docHead, lines []docLine, actor Actor) (int64, string, error) {
	seq, err := nextDocSeq(ctx, tx, branchID, h.kind)
	if err != nil {
		return 0, "", err
	}
	var total int64
	ids := make([]int64, len(lines))
	for i, l := range lines {
		total += l.amt
		ids[i] = l.item
	}
	var docID int64
	if err := tx.QueryRow(ctx, `INSERT INTO stock_docs (branch_id, kind, seq, supplier_name, note, total, idem, created_by, supplier_id,
		order_id, corrects, fee, note_id, note_no, note_key, dup_by, adjust, idem_hash, idem_books)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)
		RETURNING id`, branchID, h.kind, seq, h.supplierName, h.note, total, h.key, nullID(actor.ID), h.supplierID, h.orderID, h.corrects, h.fee,
		h.paper.id, h.paper.no, h.paper.key, h.paper.dupBy, h.paper.adjust, h.sent, h.books).Scan(&docID); err != nil {
		return 0, "", err
	}
	levels, err := lockLevels(ctx, tx, branchID, ids)
	if err != nil {
		return 0, "", err
	}
	user := moveUser(actor)
	no := docNo(h.kind, seq)
	for i, l := range lines {
		var lineID int64
		if err := tx.QueryRow(ctx, `INSERT INTO stock_doc_lines (doc_id, stock_item_id, unit_id, unit_name, unit_qty, qty, amount, sort,
			order_line, sub_for, rejected, price, price_up, expires_on, invoice_name, short, reject_reason, gift, alloc)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,NULLIF($15, ''),$16,$17,$18,$19) RETURNING id`,
			docID, l.item, l.unitID, l.unitName, l.unitQty, l.qty, l.amt, i, l.orderLine, l.subFor, l.rejected, l.price, l.priceUp,
			l.expires, l.invoiceName, l.short, l.rejectReason, l.gift, l.alloc).Scan(&lineID); err != nil {
			return 0, "", err
		}
		if len(l.photos) > 0 {
			tag, err := tx.Exec(ctx, `UPDATE stock_photos SET doc_id=$1, doc_line_id=$2 WHERE id = ANY($3) AND branch_id=$4
				AND doc_id IS NULL AND move_id IS NULL AND request_id IS NULL AND ($5::bigint IS NULL OR created_by=$5)`, docID, lineID, l.photos, branchID, h.photoBy)
			if err != nil {
				return 0, "", err
			}
			if tag.RowsAffected() != int64(len(l.photos)) {
				return 0, "", ErrValidation("no such photo")
			}
		}
		if l.qty == 0 {
			continue
		}
		lv := levels[l.item]
		var adj int64
		// goods given for nothing are no purchase: the last price stays (KC16)
		lv.Level, adj = stock.In(lv.Level, l.qty, l.amt, !l.gift)
		levels[l.item] = lv
		doc := docID
		if err := postMove(ctx, tx, stockMove{branch: branchID, item: l.item, kind: "receive", qty: l.qty, amount: l.amt,
			docID: &doc, userID: user, note: no, expires: l.expires, gift: l.gift}); err != nil {
			return 0, "", err
		}
		if adj != 0 {
			if err := postMove(ctx, tx, stockMove{branch: branchID, item: l.item, kind: "cost_adjust", amount: adj,
				docID: &doc, userID: user, note: no}); err != nil {
				return 0, "", err
			}
		}
	}
	return docID, no, nil
}

// PostReceipt takes goods in. The same idempotency key gives back the same
// receipt.
func (a *App) PostReceipt(ctx context.Context, u *User, branchID int64, in ReceiptInput, idemKey string, actor Actor) (*StockDoc, error) {
	return a.receive(ctx, u, branchID, nil, in, idemKey, actor)
}

// CorrectReceipt corrects a receipt (更正, inventory.manage) within 7 days:
// in is the receipt as it should have been.
func (a *App) CorrectReceipt(ctx context.Context, u *User, branchID, id int64, in ReceiptInput, idemKey string, actor Actor) (*StockDoc, error) {
	return a.receive(ctx, u, branchID, &id, in, idemKey, actor)
}

// orderLine is a line of a purchase order, for the receipts against it.
type orderLine struct {
	item, factor int64
	unitID       *int64
	price        *int64
}

func (a *App) receive(ctx context.Context, u *User, branchID int64, fix *int64, in ReceiptInput, idemKey string, actor Actor) (*StockDoc, error) {
	// what was sent, and of which receipt it is the correction (stockDocSent)
	sent, goods := hashJSON([]any{in, fix}), sentGoods{supplier: ptrOr(in.SupplierID), supplierName: in.SupplierName, books: in.books(fix)}
	for _, l := range in.Lines {
		goods.add(l.StockItemID, l.UnitID, l.UnitQty)
	}
	in.SupplierName = strings.TrimSpace(in.SupplierName)
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.SupplierName) > 60 || utf8.RuneCountInString(in.Note) > 300 {
		return nil, ErrValidation("the supplier is up to 60 characters and the note up to 300")
	}
	if len(in.Lines) == 0 || len(in.Lines) > receiptLinesMax {
		return nil, ErrValidation("a receipt has 1 to 100 lines")
	}
	if in.Fee < 0 || in.Fee > 1_000_000_000 {
		return nil, ErrValidation("the fees are from 0")
	}
	if len(in.PhotoIDs) > receiptPhotoMax {
		return nil, ErrValidation("up to 3 photos")
	}
	if len(in.Skipped) > receiptLinesMax || (len(in.Skipped) > 0 && (in.NoteID == nil || fix != nil)) {
		return nil, ErrValidation("the lines left out are a note's, up to 100")
	}
	for i, x := range in.Skipped {
		if in.Skipped[i] = strings.TrimSpace(x); in.Skipped[i] == "" || utf8.RuneCountInString(in.Skipped[i]) > 80 {
			return nil, ErrValidation("a line left out is named, up to 80 characters")
		}
	}
	// a workbench person ticked may pay from the drawer, up to a line (§6, Q3)
	var staffLimit *int64
	if in.Pay != nil && in.Pay.Amount != 0 {
		if fix != nil {
			return nil, ErrValidation("a correction pays nothing: pay in the supplier's book")
		}
		if !mayPaySuppliers(u, branchID) {
			if staffLimit = stockPayLimit(u, branchID); staffLimit == nil {
				return nil, errNoPurchasePerm
			}
			if in.Pay.Way != "cash" {
				return nil, ErrValidation("on the workbench a supplier is paid from the drawer")
			}
			if len(in.Pay.PhotoIDs) == 0 {
				return nil, errPayPhoto
			}
		}
	}
	if in.Pay != nil && len(in.Pay.PhotoIDs) > receiptPhotoMax {
		return nil, ErrValidation("up to 3 photos")
	}
	// on the workbench the photos must show what came wrong (§5, Q5)
	work := u != nil && u.Entry == EntryWork
	if in.StaffRequestID != nil && (in.SupplierID != nil || in.OrderID != nil || in.Pay != nil) {
		return nil, ErrValidation("what a staff purchase bought has no supplier: the money is the purchase's")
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
		var err error
		if docID, err = stockDocSent(ctx, tx, key, sent, goods); err != nil || docID != 0 {
			return err
		}
		// the receipt corrected: still standing, within 7 days
		var old struct {
			seq                 int
			status              string
			at                  time.Time
			sup, ord, jour, req *int64
			total, fee          int64
		}
		if fix != nil {
			var kind string
			err := tx.QueryRow(ctx, `SELECT kind, seq, status, created_at, supplier_id, order_id, journal_id, staff_request_id, total, fee
				FROM stock_docs WHERE id=$1 AND branch_id=$2 FOR UPDATE`, *fix, branchID).
				Scan(&kind, &old.seq, &old.status, &old.at, &old.sup, &old.ord, &old.jour, &old.req, &old.total, &old.fee)
			if isNoRows(err) || (err == nil && kind != "receive") {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			if old.status != "posted" {
				return ErrInvalidState("this receipt was corrected already")
			}
			if time.Since(old.at) > receiptFixDays*24*time.Hour {
				return errFixLate
			}
			if in.OrderID == nil {
				in.OrderID = old.ord
			}
			if in.StaffRequestID == nil && in.SupplierID == nil {
				in.StaffRequestID = old.req
			}
		}
		// what a staff purchase bought: the store's, approved, taken in once
		if in.StaffRequestID != nil {
			var kind, status, vendor string
			var no int
			var asker int64
			err := tx.QueryRow(ctx, `SELECT kind, status, no, COALESCE(detail->'purchase'->>'vendor', ''), user_id FROM staff_requests
				WHERE id=$1 AND branch_id=$2`, *in.StaffRequestID, branchID).Scan(&kind, &status, &no, &vendor, &asker)
			// on the workbench only what one bought oneself
			mine := u == nil || u.Entry != EntryWork || asker == u.ID
			if isNoRows(err) || err == nil && (kind != "purchase" || status != "approved" || !mine) {
				return ErrValidation("no such purchase approved")
			} else if err != nil {
				return err
			}
			var taken bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_docs WHERE staff_request_id=$1 AND status='posted'
				AND id IS DISTINCT FROM $2)`, *in.StaffRequestID, fix).Scan(&taken); err != nil {
				return err
			}
			if taken {
				return Err(http.StatusConflict, "PURCHASE_TAKEN_IN", "what this purchase bought was taken in already")
			}
			in.SupplierName = strings.TrimSpace(requestNo("purchase", no) + " " + vendor)
		}
		// the order it is against: its supplier, its lines
		lines := map[int64]orderLine{}
		if in.OrderID != nil {
			var kind, status string
			var sup *int64
			err := tx.QueryRow(ctx, `SELECT kind, status, supplier_id FROM stock_docs WHERE id=$1 AND branch_id=$2 FOR UPDATE`,
				*in.OrderID, branchID).Scan(&kind, &status, &sup)
			if isNoRows(err) || (err == nil && kind != "order") {
				return ErrValidation("no such order")
			} else if err != nil {
				return err
			}
			if status == "voided" || status == "closed" && fix == nil || status == "done" && fix == nil {
				return ErrInvalidState("this order is not waiting for goods")
			}
			in.SupplierID = sup
			if err := rowsEach(ctx, tx, `SELECT l.id, l.stock_item_id, l.unit_id, COALESCE(u.factor, 1000), l.price FROM stock_doc_lines l
				LEFT JOIN stock_units u ON u.id = l.unit_id WHERE l.doc_id=$1`, []any{*in.OrderID}, func(r pgx.Rows) error {
				var id int64
				var ol orderLine
				if err := r.Scan(&id, &ol.item, &ol.unitID, &ol.factor, &ol.price); err != nil {
					return err
				}
				lines[id] = ol
				return nil
			}); err != nil {
				return err
			}
		}
		if in.SupplierID != nil {
			s, err := supplierOf(ctx, tx, branchID, *in.SupplierID)
			if err != nil {
				return err
			}
			in.SupplierName = s.Name
		} else if in.Pay != nil && in.Pay.Amount != 0 {
			return ErrValidation("pick the supplier that was paid")
		}
		// the supplier note it was read off: taken in once (Q5, W54)
		nt, err := receiptNote(ctx, tx, u, branchID, fix, in)
		if err != nil {
			return err
		}
		dl := make([]docLine, len(in.Lines))
		// something came wrong against the order: less, refused, something
		// else, at another price (§5)
		off := false
		for i, x := range in.Lines {
			if x.UnitQty < 0 || x.UnitQty > 1_000_000_000 || x.Rejected < 0 || x.Rejected > 1_000_000_000 || x.Price < 0 ||
				(x.Amount != nil && *x.Amount < 0) || x.Short < 0 || x.Short > 1_000_000_000 {
				return ErrValidation("every line needs how many and a price from 0")
			}
			if x.Price > moneyMax || x.Amount != nil && *x.Amount > moneyMax {
				return errAmountBig(i)
			}
			x.RejectReason = strings.TrimSpace(x.RejectReason)
			if utf8.RuneCountInString(x.RejectReason) > rejectReasonMax || len(x.PhotoIDs) > receiptPhotoMax {
				return ErrValidation("why goods were refused is up to 40 characters, with up to 3 photos")
			}
			var factor int64 = stock.Milli
			var unit string
			if err := tx.QueryRow(ctx, `SELECT unit FROM stock_items WHERE id=$1 AND merchant_id=$2 AND NOT archived`,
				x.StockItemID, mid).Scan(&unit); err != nil {
				if isNoRows(err) {
					return ErrValidation("no such stock item")
				}
				return err
			}
			x.InvoiceName = strings.TrimSpace(x.InvoiceName)
			if utf8.RuneCountInString(x.InvoiceName) > invoiceNameMax {
				return ErrValidation("a name on the delivery note is up to 80 characters")
			}
			x.NoteUnit = strings.TrimSpace(x.NoteUnit)
			if utf8.RuneCountInString(x.NoteUnit) > 20 || x.Ratio < 0 || x.Ratio > 1_000_000_000 {
				return ErrValidation("a unit on the note is up to 20 characters, at 0 to a million of the line's unit")
			}
			l := docLine{item: x.StockItemID, unitID: x.UnitID, unitName: unit, unitQty: x.UnitQty, invoiceName: x.InvoiceName,
				noteUnit: x.NoteUnit, ratio: x.Ratio}
			if l.expires, err = expiryOf(ctx, tx, branchID, x.StockItemID, x.ExpiresOn, x.MadeOn, time.Now()); err != nil {
				return err
			}
			if x.UnitID != nil {
				err := tx.QueryRow(ctx, `SELECT name, factor FROM stock_units WHERE id=$1 AND stock_item_id=$2`, *x.UnitID, x.StockItemID).
					Scan(&l.unitName, &factor)
				if isNoRows(err) {
					return ErrValidation("no such unit")
				} else if err != nil {
					return err
				}
			}
			price := x.Price
			// the order's price of one of the unit taken in, when it is what was ordered
			var atOrder *int64
			if x.OrderLine != nil {
				ol, ok := lines[*x.OrderLine]
				if !ok {
					return ErrValidation("no such line of the order")
				}
				line := *x.OrderLine
				l.orderLine = &line
				if ol.item != x.StockItemID {
					item := ol.item
					l.subFor = &item
				} else if x.Price == 0 && x.Amount == nil && ol.price != nil {
					// at the order's price, in the unit taken in
					price = stock.MulDiv(*ol.price, factor, ol.factor)
				}
				if ol.item == x.StockItemID && ol.price != nil && *ol.price > 0 {
					p := stock.MulDiv(*ol.price, factor, ol.factor)
					atOrder = &p
				}
			} else if x.Short != 0 || x.Rejected != 0 {
				return ErrValidation("only goods of an order come short or are refused at the door")
			}
			l.factor = factor
			l.qty = stock.MulDiv(x.UnitQty, factor, stock.Milli)
			l.rejected = stock.MulDiv(x.Rejected, factor, stock.Milli)
			if l.subFor == nil {
				l.short = stock.MulDiv(x.Short, factor, stock.Milli)
			} else if x.Short != 0 {
				return ErrValidation("something else came: nothing of it came short")
			}
			if l.rejected > 0 && x.RejectReason != "" {
				r := x.RejectReason
				l.rejectReason = &r
			}
			l.photos = x.PhotoIDs
			l.amt = stock.MulDiv(x.UnitQty, price, stock.Milli)
			if x.Amount != nil {
				l.amt = *x.Amount
			} else {
				p := price
				l.price = &p
			}
			if x.Gift {
				// given for nothing: at ₱0 and said so (KC16)
				if x.Price != 0 || x.Amount != nil && *x.Amount != 0 {
					return ErrValidation("goods given for nothing are at 0")
				}
				var zero int64
				l.amt, l.price, l.gift = 0, &zero, true
			}
			// against an order a line may say only that none came, or all was refused
			if l.qty <= 0 && (l.orderLine == nil || l.rejected <= 0 && l.short <= 0) {
				return ErrValidation("every line needs how many")
			}
			if l.qty == 0 && l.amt != 0 {
				return ErrValidation("a line all refused costs nothing")
			}
			if l.amt > moneyMax {
				return errAmountBig(i)
			}
			if l.qty > 0 && l.amt <= 0 && !l.gift {
				return errPriceRequired(i)
			}
			if l.short > 0 || l.rejected > 0 || l.subFor != nil || atOrder != nil && !l.gift && l.amt != stock.MulDiv(x.UnitQty, *atOrder, stock.Milli) {
				off = true
			}
			if work && l.rejected > 0 && len(l.photos) == 0 {
				return errRejectPhoto
			}
			dl[i] = l
		}
		if work && off && fix == nil && len(in.PhotoIDs) == 0 && nt.id == nil {
			return errNotePhoto
		}
		// the note's whole-note discount or tax added, into the lines (KC17)
		if err := spreadNote(nt.adjust, dl); err != nil {
			return err
		}
		// the old receipt goes back out at what it came in at, its bill reversed
		var oldNo string
		if fix != nil {
			oldNo = docNo("receive", old.seq)
			if err := receiveBack(ctx, tx, branchID, *fix, oldNo, actor); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE stock_docs SET status='voided', voided_at=now(), voided_by=$2 WHERE id=$1`,
				*fix, nullID(actor.ID)); err != nil {
				return err
			}
			if old.jour != nil {
				cur, err := branchCurrency(ctx, tx, branchID)
				if err != nil {
					return err
				}
				jid, err := postSupplier(ctx, tx, "supplier_reverse", reverseKey(branchID, oldNo), branchID, *old.sup, cur, acctPurchase,
					-(old.total + old.fee), actor, oldNo, *old.jour)
				if err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE stock_docs SET void_journal=$2 WHERE id=$1`, *fix, jid); err != nil {
					return err
				}
			}
		}
		// a price above the last by the store's line is marked
		ups, err := markPrices(ctx, tx, branchID, dl, fix != nil)
		if err != nil {
			return err
		}
		var no string
		var photoBy *int64
		if u != nil {
			photoBy = &u.ID
		}
		if docID, no, err = postDoc(ctx, tx, branchID, docHead{kind: "receive", supplierName: in.SupplierName, note: in.Note,
			supplierID: in.SupplierID, orderID: in.OrderID, corrects: fix, fee: in.Fee, key: key, sent: sent, books: goods.books,
			photoBy: photoBy, paper: nt}, dl, actor); err != nil {
			return err
		}
		if nt.id != nil && fix == nil {
			// the note is taken in; its pages are the receipt's photos
			if _, err := tx.Exec(ctx, `UPDATE stock_notes SET status='used', done_at=now() WHERE id=$1`, *nt.id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE stock_photos SET doc_id=$1 WHERE note_id=$2 AND doc_id IS NULL`, docID, *nt.id); err != nil {
				return err
			}
		}
		if fix == nil && in.OrderID == nil {
			if err := useTemplate(ctx, tx, branchID, docID, "receive", in.TemplateID, actor); err != nil {
				return err
			}
		}
		if in.SupplierID != nil {
			var total int64
			for _, l := range dl {
				total += l.amt
			}
			if err := billReceipt(ctx, tx, branchID, docID, *in.SupplierID, no, total+in.Fee, actor); err != nil {
				return err
			}
			// paid when it came: the bill first, then the money (KC15); from
			// the workbench, from the drawer, all of it, up to the line, for
			// a supplier paid on the spot (§6, Q3)
			if in.Pay != nil && in.Pay.Amount > 0 && staffLimit != nil {
				s, err := supplierOf(ctx, tx, branchID, *in.SupplierID)
				if err != nil {
					return err
				}
				if s.Terms != "cash" {
					return ErrValidation("only a supplier paid on the spot is paid when its goods come")
				}
				if in.Pay.Amount != total+in.Fee {
					return ErrD(http.StatusConflict, "PAY_NOT_TOTAL", "pay the whole of this receipt", map[string]any{"total": total + in.Fee})
				}
				if in.Pay.Amount > *staffLimit {
					return ErrD(http.StatusConflict, "PAY_OVER_LIMIT", "more than you may pay at a time: let the owner pay",
						map[string]any{"limit": *staffLimit})
				}
			}
			if in.Pay != nil && in.Pay.Amount > 0 {
				var pk *string
				if key != nil {
					k := *key + ":pay"
					pk = &k
				}
				doc := docID
				if _, err := supplierMoveTx(ctx, tx, u, branchID, SupplierMoveInput{SupplierID: *in.SupplierID, Kind: "pay",
					Amount: in.Pay.Amount, Way: in.Pay.Way, Ref: in.Pay.Ref, Docs: []int64{docID}, PhotoIDs: in.Pay.PhotoIDs}, &doc, pk,
					actor); err != nil {
					return err
				}
			}
		}
		if in.StaffRequestID != nil {
			if _, err := tx.Exec(ctx, `UPDATE stock_docs SET staff_request_id=$2 WHERE id=$1`, docID, *in.StaffRequestID); err != nil {
				return err
			}
		}
		if err := attachStockPhotos(ctx, tx, u, branchID, docID, in.PhotoIDs); err != nil {
			return err
		}
		if err := rememberInvoiceNames(ctx, tx, mid, in.SupplierID, dl, actor); err != nil {
			return err
		}
		orderOpen := false
		if in.OrderID != nil {
			if err := orderProgress(ctx, tx, *in.OrderID); err != nil {
				return err
			}
			// the rest will not come (不要了, §5): the order is closed
			if in.CloseOrder && fix == nil {
				if _, err := tx.Exec(ctx, `UPDATE stock_docs SET status='closed', voided_at=now() WHERE id=$1
					AND status IN ('sent', 'partial')`, *in.OrderID); err != nil {
					return err
				}
			}
			if err := tx.QueryRow(ctx, `SELECT status IN ('sent', 'partial') FROM stock_docs WHERE id=$1`, *in.OrderID).
				Scan(&orderOpen); err != nil {
				return err
			}
		}
		if fix != nil && old.ord != nil && (in.OrderID == nil || *old.ord != *in.OrderID) {
			if err := orderProgress(ctx, tx, *old.ord); err != nil {
				return err
			}
		}
		if fix == nil {
			// goods taken in: the checklist's 收货 is done
			if err := tickStockMarks(ctx, tx, branchID, "receive", "", "", docID, no, actor); err != nil {
				return err
			}
		}
		// what came wrong against the order is told to the owner and
		// whoever buys (§5)
		if fix == nil && in.OrderID != nil && off {
			if err := pushShort(ctx, tx, branchID, docID, no, in.SupplierName, *in.OrderID, orderOpen, dl); err != nil {
				return err
			}
		}
		// what the note had that the store has no stock item for (§6.3)
		if len(in.Skipped) > 0 {
			who, err := stockPeople(ctx, tx, branchID, PermInventoryManage)
			if err != nil {
				return err
			}
			if err := pushStock(ctx, tx, who, PushMessage{TitleKey: "sys.push.kc.note_left", BodyKey: "sys.push.kc.note_left_body",
				Args: []string{"no", no, "n", fmt.Sprint(len(in.Skipped)), "names", nameList(in.Skipped)},
				Tag:  fmt.Sprintf("stock-note-left-%d", docID), URL: "/merchant/stock"}); err != nil {
				return err
			}
		}
		if len(ups) > 0 {
			who, err := stockPeople(ctx, tx, branchID, PermInventoryCost, PermInventoryPurchase)
			if err != nil {
				return err
			}
			if err := pushStock(ctx, tx, who, PushMessage{TitleKey: "sys.push.kc.price", BodyKey: "sys.push.kc.price_body",
				Args: []string{"no", no, "names", nameList(ups)}, Tag: fmt.Sprintf("stock-price-%d", docID), URL: "/merchant/stock/receive"}); err != nil {
				return err
			}
		}
		return branchChanged(ctx, tx, branchID)
	})
	if err != nil {
		return nil, err
	}
	return a.StockDocOne(ctx, u, branchID, docID)
}

// pushShort tells the owner and whoever buys what came wrong against an
// order (docs/INVENTORY_FORM_DESIGN.md §5): of each line, how much came
// short (−), what was refused (✕) and why, what came in place of what (→);
// and whether the order still waits for the rest.
func pushShort(ctx context.Context, tx pgx.Tx, branchID, docID int64, no, supplier string, orderID int64, open bool, lines []docLine) error {
	var parts []string
	for _, l := range lines {
		if l.short == 0 && l.rejected == 0 && l.subFor == nil {
			continue
		}
		var name string
		if err := tx.QueryRow(ctx, `SELECT name FROM stock_items WHERE id=$1`, l.item).Scan(&name); err != nil {
			return err
		}
		f := max(l.factor, 1)
		in := func(q int64) string { return milliText(stock.MulDiv(q, stock.Milli, f)) + l.unitName }
		bits := []string{name}
		if l.subFor != nil {
			var was string
			if err := tx.QueryRow(ctx, `SELECT name FROM stock_items WHERE id=$1`, *l.subFor).Scan(&was); err != nil {
				return err
			}
			bits = []string{was, "→", name}
		}
		if l.short > 0 {
			bits = append(bits, "−"+in(l.short))
		}
		if l.rejected > 0 {
			r := "✕" + in(l.rejected)
			if l.rejectReason != nil && rejectReasonText(*l.rejectReason) != "" {
				r += " " + rejectReasonText(*l.rejectReason)
			}
			if len(l.photos) > 0 {
				r += " 📷"
			}
			bits = append(bits, r)
		}
		parts = append(parts, strings.Join(bits, " "))
	}
	if len(parts) == 0 {
		return nil
	}
	var seq int
	if err := tx.QueryRow(ctx, `SELECT seq FROM stock_docs WHERE id=$1`, orderID).Scan(&seq); err != nil {
		return err
	}
	who, err := stockPeople(ctx, tx, branchID, PermInventoryPurchase)
	if err != nil {
		return err
	}
	body := "sys.push.kc.short_closed"
	if open {
		body = "sys.push.kc.short_open"
	}
	return pushStock(ctx, tx, who, PushMessage{TitleKey: "sys.push.kc.short", BodyKey: body,
		Args: []string{"supplier", supplier, "no", no, "order", docNo("order", seq), "lines", nameList(parts)},
		Tag:  fmt.Sprintf("stock-short-%d", docID), URL: "/merchant/stock/receive"})
}

// rejectReasonCodes are the reasons the system gives for refusing goods,
// by their codes (the page says them in the person's language); a store may
// write its own instead (inventory_settings.reject_reasons).
var rejectReasonCodes = []string{"broken", "expired", "stale", "wrong"}

// rejectReasonText is a reason as a push says it: the store's own words;
// one of the system's codes is left to the receipt itself.
func rejectReasonText(r string) string {
	if slices.Contains(rejectReasonCodes, r) {
		return ""
	}
	return "(" + r + ")"
}

// receiveBack takes a corrected receipt's lines back out at what they came
// in at (receive_back), each book kept as KC3 says with a cost adjustment
// when it falls to zero or below or would be worth less than nothing.
func receiveBack(ctx context.Context, tx pgx.Tx, branchID, docID int64, no string, actor Actor) error {
	type line struct{ item, qty, amt int64 }
	var ls []line
	if err := rowsEach(ctx, tx, `SELECT stock_item_id, qty, amount FROM stock_doc_lines WHERE doc_id=$1 AND qty > 0 ORDER BY sort, id`,
		[]any{docID}, func(r pgx.Rows) error {
			var l line
			if err := r.Scan(&l.item, &l.qty, &l.amt); err != nil {
				return err
			}
			ls = append(ls, l)
			return nil
		}); err != nil {
		return err
	}
	ids := make([]int64, len(ls))
	for i, l := range ls {
		ids[i] = l.item
	}
	levels, err := lockLevels(ctx, tx, branchID, ids)
	if err != nil {
		return err
	}
	user := moveUser(actor)
	doc := docID
	for _, l := range ls {
		lv := levels[l.item]
		var adj int64
		lv.Level, adj = stock.Back(lv.Level, l.qty, l.amt)
		levels[l.item] = lv
		if err := postMove(ctx, tx, stockMove{branch: branchID, item: l.item, kind: "receive_back", qty: -l.qty, amount: -l.amt,
			docID: &doc, userID: user, note: no}); err != nil {
			return err
		}
		if adj != 0 {
			if err := postMove(ctx, tx, stockMove{branch: branchID, item: l.item, kind: "cost_adjust", amount: adj,
				docID: &doc, userID: user, note: no}); err != nil {
				return err
			}
		}
	}
	return nil
}

// markPrices marks the lines whose price per base unit is above the
// store's last by its line (inventory_settings.price_alert, 10% unless
// set; 0 never) and says which, for the push.
func markPrices(ctx context.Context, tx pgx.Tx, branchID int64, lines []docLine, corrected bool) ([]string, error) {
	var pct int
	err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT price_alert FROM inventory_settings WHERE branch_id=$1), 10)`, branchID).Scan(&pct)
	if err != nil || pct == 0 {
		return nil, err
	}
	ids := make([]int64, len(lines))
	for i, l := range lines {
		ids[i] = l.item
	}
	levels, err := lockLevels(ctx, tx, branchID, ids)
	if err != nil {
		return nil, err
	}
	// what was last paid: the book's last purchase. A receipt put right is
	// not held against the one it replaces (taking that back leaves the
	// book's last price as it was): against the last purchase still
	// standing, of no receipt corrected since (review 5b80f72 B07-8)
	type paid struct{ qty, amt int64 }
	last := map[int64]paid{}
	if corrected {
		if err := rowsEach(ctx, tx, `SELECT DISTINCT ON (m.stock_item_id) m.stock_item_id, m.qty, m.amount FROM stock_moves m
			LEFT JOIN stock_docs d ON d.id = m.doc_id
			WHERE m.branch_id=$1 AND m.stock_item_id = ANY($2) AND m.kind IN ('receive', 'make_in', 'transfer_in') AND m.qty > 0 AND NOT m.gift
				AND NOT (m.kind = 'receive' AND COALESCE(d.status = 'voided', false))
			ORDER BY m.stock_item_id, m.id DESC`, []any{branchID, ids}, func(r pgx.Rows) error {
			var id int64
			var p paid
			err := r.Scan(&id, &p.qty, &p.amt)
			last[id] = p
			return err
		}); err != nil {
			return nil, err
		}
	} else {
		for id, lv := range levels {
			last[id] = paid{lv.LastQty, lv.LastAmt}
		}
	}
	var out []string
	for i := range lines {
		l := &lines[i]
		was := last[l.item]
		if l.qty <= 0 || was.qty <= 0 || was.amt <= 0 {
			continue
		}
		// what this line's price makes the last purchase's quantity cost
		at := stock.MulDiv(l.amt, was.qty, l.qty)
		up := int(stock.MulDiv(at-was.amt, 100, was.amt))
		if up >= pct {
			l.priceUp = &up
			out = append(out, fmt.Sprintf("%s +%d%%", levels[l.item].Name, up))
		}
	}
	return out, nil
}

// attachStockPhotos gives a document the photos uploaded for it (by the
// same person, not given to another yet).
func attachStockPhotos(ctx context.Context, tx pgx.Tx, u *User, branchID, docID int64, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	var by *int64
	if u != nil {
		by = &u.ID
	}
	tag, err := tx.Exec(ctx, `UPDATE stock_photos SET doc_id=$1 WHERE id = ANY($2) AND branch_id=$3 AND doc_id IS NULL AND request_id IS NULL
		AND ($4::bigint IS NULL OR created_by=$4)`, docID, ids, branchID, by)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(ids)) {
		return ErrValidation("no such photo")
	}
	return nil
}

// orderProgress sets an order's status from what came of it: all of every
// line (or something else instead) is 到齐, some is 部分到货, none is back
// to sent (a receipt corrected away). A closed order stays closed.
func orderProgress(ctx context.Context, tx pgx.Tx, orderID int64) error {
	var all, some bool
	if err := tx.QueryRow(ctx, `SELECT COALESCE(bool_and(x.got >= x.qty OR x.sub), false), COALESCE(bool_or(x.got > 0 OR x.sub), false) FROM (
			SELECT l.qty, COALESCE(sum(r.qty) FILTER (WHERE d.status = 'posted'), 0) AS got,
				COALESCE(bool_or(r.sub_for IS NOT NULL AND d.status = 'posted'), false) AS sub
			FROM stock_doc_lines l LEFT JOIN stock_doc_lines r ON r.order_line = l.id LEFT JOIN stock_docs d ON d.id = r.doc_id
			WHERE l.doc_id = $1 GROUP BY l.id, l.qty) x`, orderID).Scan(&all, &some); err != nil {
		return err
	}
	status := "sent"
	switch {
	case all:
		status = "done"
	case some:
		status = "partial"
	}
	_, err := tx.Exec(ctx, `UPDATE stock_docs SET status=$2, sent_at=COALESCE(sent_at, now())
		WHERE id=$1 AND status IN ('draft', 'sent', 'partial', 'done')`, orderID, status)
	return err
}

func (a *App) StockDocOne(ctx context.Context, u *User, branchID, id int64) (*StockDoc, error) {
	docs, err := stockDocs(ctx, a.DB, branchID, &id, "", nil, 1, canCost(u, branchID))
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 {
		return nil, ErrNotFound
	}
	return &docs[0], nil
}

// StockDocs lists the store's documents of a kind, newest first; of the
// statuses given, when any.
func (a *App) StockDocs(ctx context.Context, u *User, branchID int64, kind string, status ...string) ([]StockDoc, error) {
	if _, ok := docPrefix[kind]; !ok {
		return nil, ErrValidation("no such kind of document")
	}
	return stockDocs(ctx, a.DB, branchID, nil, kind, status, 100, canCost(u, branchID))
}

func stockDocs(ctx context.Context, q Querier, branchID int64, id *int64, kind string, status []string, limit int, costs bool) ([]StockDoc, error) {
	rows, err := q.Query(ctx, `SELECT d.id, d.kind, d.seq, d.status, d.supplier_name, d.note, d.total, COALESCE(u.display_name, ''), d.created_at,
		d.voided_at, d.supplier_id, COALESCE(s.market, false), d.order_id, COALESCE(o.seq, 0), d.corrects, COALESCE(c.seq, 0),
		COALESCE((SELECT x.seq FROM stock_docs x WHERE x.corrects = d.id), 0), d.fee, to_char(d.deliver_on, 'YYYY-MM-DD'), d.sent_at,
		d.staff_request_id, (SELECT COALESCE(sum(m.amount), 0) FROM supplier_moves m WHERE m.doc_id = d.id AND m.kind = 'pay' AND m.undone_at IS NULL),
		COALESCE(pm.way, ''), COALESCE(pu.display_name, ''), pm.id,
		CASE WHEN d.kind = 'receive' AND s.terms = 'month' AND d.total + d.fee > 0
			THEN to_char((d.created_at AT TIME ZONE b.timezone)::date + s.terms_days, 'YYYY-MM-DD') END,
		d.seen_at, COALESCE(su.display_name, ''), COALESCE(o.status IN ('sent', 'partial'), false), d.template_id,
		d.note_id, d.note_no, d.adjust, COALESCE(du.display_name, '')
		FROM stock_docs d JOIN branches b ON b.id = d.branch_id LEFT JOIN users u ON u.id = d.created_by LEFT JOIN suppliers s ON s.id = d.supplier_id
		LEFT JOIN stock_docs o ON o.id = d.order_id LEFT JOIN stock_docs c ON c.id = d.corrects
		LEFT JOIN users su ON su.id = d.seen_by LEFT JOIN users du ON du.id = d.dup_by
		LEFT JOIN LATERAL (SELECT m.id, m.way, m.by_user FROM supplier_moves m WHERE m.doc_id = d.id AND m.kind = 'pay' AND m.undone_at IS NULL
			ORDER BY m.id LIMIT 1) pm ON d.kind = 'receive'
		LEFT JOIN users pu ON pu.id = pm.by_user
		WHERE d.branch_id=$1 AND ($2::bigint IS NULL OR d.id=$2) AND ($3 = '' OR d.kind=$3) AND ($4::text[] IS NULL OR d.status = ANY($4))
		ORDER BY d.id DESC LIMIT $5`,
		branchID, id, kind, status, limit)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (StockDoc, error) {
		d := StockDoc{Lines: []StockDocLine{}}
		var seq, oseq, cseq, fixedSeq int
		var total, fee, paid, adjust int64
		var dueOn *string
		if err := r.Scan(&d.ID, &d.Kind, &seq, &d.Status, &d.SupplierName, &d.Note, &total, &d.By, &d.CreatedAt, &d.VoidedAt,
			&d.SupplierID, &d.Market, &d.OrderID, &oseq, &d.Corrects, &cseq, &fixedSeq, &fee, &d.DeliverOn, &d.SentAt,
			&d.StaffRequestID, &paid, &d.PayWay, &d.PayBy, &d.payMove, &dueOn, &d.SeenAt, &d.SeenBy, &d.OrderOpen, &d.TemplateID,
			&d.NoteID, &d.NoteNo, &adjust, &d.DupBy); err != nil {
			return d, err
		}
		if dueOn != nil && d.Status == "posted" {
			d.DueOn = *dueOn
		}
		d.No = docNo(d.Kind, seq)
		if d.OrderID != nil {
			d.OrderNo = docNo("order", oseq)
		}
		if d.Corrects != nil {
			d.CorrectsNo = docNo("receive", cseq)
		}
		if fixedSeq > 0 {
			d.CorrectedNo = docNo("receive", fixedSeq)
		}
		if d.Kind == "opening" && d.Status == "posted" {
			until := d.CreatedAt.Add(openingUndoDays * 24 * time.Hour)
			d.UndoUntil = &until
		}
		if d.Kind == "receive" && d.Status == "posted" {
			if until := d.CreatedAt.Add(receiptFixDays * 24 * time.Hour); until.After(now) {
				d.FixUntil = &until
			}
		}
		if costs {
			d.Total = &total
			if d.Kind == "receive" {
				d.Fee = &fee
				d.Paid = &paid
				if adjust != 0 {
					d.Adjust = &adjust
				}
			}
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
	lrows, err := q.Query(ctx, `SELECT l.doc_id, l.id, l.stock_item_id, s.name, s.unit, l.unit_id, l.unit_name, l.unit_qty, l.qty, l.amount,
		l.order_line, l.sub_for, COALESCE(sf.name, ''), l.rejected, l.price, l.price_up, l.bill, COALESCE(l.reason, ''),
		CASE WHEN d.kind = 'order' THEN (SELECT COALESCE(sum(r.qty), 0) FROM stock_doc_lines r JOIN stock_docs x ON x.id = r.doc_id
			WHERE r.order_line = l.id AND x.status = 'posted') END,
		d.kind = 'order' AND EXISTS (SELECT 1 FROM stock_doc_lines r JOIN stock_docs x ON x.id = r.doc_id
			WHERE r.order_line = l.id AND x.status = 'posted' AND r.sub_for IS NOT NULL),
		COALESCE(to_char(l.expires_on, 'YYYY-MM-DD'), ''), COALESCE(l.invoice_name, ''), l.short, COALESCE(l.reject_reason, ''), l.gift,
		d.kind = 'order' AND COALESCE(l.price, 0) = 0,
		ARRAY(SELECT p.id FROM stock_photos p WHERE p.doc_line_id = l.id ORDER BY p.id), l.alloc,
		(SELECT COALESCE(ol.unit_id, 0) FROM stock_doc_lines ol WHERE ol.id = l.order_line)
		FROM stock_doc_lines l JOIN stock_items s ON s.id = l.stock_item_id JOIN stock_docs d ON d.id = l.doc_id
		LEFT JOIN stock_items sf ON sf.id = l.sub_for
		WHERE l.doc_id = ANY($1) ORDER BY l.sort, l.id`, ids)
	if err != nil {
		return nil, err
	}
	defer lrows.Close()
	for lrows.Next() {
		var did, amt, alloc int64
		var price, bill *int64
		var up *int
		var l StockDocLine
		if err := lrows.Scan(&did, &l.ID, &l.StockItemID, &l.Name, &l.Unit, &l.UnitID, &l.UnitName, &l.UnitQty, &l.Qty, &amt,
			&l.OrderLine, &l.SubFor, &l.SubForName, &l.Rejected, &price, &up, &bill, &l.Reason, &l.Received, &l.Subbed,
			&l.ExpiresOn, &l.InvoiceName, &l.Short, &l.RejectReason, &l.Gift, &l.NoPrice, &l.Photos, &alloc, &l.OrderUnitID); err != nil {
			return nil, err
		}
		if costs {
			l.Amount, l.Price, l.PriceUp, l.Bill = &amt, price, up, bill
			if alloc != 0 {
				l.Alloc = &alloc
			}
		}
		out[idx[did]].Lines = append(out[idx[did]].Lines, l)
	}
	if err := lrows.Err(); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, q, `SELECT doc_id, id FROM stock_photos WHERE doc_id = ANY($1) AND doc_line_id IS NULL ORDER BY id`, []any{ids},
		func(r pgx.Rows) error {
			var did, pid int64
			if err := r.Scan(&did, &pid); err != nil {
				return err
			}
			out[idx[did]].Photos = append(out[idx[did]].Photos, pid)
			return nil
		}); err != nil {
		return nil, err
	}
	// the receipt of the money paid on the spot
	byMove := map[int64]int{}
	var moves []int64
	for i, d := range out {
		if d.payMove != nil {
			byMove[*d.payMove] = i
			moves = append(moves, *d.payMove)
		}
	}
	if len(moves) == 0 {
		return out, nil
	}
	return out, rowsEach(ctx, q, `SELECT move_id, id FROM stock_photos WHERE move_id = ANY($1) ORDER BY id`, []any{moves},
		func(r pgx.Rows) error {
			var mid, pid int64
			if err := r.Scan(&mid, &pid); err != nil {
				return err
			}
			out[byMove[mid]].PayPhotos = append(out[byMove[mid]].PayPhotos, pid)
			return nil
		})
}
