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
)

// Paying suppliers (docs/INVENTORY_DESIGN.md §9.5, §20.3, §20.4; the
// second part of the third batch). Money between a store and a supplier is
// a supplier_moves row and one journal of the wallet books:
//
//	pay       supplier_pay      the supplier's account −x, the drawer's cash or the rest +x
//	refund    supplier_refund   the supplier's account +x, the drawer's cash or the rest −x
//	discount  supplier_discount the supplier's account −x, the store's purchases +x
//
// The drawer's cash (store_supplier_cash) is what the drawer paid out to
// suppliers less what they gave back into it; the rest (store_supplier_bank)
// is transfers and the owner's own pocket. One written wrong is undone
// within 7 days: a supplier_reverse of its journal, the drawer's cash back
// at that moment (PRICING_CHECK.md KC15). A month's supplier is paid
// against its statement: the receipts ticked, all or part of them.

const (
	acctSupplierCash = "store_supplier_cash"
	acctSupplierBank = "store_supplier_bank"
	// a move written wrong may be undone for this long
	supplierUndoDays = 7
	// a month's receipt still owed is told of this many days before it falls due
	supplierDueTell = 3
	supplierDocsMax = 100
)

var (
	supplierMoveJournal = map[string]string{"pay": "supplier_pay", "refund": "supplier_refund", "discount": "supplier_discount"}
	supplierWays        = []string{"cash", "bank", "owner"}

	errSupplierUndoLate = Err(http.StatusConflict, "SUPPLIER_UNDO_LATE", "only what was written in the last 7 days can be undone")
	errNoPurchasePerm   = Err(http.StatusForbidden, "FORBIDDEN", "paying suppliers needs 进货付款")
)

// SupplierMoveInput is money between the store and a supplier: paid (pay),
// given back by it (refund), written off by it (discount). Way is cash (the
// drawer), bank (a transfer: Ref is its reference) or owner (the owner's
// own pocket); a discount has none, a refund is never the owner's. Docs are
// the receipts ticked on the statement.
type SupplierMoveInput struct {
	SupplierID int64   `json:"supplier_id"`
	Kind       string  `json:"kind"`
	Amount     int64   `json:"amount"`
	Way        string  `json:"way"`
	Ref        string  `json:"ref"`
	Note       string  `json:"note"`
	Docs       []int64 `json:"docs"`
	PhotoIDs   []int64 `json:"photo_ids"`
}

// SupplierMove is one, as the book shows it.
type SupplierMove struct {
	ID         int64      `json:"id"`
	SupplierID int64      `json:"supplier_id"`
	Kind       string     `json:"kind"`
	Amount     int64      `json:"amount"`
	Currency   string     `json:"currency"`
	Way        string     `json:"way"`
	Ref        string     `json:"ref"`
	Note       string     `json:"note"`
	DocNo      string     `json:"doc_no,omitempty"`
	DocNos     []string   `json:"doc_nos"`
	Photos     []int64    `json:"photos"`
	By         string     `json:"by"`
	At         time.Time  `json:"at"`
	UndoneAt   *time.Time `json:"undone_at,omitempty"`
	UndoneBy   string     `json:"undone_by,omitempty"`
	MayUndo    bool       `json:"may_undo"`
}

// mayPaySuppliers: 进货付款, in the back office (the workbench sees no money).
func mayPaySuppliers(u *User, branchID int64) bool {
	return u != nil && u.Entry != EntryWork && u.Can(branchID, PermInventoryPurchase)
}

func supplierMoveKey(kind string, id int64) string {
	return fmt.Sprintf("%s:move:%d", supplierMoveJournal[kind], id)
}
func supplierUndoKey(id int64) string { return fmt.Sprintf("supplier_reverse:move:%d", id) }

// moveSides is what a move does to the supplier's account and which of the
// store's accounts takes the other side.
func moveSides(kind, way string, amount int64) (int64, string) {
	other := acctSupplierBank
	if way == "cash" {
		other = acctSupplierCash
	}
	switch kind {
	case "refund":
		return amount, other
	case "discount":
		return -amount, acctPurchase
	}
	return -amount, other
}

// checkMoveInput cleans a move as written.
func checkMoveInput(in *SupplierMoveInput) error {
	if _, ok := supplierMoveJournal[in.Kind]; !ok {
		return ErrValidation("kind is pay, refund or discount")
	}
	if in.Amount <= 0 || in.Amount > moneyMax {
		return ErrValidation("say how much")
	}
	switch {
	case in.Kind == "discount":
		in.Way = ""
	case !slices.Contains(supplierWays, in.Way):
		return ErrValidation("way is cash, bank or owner")
	case in.Kind == "refund" && in.Way == "owner":
		return ErrValidation("money a supplier gives back goes into the drawer or the account")
	}
	in.Ref, in.Note = strings.TrimSpace(in.Ref), strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Ref) > 60 || utf8.RuneCountInString(in.Note) > 200 {
		return ErrValidation("the reference is up to 60 characters and the note up to 200")
	}
	if len(in.Docs) > supplierDocsMax || len(in.PhotoIDs) > receiptPhotoMax {
		return ErrValidation("too many receipts or photos")
	}
	return nil
}

// supplierMoveTx writes a move and its journal in the caller's transaction:
// a discount at most what the store owes (and bought), a refund at most
// what the supplier owes the store. docID is the receipt paid on the spot
// or the return whose money came back. The same key (idem) gives back the
// same move.
func supplierMoveTx(ctx context.Context, tx pgx.Tx, u *User, branchID int64, in SupplierMoveInput, docID *int64, idem *string,
	actor Actor) (int64, error) {
	var id int64
	if idem != nil {
		err := tx.QueryRow(ctx, `SELECT id FROM supplier_moves WHERE idem=$1`, *idem).Scan(&id)
		if err == nil {
			return id, nil
		} else if !isNoRows(err) {
			return 0, err
		}
	}
	if err := checkMoveInput(&in); err != nil {
		return 0, err
	}
	if _, err := supplierOfAny(ctx, tx, branchID, in.SupplierID); err != nil {
		return 0, err
	}
	cur, err := branchCurrency(ctx, tx, branchID)
	if err != nil {
		return 0, err
	}
	// the supplier's account first, then the store's (BALANCE_CHECK.md §6)
	_, due, err := supplierBook(ctx, tx, acctSupplierDue, branchID, in.SupplierID, cur)
	if err != nil {
		return 0, err
	}
	if idem != nil {
		// the same key sent twice at once: the second waited on the lock above
		// while the first wrote it (review 5b80f72 B05-7)
		err := tx.QueryRow(ctx, `SELECT id FROM supplier_moves WHERE idem=$1`, *idem).Scan(&id)
		if err == nil {
			return id, nil
		} else if !isNoRows(err) {
			return 0, err
		}
	}
	switch in.Kind {
	case "discount":
		_, bought, err := supplierBook(ctx, tx, acctPurchase, branchID, 0, cur)
		if err != nil {
			return 0, err
		}
		if in.Amount > min(due, -bought) {
			return 0, ErrD(http.StatusConflict, "SUPPLIER_DISCOUNT_OVER", "a discount is at most what the store owes",
				map[string]any{"due": max(0, min(due, -bought))})
		}
	case "refund":
		if in.Amount > -due {
			return 0, ErrD(http.StatusConflict, "SUPPLIER_REFUND_OVER", "a supplier gives back at most what it owes the store",
				map[string]any{"owed": max(0, -due)})
		}
	}
	// the receipts ticked: this store's, from this supplier, standing
	docs := []int64{}
	for _, d := range in.Docs {
		if !slices.Contains(docs, d) {
			docs = append(docs, d)
		}
	}
	if len(docs) > 0 {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM stock_docs WHERE id = ANY($1) AND branch_id=$2 AND supplier_id=$3
			AND kind = 'receive' AND status = 'posted'`, docs, branchID, in.SupplierID).Scan(&n); err != nil {
			return 0, err
		}
		if n != len(docs) {
			return 0, ErrValidation("no such receipt of this supplier")
		}
	}
	if err := tx.QueryRow(ctx, `SELECT nextval('supplier_moves_id_seq')`).Scan(&id); err != nil {
		return 0, err
	}
	delta, other := moveSides(in.Kind, in.Way, in.Amount)
	note := strings.TrimSpace(in.Ref + " " + in.Note)
	jid, err := postSupplier(ctx, tx, supplierMoveJournal[in.Kind], supplierMoveKey(in.Kind, id), branchID, in.SupplierID, cur, other,
		delta, actor, note, 0)
	if err != nil {
		return 0, err
	}
	var way *string
	if in.Way != "" {
		way = &in.Way
	}
	if _, err := tx.Exec(ctx, `INSERT INTO supplier_moves (id, branch_id, supplier_id, kind, amount, currency, way, ref, note, doc_id, docs,
			journal_id, idem, by_user) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		id, branchID, in.SupplierID, in.Kind, in.Amount, cur, way, in.Ref, in.Note, docID, docs, jid, idem, moveUser(actor)); err != nil {
		return 0, err
	}
	if len(in.PhotoIDs) > 0 {
		var by *int64
		if u != nil {
			by = &u.ID
		}
		tag, err := tx.Exec(ctx, `UPDATE stock_photos SET move_id=$1 WHERE id = ANY($2) AND branch_id=$3 AND doc_id IS NULL AND move_id IS NULL
			AND request_id IS NULL AND ($4::bigint IS NULL OR created_by=$4)`, id, in.PhotoIDs, branchID, by)
		if err != nil {
			return 0, err
		}
		if tag.RowsAffected() != int64(len(in.PhotoIDs)) {
			return 0, ErrValidation("no such photo")
		}
	}
	return id, branchChanged(ctx, tx, branchID)
}

// supplierOfAny is one of the merchant's suppliers for a store, stopped or
// not: money still moves with one that was stopped with an account open.
func supplierOfAny(ctx context.Context, q Querier, branchID, id int64) (*Supplier, error) {
	mid, err := merchantOfBranch(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	s, err := suppliersOf(ctx, q, mid, &id, true)
	if err != nil {
		return nil, err
	}
	if len(s) == 0 {
		return nil, ErrNotFound
	}
	return &s[0], nil
}

// MoveSupplierMoney pays a supplier, takes back its money or writes down
// its discount (进货付款). The same idempotency key gives back the same move.
func (a *App) MoveSupplierMoney(ctx context.Context, u *User, branchID int64, in SupplierMoveInput, idemKey string,
	actor Actor) (*SupplierMove, error) {
	if !mayPaySuppliers(u, branchID) {
		return nil, errNoPurchasePerm
	}
	// A payment has no amount it cannot go over, so nothing but the key
	// stops the same one from being booked twice: none, and it is refused, as
	// paying staff is (review 5b80f72 B05-5).
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("an Idempotency-Key header (up to 100 characters) is required")
	}
	k := fmt.Sprintf("%d:supplier:%s", branchID, idemKey)
	key := &k
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		id, err = supplierMoveTx(ctx, tx, u, branchID, in, nil, key, actor)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.supplierMoveOne(ctx, branchID, id, time.Now())
}

// UndoSupplierMove undoes a move written wrong (进货付款, within 7 days):
// its journal is reversed; cash paid out comes back into the drawer at this
// moment, cash given back leaves it again.
func (a *App) UndoSupplierMove(ctx context.Context, u *User, branchID, id int64, actor Actor) (*SupplierMove, error) {
	if !mayPaySuppliers(u, branchID) {
		return nil, errNoPurchasePerm
	}
	now := time.Now()
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var sup, jid, amount int64
		var kind, cur string
		var way *string
		var at time.Time
		var undone *time.Time
		err := tx.QueryRow(ctx, `SELECT supplier_id, journal_id, amount, kind, currency, way, created_at, undone_at FROM supplier_moves
			WHERE id=$1 AND branch_id=$2 FOR UPDATE`, id, branchID).Scan(&sup, &jid, &amount, &kind, &cur, &way, &at, &undone)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if undone != nil {
			return ErrInvalidState("this was undone already")
		}
		if now.Sub(at) > supplierUndoDays*24*time.Hour {
			return errSupplierUndoLate
		}
		w := ""
		if way != nil {
			w = *way
		}
		delta, other := moveSides(kind, w, amount)
		rid, err := postSupplier(ctx, tx, "supplier_reverse", supplierUndoKey(id), branchID, sup, cur, other, -delta, actor,
			fmt.Sprintf("undo %d", id), jid)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE supplier_moves SET undone_at=$2, undone_by=$3, undo_journal=$4 WHERE id=$1`,
			id, now, moveUser(actor), rid); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	if err != nil {
		return nil, err
	}
	return a.supplierMoveOne(ctx, branchID, id, now)
}

// ---- reading ----

func (a *App) supplierMoveOne(ctx context.Context, branchID, id int64, now time.Time) (*SupplierMove, error) {
	ms, err := supplierMoves(ctx, a.DB, branchID, 0, []int64{id}, now)
	if err != nil {
		return nil, err
	}
	if len(ms) == 0 {
		return nil, ErrNotFound
	}
	return &ms[0], nil
}

// supplierMoves are a store's moves with one supplier (or the ones asked
// for), the newest first.
func supplierMoves(ctx context.Context, q Querier, branchID, supplierID int64, ids []int64, now time.Time) ([]SupplierMove, error) {
	out := []SupplierMove{}
	err := rowsEach(ctx, q, `SELECT m.id, m.supplier_id, m.kind, m.amount, m.currency, COALESCE(m.way, ''), m.ref, m.note,
			COALESCE(d.kind, ''), COALESCE(d.seq, 0),
			COALESCE((SELECT array_agg(x.kind || ':' || x.seq ORDER BY x.seq) FROM stock_docs x WHERE x.id = ANY(m.docs)), '{}'),
			COALESCE((SELECT array_agg(p.id ORDER BY p.id) FROM stock_photos p WHERE p.move_id = m.id), '{}'),
			COALESCE(u.display_name, ''), m.created_at, m.undone_at, COALESCE(v.display_name, '')
		FROM supplier_moves m LEFT JOIN stock_docs d ON d.id = m.doc_id LEFT JOIN users u ON u.id = m.by_user
		LEFT JOIN users v ON v.id = m.undone_by
		WHERE m.branch_id = $1 AND ($2::bigint = 0 OR m.supplier_id = $2) AND ($3::bigint[] IS NULL OR m.id = ANY($3))
		ORDER BY m.id DESC LIMIT 200`, []any{branchID, supplierID, ids}, func(r pgx.Rows) error {
		var m SupplierMove
		var dkind string
		var seq int
		var nos []string
		if err := r.Scan(&m.ID, &m.SupplierID, &m.Kind, &m.Amount, &m.Currency, &m.Way, &m.Ref, &m.Note, &dkind, &seq, &nos, &m.Photos,
			&m.By, &m.At, &m.UndoneAt, &m.UndoneBy); err != nil {
			return err
		}
		if dkind != "" {
			m.DocNo = docNo(dkind, seq)
		}
		m.DocNos = []string{}
		for _, x := range nos {
			k, s, _ := strings.Cut(x, ":")
			var n int
			_, _ = fmt.Sscan(s, &n)
			m.DocNos = append(m.DocNos, docNo(k, n))
		}
		m.MayUndo = m.UndoneAt == nil && now.Sub(m.At) <= supplierUndoDays*24*time.Hour
		out = append(out, m)
		return nil
	})
	return out, err
}

// SupplierBill is a receipt from a supplier as its account sees it: what
// it came to, what of it is still owed (the money owed is the newest
// receipts': what was paid, given back or written off went to the oldest
// first) and the day it falls due (the day it came, and for a month's
// supplier so many days on).
type SupplierBill struct {
	DocID  int64     `json:"doc_id"`
	No     string    `json:"no"`
	At     time.Time `json:"at"`
	Amount int64     `json:"amount"`
	Open   int64     `json:"open"`
	DueOn  string    `json:"due_on"`
	// Late: past its day; Soon: within 3 days of it
	Late bool `json:"late"`
	Soon bool `json:"soon"`
}

// openBills are the receipts a supplier's account still owes on, the
// oldest first (due is the account's balance).
func openBills(ctx context.Context, q Querier, branchID int64, s *Supplier, due int64, loc *time.Location, now time.Time) ([]SupplierBill, error) {
	all := []SupplierBill{}
	if due <= 0 {
		return all, nil
	}
	err := rowsEach(ctx, q, `SELECT id, seq, created_at, total + fee FROM stock_docs WHERE branch_id=$1 AND supplier_id=$2
		AND kind = 'receive' AND status = 'posted' AND total + fee > 0 ORDER BY created_at DESC, id DESC`,
		[]any{branchID, s.ID}, func(r pgx.Rows) error {
			if due <= 0 {
				return nil
			}
			var b SupplierBill
			var seq int
			if err := r.Scan(&b.DocID, &seq, &b.At, &b.Amount); err != nil {
				return err
			}
			b.No = docNo("receive", seq)
			b.Open = min(b.Amount, due)
			due -= b.Open
			all = append(all, b)
			return nil
		})
	if err != nil {
		return nil, err
	}
	today := now.In(loc).Format(time.DateOnly)
	soon := now.In(loc).AddDate(0, 0, supplierDueTell).Format(time.DateOnly)
	for i := range all {
		on := all[i].At.In(loc)
		if s.Terms == "month" {
			on = on.AddDate(0, 0, s.TermsDays)
		}
		all[i].DueOn = on.Format(time.DateOnly)
		all[i].Late = all[i].DueOn < today
		all[i].Soon = !all[i].Late && all[i].DueOn <= soon
	}
	slices.Reverse(all)
	return all, nil
}

// SupplierStatement is a supplier's account at a store over some days (a
// month, to set beside the supplier's own statement): what was owed before,
// each journal of the days with the account after it, what is owed after.
type SupplierStatement struct {
	Supplier Supplier        `json:"supplier"`
	From     string          `json:"from"`
	To       string          `json:"to"`
	Opening  int64           `json:"opening"`
	Closing  int64           `json:"closing"`
	Entries  []SupplierEntry `json:"entries"`
	// of the days: bought (receipts and fees), back (returns), off
	// (discounts), paid less given back
	Bought int64 `json:"bought"`
	Back   int64 `json:"back"`
	Off    int64 `json:"off"`
	Paid   int64 `json:"paid"`
}

// supplierStatementMax is the most entries one statement lists.
var supplierStatementMax = 20000

// SupplierStatementOf is a supplier's account at a store from one store day
// to another (both in); with neither, this month so far.
func (a *App) SupplierStatementOf(ctx context.Context, branchID, supplierID int64, from, to string) (*SupplierStatement, error) {
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	loc := b.location()
	if from == "" && to == "" { // this month so far, the store's days
		now := time.Now().In(loc)
		from, to = now.Format("2006-01")+"-01", now.Format(time.DateOnly)
	}
	f, err1 := time.ParseInLocation(time.DateOnly, from, loc)
	l, err2 := time.ParseInLocation(time.DateOnly, to, loc)
	if err1 != nil || err2 != nil || l.Before(f) || l.Sub(f) > 370*24*time.Hour {
		return nil, ErrValidation("from and to are days, up to a year apart")
	}
	s, err := supplierOfAny(ctx, a.DB, branchID, supplierID)
	if err != nil {
		return nil, err
	}
	out := &SupplierStatement{Supplier: *s, From: from, To: to, Entries: []SupplierEntry{}}
	end := l.AddDate(0, 0, 1)
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE((SELECT p.balance_after FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
			JOIN wallet_journals j ON j.id = p.journal_id
			WHERE w.kind = 'supplier_due' AND w.branch_id = $1 AND w.supplier_id = $2 AND j.created_at < $3 ORDER BY p.seq DESC LIMIT 1), 0)`,
		branchID, supplierID, f).Scan(&out.Opening); err != nil {
		return nil, err
	}
	out.Closing = out.Opening
	// A statement is every entry of its days: opening + the entries = closing,
	// and the totals are of the entries listed. Days with more than can be
	// listed are asked for in shorter stretches (review 5b80f72 B05-12: the
	// latest 1000 were listed and summed, the earliest of a busy year left out).
	es, err := supplierEntries(ctx, a.DB, branchID, supplierID, &f, &end, supplierStatementMax+1)
	if err != nil {
		return nil, err
	}
	if len(es) > supplierStatementMax {
		return nil, ErrD(http.StatusUnprocessableEntity, "STATEMENT_TOO_LONG", "too many entries for one statement: ask for fewer days",
			map[string]any{"max": supplierStatementMax})
	}
	slices.Reverse(es)
	for _, e := range es {
		out.Closing = e.Balance
		switch e.Kind {
		case "supplier_bill":
			out.Bought += e.Amount
		case "supplier_return":
			out.Back -= e.Amount
		case "supplier_discount":
			out.Off -= e.Amount
		case "supplier_pay", "supplier_refund":
			out.Paid -= e.Amount
		case "supplier_reverse":
			// undone: back where it came from
			switch {
			case e.DocNo != "" && e.MoveID == nil:
				out.Bought += e.Amount
			case e.MoveKind == "discount":
				out.Off -= e.Amount
			default:
				out.Paid -= e.Amount
			}
		}
		out.Entries = append(out.Entries, e)
	}
	return out, nil
}

// ---- telling who pays before a month's receipt falls due ----

// supplierDueAt tells the people who pay suppliers (进货付款) of a month's
// supplier's receipts still owed that fall due within 3 days or are late,
// each receipt once, for the stores whose stock is on.
func (a *App) supplierDueAt(ctx context.Context, now time.Time) (int, error) {
	type acct struct {
		branch, supplier, due int64
	}
	var list []acct
	if err := rowsEach(ctx, a.DB, `SELECT w.branch_id, w.supplier_id, w.balance FROM wallet_accounts w
		JOIN inventory_settings i ON i.branch_id = w.branch_id AND i.enabled
		JOIN suppliers s ON s.id = w.supplier_id AND s.terms = 'month'
		WHERE w.kind = 'supplier_due' AND w.balance > 0
			AND EXISTS (SELECT 1 FROM stock_docs d WHERE d.branch_id = w.branch_id AND d.supplier_id = w.supplier_id
				AND d.kind = 'receive' AND d.status = 'posted' AND d.due_told_at IS NULL
				AND d.created_at < $1::timestamptz - make_interval(days => s.terms_days - $2::int))
		ORDER BY 1, 2`, []any{now, supplierDueTell + 1}, func(r pgx.Rows) error {
		var x acct
		if err := r.Scan(&x.branch, &x.supplier, &x.due); err != nil {
			return err
		}
		list = append(list, x)
		return nil
	}); err != nil {
		return 0, err
	}
	n := 0
	for _, x := range list {
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			b, err := readBranch(ctx, tx, x.branch)
			if err != nil {
				return err
			}
			s, err := supplierOfAny(ctx, tx, x.branch, x.supplier)
			if err != nil {
				return err
			}
			var due int64
			if err := tx.QueryRow(ctx, `SELECT balance FROM wallet_accounts WHERE kind = 'supplier_due' AND branch_id=$1 AND supplier_id=$2
				FOR UPDATE`, x.branch, x.supplier).Scan(&due); err != nil {
				return err
			}
			bills, err := openBills(ctx, tx, x.branch, s, due, b.location(), now)
			if err != nil {
				return err
			}
			var ids []int64
			first := ""
			for _, bl := range bills {
				if bl.Open > 0 && (bl.Late || bl.Soon) {
					ids = append(ids, bl.DocID)
					if first == "" {
						first = bl.DueOn
					}
				}
			}
			if len(ids) == 0 {
				return nil
			}
			tag, err := tx.Exec(ctx, `UPDATE stock_docs SET due_told_at=$2 WHERE id = ANY($1) AND due_told_at IS NULL`, ids, now)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			n++
			who, err := stockPeople(ctx, tx, x.branch, PermInventoryPurchase)
			if err != nil {
				return err
			}
			title := "sys.push.kc.due"
			if s.Market {
				title = "sys.push.kc.due_market"
			}
			return pushStock(ctx, tx, who, PushMessage{TitleKey: title, BodyKey: "sys.push.kc.due_body",
				Args: []string{"name", s.Name, "n", fmt.Sprint(len(ids)), "day", first[5:]},
				Tag:  fmt.Sprintf("stock-due-%d-%d", x.branch, x.supplier), URL: "/merchant/stock/buy?v=dues"})
		})
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// ---- the drawer (PRICING_CHECK.md KC15) ----

// ReconSuppliers is the money moved with the suppliers of the goods taken
// in during the period, at the moment it moved. Only the drawer's cash
// counts in the drawer: paid out (PayCash) leaves it, cash paid out and
// undone comes back the moment it was undone (PayBack); given back
// (RefundCash) comes in, cash given back and undone leaves again
// (RefundBack). Transfers and the owner's pocket are listed only (not
// undone ones); discounts move no money.
type ReconSuppliers struct {
	Count      int   `json:"count"`
	PayCash    int64 `json:"pay_cash"`
	PayBack    int64 `json:"pay_back"`
	PayBank    int64 `json:"pay_bank"`
	PayOwner   int64 `json:"pay_owner"`
	RefundCash int64 `json:"refund_cash"`
	RefundBack int64 `json:"refund_back"`
	RefundBank int64 `json:"refund_bank"`
	Discount   int64 `json:"discount"`
}

func supplierRecon(ctx context.Context, q Querier, branchID int64, w reconWin, out *ReconSuppliers) error {
	if err := q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE m.kind <> 'discount'),
			COALESCE(sum(m.amount) FILTER (WHERE m.kind = 'pay' AND m.way = 'cash'), 0),
			COALESCE(sum(m.amount) FILTER (WHERE m.kind = 'pay' AND m.way = 'bank' AND m.undone_at IS NULL), 0),
			COALESCE(sum(m.amount) FILTER (WHERE m.kind = 'pay' AND m.way = 'owner' AND m.undone_at IS NULL), 0),
			COALESCE(sum(m.amount) FILTER (WHERE m.kind = 'refund' AND m.way = 'cash'), 0),
			COALESCE(sum(m.amount) FILTER (WHERE m.kind = 'refund' AND m.way = 'bank' AND m.undone_at IS NULL), 0),
			COALESCE(sum(m.amount) FILTER (WHERE m.kind = 'discount' AND m.undone_at IS NULL), 0)
		FROM supplier_moves m JOIN branches b ON b.id = m.branch_id WHERE m.branch_id = $1 AND `+w.in("m.created_at"),
		branchID, w.from, w.to).Scan(&out.Count, &out.PayCash, &out.PayBank, &out.PayOwner, &out.RefundCash, &out.RefundBank,
		&out.Discount); err != nil {
		return err
	}
	return q.QueryRow(ctx, `SELECT COALESCE(sum(m.amount) FILTER (WHERE m.kind = 'pay'), 0),
			COALESCE(sum(m.amount) FILTER (WHERE m.kind = 'refund'), 0)
		FROM supplier_moves m JOIN branches b ON b.id = m.branch_id
		WHERE m.branch_id = $1 AND m.way = 'cash' AND m.undone_at IS NOT NULL AND `+w.in("m.undone_at"),
		branchID, w.from, w.to).Scan(&out.PayBack, &out.RefundBack)
}
