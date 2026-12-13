package app

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// What a store owes its suppliers (docs/INVENTORY_DESIGN.md §9.5, §20.3;
// docs/BALANCE_CHECK.md §2 and W37–W40), in the wallet books: a supplier's
// account at a store (supplier_due, + the store owes it) and the store's
// purchases (store_purchase). Every receipt from a supplier is a
// supplier_bill of its lines and fees; every return a supplier_return of
// what the supplier takes it back at; a corrected receipt's bill is
// reversed (supplier_reverse) and the correction has its own. The goods
// themselves are not in the books: KC12 ties the two.

const (
	acctSupplierDue = "supplier_due"   // a supplier's account at a store
	acctPurchase    = "store_purchase" // what the store bought from suppliers (≤ 0)
)

// supplierBook opens (when missing) and locks an account: a supplier's
// (supplier_due) or the store's (supplierID 0). The supplier's is locked
// before the store's (BALANCE_CHECK.md §6).
func supplierBook(ctx context.Context, tx pgx.Tx, kind string, branchID, supplierID int64, currency string) (int64, int64, error) {
	var who *int64
	if kind == acctSupplierDue {
		who = &supplierID
	} else {
		supplierID = 0
	}
	if _, err := tx.Exec(ctx, `INSERT INTO wallet_accounts (kind, branch_id, supplier_id, currency) VALUES ($1,$2,$3,$4)
		ON CONFLICT DO NOTHING`, kind, branchID, who, currency); err != nil {
		return 0, 0, fmt.Errorf("open supplier account: %w", err)
	}
	var id, bal int64
	err := tx.QueryRow(ctx, `SELECT id, balance FROM wallet_accounts WHERE kind=$1 AND branch_id=$2
		AND COALESCE(supplier_id, 0)=$3 AND currency=$4 FOR UPDATE`, kind, branchID, supplierID, currency).Scan(&id, &bal)
	return id, bal, err
}

// postSupplier writes one journal of a supplier's books: due on the
// supplier's account, the opposite on the store's account of kind other.
// A journal of that key written already is an error: the same thing would
// be counted twice (W20).
func postSupplier(ctx context.Context, tx pgx.Tx, kind, idem string, branchID, supplierID int64, currency, other string, due int64,
	actor Actor, note string, reverses int64) (int64, error) {
	p, _, err := supplierBook(ctx, tx, acctSupplierDue, branchID, supplierID, currency)
	if err != nil {
		return 0, err
	}
	s, _, err := supplierBook(ctx, tx, other, branchID, 0, currency)
	if err != nil {
		return 0, err
	}
	id, fresh, err := postJournal(ctx, tx, journal{Kind: kind, Idem: idem, BranchID: branchID, Currency: currency, Actor: actor,
		Note: note, Reverses: reverses}, posting{p, due}, posting{s, -due})
	if err == nil && !fresh {
		return 0, Err(http.StatusConflict, "WALLET_DUPLICATE", "this was booked already: look again")
	}
	return id, err
}

// billKey and the others are the fixed keys of a document's journals: one
// of each, ever (W38, W39).
func billKey(branchID int64, no string) string { return fmt.Sprintf("stock_in:%d:%s", branchID, no) }
func returnKey(branchID int64, no string) string {
	return fmt.Sprintf("stock_back:%d:%s", branchID, no)
}
func reverseKey(branchID int64, no string) string {
	return fmt.Sprintf("stock_fix:%d:%s", branchID, no)
}

// billReceipt books what a receipt from a supplier is owed: its lines and
// its fees (KC12). A receipt worth nothing has no bill.
func billReceipt(ctx context.Context, tx pgx.Tx, branchID, docID, supplierID int64, no string, amount int64, actor Actor) error {
	if amount == 0 {
		return nil
	}
	cur, err := branchCurrency(ctx, tx, branchID)
	if err != nil {
		return err
	}
	jid, err := postSupplier(ctx, tx, "supplier_bill", billKey(branchID, no), branchID, supplierID, cur, acctPurchase, amount, actor, no, 0)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE stock_docs SET journal_id=$2 WHERE id=$1`, docID, jid)
	return err
}

// ---- reading the books ----

// SupplierDue is what a store owes one supplier.
type SupplierDue struct {
	SupplierID int64  `json:"supplier_id"`
	Name       string `json:"name"`
	Terms      string `json:"terms"`
	Due        int64  `json:"due"`
}

// SupplierEntry is one journal of a supplier's account at a store: what it
// was, the document or the move it came from, and the account after it.
type SupplierEntry struct {
	At       time.Time `json:"at"`
	Kind     string    `json:"kind"`
	Amount   int64     `json:"amount"`
	Balance  int64     `json:"balance"`
	DocID    *int64    `json:"doc_id,omitempty"`
	DocNo    string    `json:"doc_no,omitempty"`
	MoveID   *int64    `json:"move_id,omitempty"`
	MoveKind string    `json:"move_kind,omitempty"`
	Way      string    `json:"way,omitempty"`
	Ref      string    `json:"ref,omitempty"`
	Note     string    `json:"note"`
	By       string    `json:"by"`
	// a receipt: what of it was short, refused or something else (§7 of
	// docs/INVENTORY_FORM_DESIGN.md)
	Off []EntryOff `json:"off,omitempty"`
}

// SupplierBook is a supplier's account at a store (欠供应商): what is owed,
// the receipts it is owed on and when each falls due, the money moved and
// the journals.
type SupplierBook struct {
	Supplier Supplier        `json:"supplier"`
	Due      int64           `json:"due"`
	Bills    []SupplierBill  `json:"bills"`
	Moves    []SupplierMove  `json:"moves"`
	Entries  []SupplierEntry `json:"entries"`
}

// SupplierDues is what the store owes each supplier it has an account with.
func (a *App) SupplierDues(ctx context.Context, branchID int64) ([]SupplierDue, error) {
	out := []SupplierDue{}
	err := rowsEach(ctx, a.DB, `SELECT s.id, s.name, s.terms, w.balance FROM wallet_accounts w JOIN suppliers s ON s.id = w.supplier_id
		WHERE w.kind = 'supplier_due' AND w.branch_id = $1 ORDER BY s.market, s.name, s.id`, []any{branchID}, func(r pgx.Rows) error {
		var d SupplierDue
		if err := r.Scan(&d.SupplierID, &d.Name, &d.Terms, &d.Due); err != nil {
			return err
		}
		out = append(out, d)
		return nil
	})
	return out, err
}

// supplierEntries are the journals of a supplier's account at a store, the
// newest first, those of [from, to) when given.
func supplierEntries(ctx context.Context, q Querier, branchID, supplierID int64, from, to *time.Time, limit int) ([]SupplierEntry, error) {
	out := []SupplierEntry{}
	err := rowsEach(ctx, q, `SELECT j.created_at, j.kind, p.amount, p.balance_after, d.id, COALESCE(d.kind, ''), COALESCE(d.seq, 0),
			m.id, COALESCE(m.kind, ''), COALESCE(m.way, ''), COALESCE(m.ref, ''), j.note, COALESCE(u.display_name, '')
		FROM wallet_accounts w JOIN wallet_postings p ON p.account_id = w.id JOIN wallet_journals j ON j.id = p.journal_id
		LEFT JOIN supplier_moves m ON m.branch_id = w.branch_id AND (m.journal_id = j.id OR m.undo_journal = j.id)
		LEFT JOIN stock_docs d ON d.branch_id = w.branch_id AND (d.journal_id = j.id OR d.void_journal = j.id
			OR (m.doc_id = d.id AND m.journal_id = j.id))
		LEFT JOIN users u ON u.id = j.actor_id AND j.actor_type IN ('staff', 'rider')
		WHERE w.kind = 'supplier_due' AND w.branch_id = $1 AND w.supplier_id = $2
			AND ($3::timestamptz IS NULL OR j.created_at >= $3) AND ($4::timestamptz IS NULL OR j.created_at < $4)
		ORDER BY p.seq DESC LIMIT $5`,
		[]any{branchID, supplierID, from, to, limit}, func(r pgx.Rows) error {
			var e SupplierEntry
			var dkind string
			var seq int
			if err := r.Scan(&e.At, &e.Kind, &e.Amount, &e.Balance, &e.DocID, &dkind, &seq, &e.MoveID, &e.MoveKind, &e.Way, &e.Ref,
				&e.Note, &e.By); err != nil {
				return err
			}
			if dkind != "" {
				e.DocNo = docNo(dkind, seq)
			}
			out = append(out, e)
			return nil
		})
	if err != nil {
		return nil, err
	}
	return out, entriesOff(ctx, q, out)
}

// SupplierBookOf is a supplier's account at a store, the newest first.
func (a *App) SupplierBookOf(ctx context.Context, branchID, supplierID int64) (*SupplierBook, error) {
	s, err := supplierOfAny(ctx, a.DB, branchID, supplierID)
	if err != nil {
		return nil, err
	}
	out := &SupplierBook{Supplier: *s}
	if out.Entries, err = supplierEntries(ctx, a.DB, branchID, supplierID, nil, nil, 200); err != nil {
		return nil, err
	}
	err = a.DB.QueryRow(ctx, `SELECT COALESCE(sum(balance), 0) FROM wallet_accounts WHERE kind = 'supplier_due' AND branch_id = $1
		AND supplier_id = $2`, branchID, supplierID).Scan(&out.Due)
	if err != nil {
		return nil, err
	}
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	if out.Bills, err = openBills(ctx, a.DB, branchID, s, out.Due, b.location(), now); err != nil {
		return nil, err
	}
	out.Moves, err = supplierMoves(ctx, a.DB, branchID, supplierID, nil, now)
	return out, err
}

// ---- the checks (BALANCE_CHECK.md W37–W43, W54) ----

// checkSupplierBooks checks the suppliers' books against the documents
// they come from.
func checkSupplierBooks(ctx context.Context, q Querier) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	// W37 a supplier's account at a store is what its receipts that stand
	// came to (lines and fees) less what it took back, less its discounts and
	// what was paid it, plus what it gave back (moves not undone); the
	// store's purchases are the receipts less the returns and the discounts
	// (never above 0)
	if err := rowsEach(ctx, q, `WITH x AS (
			SELECT d.branch_id, d.supplier_id, b.currency, d.total + d.fee AS amount FROM stock_docs d JOIN branches b ON b.id = d.branch_id
				WHERE d.kind = 'receive' AND d.status = 'posted' AND d.supplier_id IS NOT NULL
			UNION ALL SELECT d.branch_id, d.supplier_id, b.currency, -COALESCE((SELECT sum(l.bill) FROM stock_doc_lines l WHERE l.doc_id = d.id), 0)
				FROM stock_docs d JOIN branches b ON b.id = d.branch_id WHERE d.kind = 'return' AND d.status = 'posted'
			UNION ALL SELECT branch_id, supplier_id, currency, CASE kind WHEN 'refund' THEN amount ELSE -amount END
				FROM supplier_moves WHERE undone_at IS NULL),
		want AS (SELECT branch_id, supplier_id, currency, sum(amount) AS due FROM x GROUP BY 1, 2, 3),
		have AS (SELECT branch_id, supplier_id, currency, balance AS due FROM wallet_accounts WHERE kind = 'supplier_due')
		SELECT COALESCE(w.branch_id, h.branch_id), COALESCE(w.supplier_id, h.supplier_id), COALESCE(w.currency, h.currency),
			COALESCE(w.due, 0), COALESCE(h.due, 0)
		FROM want w FULL JOIN have h ON h.branch_id = w.branch_id AND h.supplier_id = w.supplier_id AND h.currency = w.currency
		WHERE COALESCE(w.due, 0) <> COALESCE(h.due, 0)`, nil, func(r pgx.Rows) error {
		var b, s, want, have int64
		var cur string
		if err := r.Scan(&b, &s, &cur, &want, &have); err != nil {
			return err
		}
		fail("W37 store %d supplier %d %s: owed %d by its receipts and returns, the account says %d", b, s, cur, want, have)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, q, `WITH x AS (
			SELECT d.branch_id, b.currency, d.total + d.fee AS amount FROM stock_docs d JOIN branches b ON b.id = d.branch_id
				WHERE d.kind = 'receive' AND d.status = 'posted' AND d.supplier_id IS NOT NULL
			UNION ALL SELECT d.branch_id, b.currency, -COALESCE((SELECT sum(l.bill) FROM stock_doc_lines l WHERE l.doc_id = d.id), 0)
				FROM stock_docs d JOIN branches b ON b.id = d.branch_id WHERE d.kind = 'return' AND d.status = 'posted'
			UNION ALL SELECT branch_id, currency, -amount FROM supplier_moves WHERE kind = 'discount' AND undone_at IS NULL),
		want AS (SELECT branch_id, currency, sum(amount) AS bought FROM x GROUP BY 1, 2)
		SELECT COALESCE(w.branch_id, h.branch_id), COALESCE(w.currency, h.currency), COALESCE(w.bought, 0), COALESCE(h.balance, 0)
		FROM want w FULL JOIN (SELECT branch_id, currency, balance FROM wallet_accounts WHERE kind = 'store_purchase') h
			ON h.branch_id = w.branch_id AND h.currency = w.currency
		WHERE COALESCE(h.balance, 0) <> -COALESCE(w.bought, 0) OR COALESCE(h.balance, 0) > 0`,
		nil, func(r pgx.Rows) error {
			var b, bought, bal int64
			var cur string
			if err := r.Scan(&b, &cur, &bought, &bal); err != nil {
				return err
			}
			fail("W37 store %d %s: purchases %d, the receipts less the returns and discounts %d", b, cur, bal, bought)
			return nil
		}); err != nil {
		return nil, err
	}
	// W38 every receipt from a supplier worth something has exactly one
	// bill of its own key, the supplier's line its lines and fees; one
	// corrected (voided) also has the reversal of it; a receipt without a
	// supplier has none
	if err := rowsEach(ctx, q, `SELECT d.id, d.branch_id, d.kind, d.seq, d.status, d.supplier_id, d.total + d.fee, d.journal_id, d.void_journal,
			j.kind, j.idem_key, COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = j.id AND w.kind = 'supplier_due' AND w.supplier_id = d.supplier_id), 0),
			v.kind, v.reverses, COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = v.id AND w.kind = 'supplier_due' AND w.supplier_id = d.supplier_id), 0)
		FROM stock_docs d LEFT JOIN wallet_journals j ON j.id = d.journal_id LEFT JOIN wallet_journals v ON v.id = d.void_journal
		WHERE d.kind = 'receive'`, nil, func(r pgx.Rows) error {
		var id, branch, amount, jdue, vdue int64
		var kind, status string
		var seq int
		var sup, jid, vid, vrev *int64
		var jkind, jidem, vkind *string
		if err := r.Scan(&id, &branch, &kind, &seq, &status, &sup, &amount, &jid, &vid, &jkind, &jidem, &jdue, &vkind, &vrev, &vdue); err != nil {
			return err
		}
		no := docNo(kind, seq)
		switch {
		case sup == nil || amount == 0:
			if jid != nil || vid != nil {
				fail("W38 store %d %s: a receipt owing nothing has a supplier journal", branch, no)
			}
			return nil
		case jid == nil || *jkind != "supplier_bill" || *jidem != billKey(branch, no):
			fail("W38 store %d %s: no supplier_bill of its own key", branch, no)
			return nil
		case jdue != amount:
			fail("W38 store %d %s: billed %d, the receipt came to %d (KC12)", branch, no, jdue, amount)
		}
		if status == "voided" {
			if vid == nil || *vkind != "supplier_reverse" || vrev == nil || *vrev != *jid || vdue != -amount {
				fail("W38 store %d %s: corrected, its bill is not reversed", branch, no)
			}
		} else if vid != nil {
			fail("W38 store %d %s: reversed but it stands", branch, no)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	// W39 every return has one supplier_return of what the supplier takes
	// it back at (none when that is nothing)
	if err := rowsEach(ctx, q, `SELECT d.branch_id, d.seq, d.supplier_id, COALESCE((SELECT sum(l.bill) FROM stock_doc_lines l WHERE l.doc_id = d.id), 0),
			j.kind, j.idem_key, COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = j.id AND w.kind = 'supplier_due' AND w.supplier_id = d.supplier_id), 0)
		FROM stock_docs d LEFT JOIN wallet_journals j ON j.id = d.journal_id WHERE d.kind = 'return'`, nil, func(r pgx.Rows) error {
		var branch, bill, due int64
		var seq int
		var sup *int64
		var jkind, jidem *string
		if err := r.Scan(&branch, &seq, &sup, &bill, &jkind, &jidem, &due); err != nil {
			return err
		}
		no := docNo("return", seq)
		switch {
		case sup == nil:
			fail("W39 store %d %s: a return to nobody", branch, no)
		case bill == 0 && jkind != nil:
			fail("W39 store %d %s: taken back at nothing, booked all the same", branch, no)
		case bill != 0 && (jkind == nil || *jkind != "supplier_return" || *jidem != returnKey(branch, no)):
			fail("W39 store %d %s: no supplier_return of its own key", branch, no)
		case bill != 0 && due != -bill:
			fail("W39 store %d %s: the supplier took it back at %d, its account went down %d (KC12)", branch, no, bill, -due)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	// W40 no supplier journal stands apart from the documents and the money
	// moved, and none is of another kind (no interest, no fees)
	if err := rowsEach(ctx, q, `SELECT j.id, j.kind FROM wallet_journals j
		WHERE (j.kind LIKE 'supplier\_%' AND NOT EXISTS (SELECT 1 FROM stock_docs d WHERE d.journal_id = j.id OR d.void_journal = j.id)
				AND NOT EXISTS (SELECT 1 FROM supplier_moves m WHERE m.journal_id = j.id OR m.undo_journal = j.id))
			OR (j.kind NOT LIKE 'supplier\_%' AND EXISTS (SELECT 1 FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = j.id AND w.kind IN ('supplier_due', 'store_purchase', 'store_supplier_cash', 'store_supplier_bank')))`,
		nil, func(r pgx.Rows) error {
			var id int64
			var kind string
			if err := r.Scan(&id, &kind); err != nil {
				return err
			}
			fail("W40 journal %d (%s) on a supplier's books comes from no receipt, return or money moved", id, kind)
			return nil
		}); err != nil {
		return nil, err
	}
	// W54 a supplier note is taken in once (docs/INVOICE_SCAN_DESIGN.md
	// §7.4, Q5): one standing receipt a note, and the note says it was taken
	// in; of the standing receipts of a supplier of the same note number, all
	// but one have an owner's or manager's word that it is another note
	if err := rowsEach(ctx, q, `SELECT d.branch_id, d.seq, 'note' FROM stock_docs d WHERE d.kind = 'receive' AND d.status = 'posted'
			AND d.note_id IS NOT NULL AND (d.corrects IS NULL AND NOT EXISTS (SELECT 1 FROM stock_notes n WHERE n.id = d.note_id AND n.status = 'used')
				OR EXISTS (SELECT 1 FROM stock_docs x WHERE x.note_id = d.note_id AND x.status = 'posted' AND x.id <> d.id))
		UNION ALL
		SELECT max(d.branch_id), max(d.seq), 'number' FROM stock_docs d WHERE d.kind = 'receive' AND d.status = 'posted' AND d.note_key <> ''
			AND d.supplier_id IS NOT NULL GROUP BY d.supplier_id, d.note_key HAVING count(*) - count(d.dup_by) > 1`,
		nil, func(r pgx.Rows) error {
			var branch int64
			var seq int
			var why string
			if err := r.Scan(&branch, &seq, &why); err != nil {
				return err
			}
			if why == "note" {
				fail("W54 store %d %s: its note is taken in by more than one receipt, or not marked taken in", branch, docNo("receive", seq))
			} else {
				fail("W54 store %d %s: a note number of the supplier taken in already, and nobody said it is another note", branch, docNo("receive", seq))
			}
			return nil
		}); err != nil {
		return nil, err
	}
	more, err := checkSupplierMoves(ctx, q)
	return append(bad, more...), err
}

// checkSupplierMoves checks the money moved with suppliers (W41–W43).
func checkSupplierMoves(ctx context.Context, q Querier) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	// W41 every move has exactly one journal of its kind and key: the
	// supplier's line −amount for a payment or a discount, +amount for money
	// given back, the store's line on the drawer's cash (cash), the rest
	// (transfer, the owner) or the purchases (a discount); one undone has
	// the reversal of it, of its own key, and one standing has none
	if err := rowsEach(ctx, q, `SELECT m.id, m.branch_id, m.supplier_id, m.kind, COALESCE(m.way, ''), m.amount, m.undone_at IS NOT NULL,
			j.kind, j.idem_key, j.branch_id,
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id WHERE p.journal_id = j.id
				AND w.kind = 'supplier_due' AND w.supplier_id = m.supplier_id AND w.branch_id = m.branch_id), 0),
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id WHERE p.journal_id = j.id
				AND w.branch_id = m.branch_id AND w.kind = CASE WHEN m.kind = 'discount' THEN 'store_purchase'
					WHEN m.way = 'cash' THEN 'store_supplier_cash' ELSE 'store_supplier_bank' END), 0),
			(SELECT count(*) FROM wallet_postings p WHERE p.journal_id = j.id),
			v.kind, v.idem_key, v.reverses,
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id WHERE p.journal_id = v.id
				AND w.kind = 'supplier_due' AND w.supplier_id = m.supplier_id AND w.branch_id = m.branch_id), 0)
		FROM supplier_moves m JOIN wallet_journals j ON j.id = m.journal_id LEFT JOIN wallet_journals v ON v.id = m.undo_journal`,
		nil, func(r pgx.Rows) error {
			var id, branch, sup, amount, jbranch, due, other, lines, vdue int64
			var kind, way, jkind, jidem string
			var undone bool
			var vkind, videm *string
			var vrev *int64
			if err := r.Scan(&id, &branch, &sup, &kind, &way, &amount, &undone, &jkind, &jidem, &jbranch, &due, &other, &lines,
				&vkind, &videm, &vrev, &vdue); err != nil {
				return err
			}
			want, _ := moveSides(kind, way, amount)
			switch {
			case jkind != supplierMoveJournal[kind] || jidem != supplierMoveKey(kind, id) || jbranch != branch:
				fail("W41 store %d move %d (%s): no %s of its own key", branch, id, kind, supplierMoveJournal[kind])
			case due != want || other != -want || lines != 2:
				fail("W41 store %d move %d (%s %d): the supplier's line %d, the store's %d", branch, id, kind, amount, due, other)
			}
			if undone && (vkind == nil || *vkind != "supplier_reverse" || *videm != supplierUndoKey(id) || vrev == nil || vdue != -want) {
				fail("W41 store %d move %d: undone, its journal is not reversed", branch, id)
			}
			return nil
		}); err != nil {
		return nil, err
	}
	// W42 the store's side: the drawer's cash is what it paid suppliers less
	// what they gave back into it, the rest likewise (moves not undone)
	if err := rowsEach(ctx, q, `WITH s AS (
			SELECT branch_id, currency, CASE way WHEN 'cash' THEN 'store_supplier_cash' ELSE 'store_supplier_bank' END AS kind,
				sum(CASE kind WHEN 'refund' THEN -amount ELSE amount END) AS net
			FROM supplier_moves WHERE kind <> 'discount' AND undone_at IS NULL GROUP BY 1, 2, 3)
		SELECT COALESCE(w.branch_id, s.branch_id), COALESCE(w.kind, s.kind), COALESCE(w.currency, s.currency),
			COALESCE(w.balance, 0), COALESCE(s.net, 0)
		FROM (SELECT branch_id, kind, currency, balance FROM wallet_accounts WHERE kind IN ('store_supplier_cash', 'store_supplier_bank')) w
		FULL JOIN s ON s.branch_id = w.branch_id AND s.kind = w.kind AND s.currency = w.currency
		WHERE COALESCE(w.balance, 0) <> COALESCE(s.net, 0)`, nil, func(r pgx.Rows) error {
		var branch, bal, net int64
		var kind, cur string
		if err := r.Scan(&branch, &kind, &cur, &bal, &net); err != nil {
			return err
		}
		fail("W42 store %d %s (%s): account %d, the money moved %d", branch, kind, cur, bal, net)
		return nil
	}); err != nil {
		return nil, err
	}
	// W43 a move is with one of the store's merchant's suppliers, in the
	// store's currency; one paid with a receipt is with that receipt's
	// supplier, money given back with a return with that return's; the
	// receipts ticked are that supplier's at that store
	if err := rowsEach(ctx, q, `SELECT m.id, m.branch_id FROM supplier_moves m JOIN branches b ON b.id = m.branch_id
		JOIN suppliers s ON s.id = m.supplier_id LEFT JOIN stock_docs d ON d.id = m.doc_id
		WHERE s.merchant_id <> b.merchant_id OR m.currency <> b.currency
			OR (d.id IS NOT NULL AND (d.branch_id <> m.branch_id OR d.supplier_id IS DISTINCT FROM m.supplier_id
				OR d.kind <> CASE m.kind WHEN 'pay' THEN 'receive' WHEN 'refund' THEN 'return' ELSE '' END))
			OR EXISTS (SELECT 1 FROM unnest(m.docs) x LEFT JOIN stock_docs t ON t.id = x
				WHERE t.id IS NULL OR t.branch_id <> m.branch_id OR t.supplier_id IS DISTINCT FROM m.supplier_id OR t.kind <> 'receive')`,
		nil, func(r pgx.Rows) error {
			var id, branch int64
			if err := r.Scan(&id, &branch); err != nil {
				return err
			}
			fail("W43 store %d move %d: not with this store's supplier, its receipt or its return", branch, id)
			return nil
		}); err != nil {
		return nil, err
	}
	return bad, nil
}
