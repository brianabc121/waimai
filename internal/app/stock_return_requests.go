package app

import (
	"cmp"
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

// 店员申请退货 (docs/INVENTORY_FORM_DESIGN.md §11, Q13). Someone at work who
// was ticked 申请退货 finds goods that came bad: they pick the goods-in (from
// a supplier, the last 7 days), the line, how many (in the line's unit, at
// most what came less what was asked already), why, photos (a must) and a
// note. The ask moves no stock and no money. Whoever may confirm it
// (inventory.return_confirm, managers by default; or who buys) then
//   - sends it back: a return to the goods-in's supplier (退回单 TG-, the
//     same as any, PostReturn): what the supplier takes off is by default so
//     many at the goods-in's price, and may be changed;
//   - writes it off instead: a waste (报损单 BS-, 变质 unless another
//     reason), on the waste's approval line as any (CreateWaste);
//   - or says no, and why: the asker sees it on the workbench.
// The ask's photos go with the return or the waste.

const (
	returnAskDays     = 7
	returnAskPhotos   = 3
	returnAskNoteMax  = 300
	returnAskNoMax    = 200
	returnAskMineDays = 30
	returnAskShown    = 20
)

var (
	errAskClosed = Err(http.StatusConflict, "RETURN_ASK_CLOSED", "this ask was decided already")
	// the goods-in it is of was corrected since: its line, quantity and price
	// stand no more (review 5b80f72 B07-9)
	errAskVoided = Err(http.StatusConflict, "RETURN_ASK_VOIDED", "the goods-in this ask is of was corrected: say no to it, and ask again of the new one")
	errAskMore   = Err(http.StatusUnprocessableEntity, "RETURN_ASK_MORE", "at most what came, less what was asked already")
	errAskPhoto  = Err(http.StatusUnprocessableEntity, "PHOTO_REQUIRED", "take a photo of what goes back")
)

// ReturnAsk is a staff ask to send goods back.
type ReturnAsk struct {
	ID          int64     `json:"id"`
	ReceiptID   int64     `json:"receipt_id"`
	ReceiptNo   string    `json:"receipt_no"`
	ReceiptAt   time.Time `json:"receipt_at"`
	LineID      int64     `json:"line_id"`
	SupplierID  int64     `json:"supplier_id"`
	Supplier    string    `json:"supplier"`
	StockItemID int64     `json:"stock_item_id"`
	Name        string    `json:"name"`
	Unit        string    `json:"unit"`
	UnitID      *int64    `json:"unit_id"`
	UnitName    string    `json:"unit_name"`
	// so many of the line's unit (thousandths), in base thousandths; how
	// many of the unit came on the line
	UnitQty int64      `json:"unit_qty"`
	Qty     int64      `json:"qty"`
	Got     int64      `json:"got"`
	Reason  string     `json:"reason"`
	Note    string     `json:"note"`
	Photos  []int64    `json:"photos"`
	Status  string     `json:"status"`
	By      string     `json:"by"`
	Mine    bool       `json:"mine"`
	At      time.Time  `json:"at"`
	Decider string     `json:"decided_by,omitempty"`
	Decided *time.Time `json:"decided_at,omitempty"`
	NoNote  string     `json:"reject_note,omitempty"`
	// the return or the waste it became, and where that is
	DocID     *int64 `json:"doc_id,omitempty"`
	DocNo     string `json:"doc_no,omitempty"`
	DocStatus string `json:"doc_status,omitempty"`
	// what the supplier takes it back at unless changed: so many at the
	// goods-in's price (who may see costs)
	Bill *int64 `json:"bill,omitempty"`
}

// AskReceipt is a goods-in to ask from: its lines and how many of each may
// still be asked (no prices: the workbench never sees them).
type AskReceipt struct {
	ID       int64            `json:"id"`
	No       string           `json:"no"`
	Supplier string           `json:"supplier"`
	At       time.Time        `json:"at"`
	Lines    []AskReceiptLine `json:"lines"`
}

type AskReceiptLine struct {
	ID          int64  `json:"id"`
	StockItemID int64  `json:"stock_item_id"`
	Name        string `json:"name"`
	UnitName    string `json:"unit_name"`
	UnitQty     int64  `json:"unit_qty"`
	Left        int64  `json:"left"`
}

type ReturnAskList struct {
	Asks []ReturnAsk `json:"asks"`
	// on the workbench: the goods-in of the last 7 days
	Receipts []AskReceipt `json:"receipts,omitempty"`
	Pending  int          `json:"pending"`
}

// askLive: an ask that holds some of its line (rejected ones give it back)
const askLive = `status IN ('pending', 'returned', 'wasted')`

// askBill is what the supplier takes so many of the line's unit back at:
// at the line's price of one of the unit (or its amount over what came).
func askBill(price *int64, amount, lineQty, unitQty int64) int64 {
	if price != nil {
		return stock.MulDiv(unitQty, *price, stock.Milli)
	}
	if lineQty <= 0 {
		return 0
	}
	return stock.MulDiv(amount, unitQty, lineQty)
}

func returnAsks(ctx context.Context, q Querier, u *User, branchID int64, where string, args ...any) ([]ReturnAsk, error) {
	costs := canCost(u, branchID)
	out := []ReturnAsk{}
	err := rowsEach(ctx, q, `SELECT a.id, d.id, d.seq, d.created_at, l.id, d.supplier_id, COALESCE(d.supplier_name, ''), l.stock_item_id, s.name,
		s.unit, l.unit_id, l.unit_name, a.unit_qty, a.qty, l.unit_qty, a.reason, a.note, a.status, a.asked_by, `+fmt.Sprintf(personName, "au")+`,
		a.created_at, `+fmt.Sprintf(personName, "du")+`, a.decided_at, a.reject_note, a.doc_id, x.kind, x.seq, x.status, l.price, l.amount
		FROM stock_return_requests a JOIN stock_doc_lines l ON l.id = a.receipt_line JOIN stock_docs d ON d.id = l.doc_id
		JOIN stock_items s ON s.id = l.stock_item_id LEFT JOIN users au ON au.id = a.asked_by LEFT JOIN users du ON du.id = a.decided_by
		LEFT JOIN stock_docs x ON x.id = a.doc_id
		WHERE a.branch_id=$1 AND `+where+` ORDER BY a.status <> 'pending', a.id DESC LIMIT `+fmt.Sprint(returnAskShown+50),
		append([]any{branchID}, args...), func(r pgx.Rows) error {
			var a ReturnAsk
			var seq int
			var sup, by *int64
			var xKind, xStatus *string
			var xSeq *int
			var price *int64
			var amount int64
			if err := r.Scan(&a.ID, &a.ReceiptID, &seq, &a.ReceiptAt, &a.LineID, &sup, &a.Supplier, &a.StockItemID, &a.Name, &a.Unit, &a.UnitID,
				&a.UnitName, &a.UnitQty, &a.Qty, &a.Got, &a.Reason, &a.Note, &a.Status, &by, &a.By, &a.At, &a.Decider, &a.Decided, &a.NoNote,
				&a.DocID, &xKind, &xSeq, &xStatus, &price, &amount); err != nil {
				return err
			}
			a.ReceiptNo = docNo("receive", seq)
			if sup != nil {
				a.SupplierID = *sup
			}
			a.Mine = u != nil && by != nil && *by == u.ID
			if xKind != nil && xSeq != nil {
				a.DocNo, a.DocStatus = docNo(*xKind, *xSeq), *xStatus
			}
			if costs && a.Status == "pending" {
				b := askBill(price, amount, a.Got, a.UnitQty)
				a.Bill = &b
			}
			a.Photos = []int64{}
			out = append(out, a)
			return nil
		})
	if err != nil || len(out) == 0 {
		return out, err
	}
	idx := map[int64]int{}
	ids := make([]int64, len(out))
	for i, a := range out {
		idx[a.ID], ids[i] = i, a.ID
	}
	return out, rowsEach(ctx, q, `SELECT request_id, id FROM stock_photos WHERE request_id = ANY($1) ORDER BY id`, []any{ids},
		func(r pgx.Rows) error {
			var aid, id int64
			if err := r.Scan(&aid, &id); err != nil {
				return err
			}
			out[idx[aid]].Photos = append(out[idx[aid]].Photos, id)
			return nil
		})
}

// ReturnAskOne is one ask of the store.
func (a *App) ReturnAskOne(ctx context.Context, u *User, branchID, id int64) (*ReturnAsk, error) {
	out, err := returnAsks(ctx, a.DB, u, branchID, `a.id=$2`, id)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return &out[0], nil
}

// ReturnAsks lists the asks: on the workbench (mine) the person's own of
// the last 30 days and the goods-in they may ask from; in the back office
// all those waiting, then the ones decided in the last 30 days.
func (a *App) ReturnAsks(ctx context.Context, u *User, branchID int64, mine bool, now time.Time) (*ReturnAskList, error) {
	since := now.Add(-returnAskMineDays * 24 * time.Hour)
	var asks []ReturnAsk
	var err error
	if mine {
		asks, err = returnAsks(ctx, a.DB, u, branchID, `a.asked_by=$2 AND a.created_at >= $3`, u.ID, since)
	} else {
		asks, err = returnAsks(ctx, a.DB, u, branchID, `(a.status = 'pending' OR a.decided_at >= $2)`, since)
	}
	if err != nil {
		return nil, err
	}
	out := &ReturnAskList{Asks: asks}
	for _, x := range asks {
		if x.Status == "pending" {
			out.Pending++
		}
	}
	// the decided ones: the latest few
	if n := out.Pending + returnAskShown; len(out.Asks) > n {
		out.Asks = out.Asks[:n]
	}
	if !mine {
		return out, nil
	}
	out.Receipts = []AskReceipt{}
	idx := map[int64]int{}
	err = rowsEach(ctx, a.DB, `SELECT d.id, d.seq, COALESCE(d.supplier_name, ''), d.created_at, l.id, l.stock_item_id, s.name, l.unit_name, l.unit_qty,
			l.unit_qty - COALESCE((SELECT sum(r.unit_qty) FROM stock_return_requests r WHERE r.receipt_line = l.id AND r.`+askLive+`), 0)
		FROM stock_docs d JOIN stock_doc_lines l ON l.doc_id = d.id JOIN stock_items s ON s.id = l.stock_item_id
		WHERE d.branch_id=$1 AND d.kind='receive' AND d.status='posted' AND d.supplier_id IS NOT NULL AND d.created_at >= $2 AND l.unit_qty > 0
		ORDER BY d.id DESC, l.sort, l.id`, []any{branchID, now.Add(-returnAskDays * 24 * time.Hour)}, func(r pgx.Rows) error {
		var rc AskReceipt
		var seq int
		var l AskReceiptLine
		if err := r.Scan(&rc.ID, &seq, &rc.Supplier, &rc.At, &l.ID, &l.StockItemID, &l.Name, &l.UnitName, &l.UnitQty, &l.Left); err != nil {
			return err
		}
		i, ok := idx[rc.ID]
		if !ok {
			rc.No, rc.Lines = docNo("receive", seq), []AskReceiptLine{}
			out.Receipts = append(out.Receipts, rc)
			i = len(out.Receipts) - 1
			idx[rc.ID] = i
		}
		out.Receipts[i].Lines = append(out.Receipts[i].Lines, l)
		return nil
	})
	return out, err
}

// ReturnAskInput is what someone at work asks to send back.
type ReturnAskInput struct {
	LineID   int64   `json:"line_id"`
	UnitQty  int64   `json:"unit_qty"`
	Reason   string  `json:"reason"`
	Note     string  `json:"note"`
	PhotoIDs []int64 `json:"photo_ids"`
}

// AskReturn writes an ask; whoever may confirm it hears of it. The same
// idempotency key gives back the same ask.
func (a *App) AskReturn(ctx context.Context, u *User, branchID int64, in ReturnAskInput, idemKey string, now time.Time) (*ReturnAsk, error) {
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > returnAskNoteMax {
		return nil, ErrValidation("the note is up to 300 characters")
	}
	if !returnReasons[in.Reason] {
		return nil, ErrValidation("why is it going back")
	}
	if in.Reason == "other" && in.Note == "" {
		return nil, Err(http.StatusUnprocessableEntity, "NOTE_REQUIRED", "say what is wrong")
	}
	if in.UnitQty <= 0 || in.UnitQty > 1_000_000_000 {
		return nil, ErrValidation("how many go back")
	}
	in.PhotoIDs = slices.Compact(slices.Sorted(slices.Values(in.PhotoIDs)))
	if len(in.PhotoIDs) == 0 {
		return nil, errAskPhoto
	}
	if len(in.PhotoIDs) > returnAskPhotos {
		return nil, ErrValidation("up to 3 photos")
	}
	var key *string
	if idemKey != "" {
		k := fmt.Sprintf("%d:rask:%s", branchID, idemKey)
		key = &k
	}
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if key != nil {
			err := tx.QueryRow(ctx, `SELECT id FROM stock_return_requests WHERE idem=$1`, *key).Scan(&id)
			if err == nil {
				return nil
			} else if !isNoRows(err) {
				return err
			}
		}
		// a line of a goods-in from a supplier of the last 7 days, locked
		// so two asks of it do not both pass
		var got, qty int64
		var name string
		err := tx.QueryRow(ctx, `SELECT l.unit_qty, l.qty, s.name FROM stock_doc_lines l JOIN stock_docs d ON d.id = l.doc_id
			JOIN stock_items s ON s.id = l.stock_item_id
			WHERE l.id=$1 AND d.branch_id=$2 AND d.kind='receive' AND d.status='posted' AND d.supplier_id IS NOT NULL AND d.created_at >= $3
				AND l.unit_qty > 0 FOR UPDATE OF l`,
			in.LineID, branchID, now.Add(-returnAskDays*24*time.Hour)).Scan(&got, &qty, &name)
		if isNoRows(err) {
			return ErrValidation("choose goods taken in from a supplier in the last 7 days")
		} else if err != nil {
			return err
		}
		var asked int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(unit_qty), 0) FROM stock_return_requests WHERE receipt_line=$1 AND `+askLive,
			in.LineID).Scan(&asked); err != nil {
			return err
		}
		if in.UnitQty > got-asked {
			return errAskMore
		}
		base := stock.MulDiv(in.UnitQty, qty, got)
		if base <= 0 {
			return ErrValidation("how many go back")
		}
		if err := tx.QueryRow(ctx, `INSERT INTO stock_return_requests (branch_id, receipt_line, unit_qty, qty, reason, note, asked_by, idem)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, branchID, in.LineID, in.UnitQty, base, in.Reason, in.Note, u.ID, key).Scan(&id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE stock_photos SET request_id=$1 WHERE id = ANY($2) AND branch_id=$3 AND doc_id IS NULL AND move_id IS NULL
			AND request_id IS NULL AND created_by=$4`, id, in.PhotoIDs, branchID, u.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != int64(len(in.PhotoIDs)) {
			return ErrValidation("no such photo")
		}
		// who may confirm it hears of it
		who, err := stockPeople(ctx, tx, branchID, PermInventoryReturnConfirm, PermInventoryPurchase)
		if err != nil {
			return err
		}
		who = slices.DeleteFunc(who, func(x int64) bool { return x == u.ID })
		return pushStock(ctx, tx, who, PushMessage{TitleKey: "sys.push.kc.return_ask", BodyKey: "sys.push.kc.return_ask_body",
			Args: []string{"by", cmp.Or(u.DisplayName, u.Username), "name", name}, Tag: fmt.Sprintf("stock-rask-%d", id),
			URL: "/merchant/stock/buy?v=returns"})
	})
	if err != nil {
		return nil, err
	}
	return a.ReturnAskOne(ctx, u, branchID, id)
}

// askLine is an ask of the store still waiting, with the goods-in line it
// is of.
type askLine struct {
	id, asker, item, supplier, unitQty, got, amount int64
	unitID                                          *int64
	price                                           *int64
	note                                            string
	reason                                          string
	name                                            string
}

// returnAskOf reads a waiting ask. To act on it (acting: back to the
// supplier, written off) its goods-in must still stand; saying no to it
// is always open.
func returnAskOf(ctx context.Context, q Querier, branchID, id int64, acting bool) (*askLine, error) {
	var x askLine
	var status, receipt string
	var asker, sup *int64
	err := q.QueryRow(ctx, `SELECT a.id, a.status, a.asked_by, l.stock_item_id, d.supplier_id, a.unit_qty, l.unit_qty, l.amount, l.unit_id, l.price,
			a.note, a.reason, s.name, d.status
		FROM stock_return_requests a JOIN stock_doc_lines l ON l.id = a.receipt_line JOIN stock_docs d ON d.id = l.doc_id
		JOIN stock_items s ON s.id = l.stock_item_id WHERE a.id=$1 AND a.branch_id=$2`, id, branchID).
		Scan(&x.id, &status, &asker, &x.item, &sup, &x.unitQty, &x.got, &x.amount, &x.unitID, &x.price, &x.note, &x.reason, &x.name, &receipt)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if status != "pending" {
		return nil, errAskClosed
	}
	if acting && receipt != "posted" {
		return nil, errAskVoided
	}
	if asker != nil {
		x.asker = *asker
	}
	if sup != nil {
		x.supplier = *sup
	}
	return &x, nil
}

// settleAsk marks a waiting ask as become the doc (returned or wasted), the
// ask's photos going with it, and tells the asker. Locked: who comes second
// is told it was decided already, and the doc is not written.
func settleAsk(ctx context.Context, tx pgx.Tx, u *User, branchID, id int64, status string, docID int64, no string) error {
	var asker *int64
	var name, was string
	var receipt string
	err := tx.QueryRow(ctx, `SELECT a.status, a.asked_by, s.name, d.status FROM stock_return_requests a
		JOIN stock_doc_lines l ON l.id = a.receipt_line JOIN stock_docs d ON d.id = l.doc_id
		JOIN stock_items s ON s.id = l.stock_item_id WHERE a.id=$1 AND a.branch_id=$2 FOR UPDATE OF a`, id, branchID).
		Scan(&was, &asker, &name, &receipt)
	if isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if was != "pending" {
		return errAskClosed
	}
	// corrected between the read and here (the books of what goes out are
	// locked by now, and a correction takes them too)
	if receipt != "posted" {
		return errAskVoided
	}
	if _, err := tx.Exec(ctx, `UPDATE stock_return_requests SET status=$2, doc_id=$3, decided_by=$4, decided_at=now() WHERE id=$1`,
		id, status, docID, nullID(userID(u))); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE stock_photos SET doc_id=$1 WHERE request_id=$2 AND doc_id IS NULL`, docID, id); err != nil {
		return err
	}
	return tellAsker(ctx, tx, u, asker, id, status, name, no)
}

func userID(u *User) int64 {
	if u == nil {
		return 0
	}
	return u.ID
}

// tellAsker: the asker hears what became of the ask (unless they decided it).
func tellAsker(ctx context.Context, tx pgx.Tx, u *User, asker *int64, id int64, status, name, no string) error {
	if asker == nil || u != nil && *asker == u.ID {
		return nil
	}
	return pushStock(ctx, tx, []int64{*asker}, PushMessage{TitleKey: "sys.push.kc.return_done", BodyKey: "sys.push.kc.return_" + status + "_body",
		Args: []string{"name", name, "no", no}, Tag: fmt.Sprintf("stock-rask-%d", id), URL: "/work?tab=me"})
}

// AskBackInput is how a waiting ask goes back to the supplier: how many (as
// asked unless fewer), what the supplier takes off (unless so many at the
// goods-in's price), why (as asked unless changed), a note, more photos,
// the money given back there and then.
type AskBackInput struct {
	UnitQty  int64       `json:"unit_qty"`
	Bill     *int64      `json:"bill"`
	Reason   string      `json:"reason"`
	Note     string      `json:"note"`
	PhotoIDs []int64     `json:"photo_ids"`
	Refund   *ReceiptPay `json:"refund"`
}

// ReturnAskBack sends a waiting ask back to the goods-in's supplier: a
// return (TG-) as any, written by who confirms it.
func (a *App) ReturnAskBack(ctx context.Context, u *User, branchID, id int64, in AskBackInput, idemKey string, actor Actor) (*ReturnAsk, error) {
	x, err := returnAskOf(ctx, a.DB, branchID, id, true)
	if err != nil {
		return nil, err
	}
	if in.UnitQty == 0 {
		in.UnitQty = x.unitQty
	}
	if in.UnitQty < 0 || in.UnitQty > x.unitQty {
		return nil, ErrValidation("at most what was asked")
	}
	if in.Reason == "" {
		in.Reason = x.reason
	}
	bill := askBill(x.price, x.amount, x.got, in.UnitQty)
	if in.Bill != nil {
		bill = *in.Bill
	}
	_, err = a.postReturn(ctx, u, branchID, ReturnInput{SupplierID: x.supplier, Note: cmp.Or(strings.TrimSpace(in.Note), x.note),
		PhotoIDs: in.PhotoIDs, Refund: in.Refund,
		Lines: []ReturnLineInput{{StockItemID: x.item, UnitID: x.unitID, UnitQty: in.UnitQty, Bill: &bill, Reason: in.Reason}}},
		idemKey, actor, func(ctx context.Context, tx pgx.Tx, docID int64, no string) error {
			return settleAsk(ctx, tx, u, branchID, id, "returned", docID, no)
		})
	if err != nil {
		return nil, err
	}
	return a.ReturnAskOne(ctx, u, branchID, id)
}

// AskWasteInput is how a waiting ask is written off instead: why (变质
// unless another reason), how many (as asked unless fewer), a note, more
// photos.
type AskWasteInput struct {
	ReasonID int64   `json:"reason_id"`
	UnitQty  int64   `json:"unit_qty"`
	Note     string  `json:"note"`
	PhotoIDs []int64 `json:"photo_ids"`
}

// ReturnAskWaste writes a waiting ask off: a waste (BS-) as any, written by
// who decides it (waiting for a manager over the store's line).
func (a *App) ReturnAskWaste(ctx context.Context, u *User, branchID, id int64, in AskWasteInput, idemKey string, actor Actor) (*ReturnAsk, error) {
	x, err := returnAskOf(ctx, a.DB, branchID, id, true)
	if err != nil {
		return nil, err
	}
	if in.UnitQty == 0 {
		in.UnitQty = x.unitQty
	}
	if in.UnitQty < 0 || in.UnitQty > x.unitQty {
		return nil, ErrValidation("at most what was asked")
	}
	if in.ReasonID == 0 {
		mid, err := merchantOfBranch(ctx, a.DB, branchID)
		if err != nil {
			return nil, err
		}
		if err := seedWasteReasons(ctx, a.DB, mid); err != nil {
			return nil, err
		}
		err = a.DB.QueryRow(ctx, `SELECT id FROM waste_reasons WHERE merchant_id=$1 AND code='spoiled' AND NOT archived`, mid).Scan(&in.ReasonID)
		if err != nil && !isNoRows(err) {
			return nil, err
		}
	}
	_, err = a.createWaste(ctx, u, branchID, WasteInput{ReasonID: in.ReasonID, Note: cmp.Or(strings.TrimSpace(in.Note), x.note), PhotoIDs: in.PhotoIDs,
		Lines: []WasteLineInput{{StockItemID: x.item, UnitID: x.unitID, UnitQty: in.UnitQty}}}, idemKey, actor,
		func(ctx context.Context, tx pgx.Tx, docID int64, no string) error {
			return settleAsk(ctx, tx, u, branchID, id, "wasted", docID, no)
		}, true)
	if err != nil {
		return nil, err
	}
	return a.ReturnAskOne(ctx, u, branchID, id)
}

// RejectReturnAsk says no to a waiting ask, and why.
func (a *App) RejectReturnAsk(ctx context.Context, u *User, branchID, id int64, note string) (*ReturnAsk, error) {
	note = strings.TrimSpace(note)
	if note == "" {
		return nil, Err(http.StatusUnprocessableEntity, "NOTE_REQUIRED", "say why not")
	}
	if utf8.RuneCountInString(note) > returnAskNoMax {
		return nil, ErrValidation("the reason is up to 200 characters")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		x, err := returnAskOf(ctx, tx, branchID, id, false)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE stock_return_requests SET status='rejected', reject_note=$3, decided_by=$4, decided_at=now()
			WHERE id=$1 AND branch_id=$2 AND status='pending'`, id, branchID, note, nullID(userID(u)))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errAskClosed
		}
		var asker *int64
		if x.asker != 0 {
			asker = &x.asker
		}
		return tellAsker(ctx, tx, u, asker, id, "rejected", x.name, "")
	})
	if err != nil {
		return nil, err
	}
	return a.ReturnAskOne(ctx, u, branchID, id)
}
