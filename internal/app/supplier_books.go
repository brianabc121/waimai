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
func billKey(branchID int64, no string) string    { return fmt.Sprintf("stock_in:%d:%s", branchID, no) }
func returnKey(branchID int64, no string) string  { return fmt.Sprintf("stock_back:%d:%s", branchID, no) }
func reverseKey(branchID int64, no string) string { return fmt.Sprintf("stock_fix:%d:%s", branchID, no) }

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
// was, the document it came from, and the account after it.
type SupplierEntry struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	Amount  int64     `json:"amount"`
	Balance int64     `json:"balance"`
	DocID   *int64    `json:"doc_id,omitempty"`
	DocNo   string    `json:"doc_no,omitempty"`
	Note    string    `json:"note"`
	By      string    `json:"by"`
}

// SupplierBook is a supplier's account at a store (欠供应商).
type SupplierBook struct {
	Supplier Supplier        `json:"supplier"`
	Due      int64           `json:"due"`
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

// SupplierBookOf is a supplier's account at a store, the newest first.
func (a *App) SupplierBookOf(ctx context.Context, branchID, supplierID int64) (*SupplierBook, error) {
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	sups, err := suppliersOf(ctx, a.DB, mid, &supplierID, true)
	if err != nil {
		return nil, err
	}
	if len(sups) == 0 {
		return nil, ErrNotFound
	}
	out := &SupplierBook{Supplier: sups[0], Entries: []SupplierEntry{}}
	err = rowsEach(ctx, a.DB, `SELECT j.created_at, j.kind, p.amount, p.balance_after, d.id, COALESCE(d.kind, ''), COALESCE(d.seq, 0),
			j.note, COALESCE(u.display_name, '')
		FROM wallet_accounts w JOIN wallet_postings p ON p.account_id = w.id JOIN wallet_journals j ON j.id = p.journal_id
		LEFT JOIN stock_docs d ON d.branch_id = w.branch_id AND (d.journal_id = j.id OR d.void_journal = j.id)
		LEFT JOIN users u ON u.id = j.actor_id AND j.actor_type IN ('staff', 'rider')
		WHERE w.kind = 'supplier_due' AND w.branch_id = $1 AND w.supplier_id = $2 ORDER BY p.seq DESC LIMIT 200`,
		[]any{branchID, supplierID}, func(r pgx.Rows) error {
			var e SupplierEntry
			var dkind string
			var seq int
			if err := r.Scan(&e.At, &e.Kind, &e.Amount, &e.Balance, &e.DocID, &dkind, &seq, &e.Note, &e.By); err != nil {
				return err
			}
			if dkind != "" {
				e.DocNo = docNo(dkind, seq)
			}
			out.Entries = append(out.Entries, e)
			return nil
		})
	if err != nil {
		return nil, err
	}
	err = a.DB.QueryRow(ctx, `SELECT COALESCE(sum(balance), 0) FROM wallet_accounts WHERE kind = 'supplier_due' AND branch_id = $1
		AND supplier_id = $2`, branchID, supplierID).Scan(&out.Due)
	return out, err
}

// ---- the checks (BALANCE_CHECK.md W37–W40) ----

// checkSupplierBooks checks the suppliers' books against the documents
// they come from.
func checkSupplierBooks(ctx context.Context, q Querier) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	// W37 a supplier's account at a store is what its receipts that stand
	// came to (lines and fees) less what it took back; the store's purchases
	// are the opposite of all its suppliers' accounts
	if err := rowsEach(ctx, q, `WITH x AS (
			SELECT d.branch_id, d.supplier_id, b.currency, d.total + d.fee AS amount FROM stock_docs d JOIN branches b ON b.id = d.branch_id
				WHERE d.kind = 'receive' AND d.status = 'posted' AND d.supplier_id IS NOT NULL
			UNION ALL SELECT d.branch_id, d.supplier_id, b.currency, -COALESCE((SELECT sum(l.bill) FROM stock_doc_lines l WHERE l.doc_id = d.id), 0)
				FROM stock_docs d JOIN branches b ON b.id = d.branch_id WHERE d.kind = 'return' AND d.status = 'posted'),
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
	if err := rowsEach(ctx, q, `SELECT w.branch_id, w.currency, w.balance,
			COALESCE((SELECT sum(x.balance) FROM wallet_accounts x WHERE x.kind = 'supplier_due' AND x.branch_id = w.branch_id
				AND x.currency = w.currency), 0)
		FROM wallet_accounts w WHERE w.kind = 'store_purchase' AND (w.balance > 0 OR w.balance <> -COALESCE((SELECT sum(x.balance)
			FROM wallet_accounts x WHERE x.kind = 'supplier_due' AND x.branch_id = w.branch_id AND x.currency = w.currency), 0))`,
		nil, func(r pgx.Rows) error {
			var b, bal, due int64
			var cur string
			if err := r.Scan(&b, &cur, &bal, &due); err != nil {
				return err
			}
			fail("W37 store %d %s: purchases %d, its suppliers' accounts add up to %d", b, cur, bal, due)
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
	// W40 no supplier journal stands apart from the documents, and none is
	// of another kind (no interest, no fees)
	if err := rowsEach(ctx, q, `SELECT j.id, j.kind FROM wallet_journals j
		WHERE (j.kind LIKE 'supplier\_%' AND NOT EXISTS (SELECT 1 FROM stock_docs d WHERE d.journal_id = j.id OR d.void_journal = j.id))
			OR (j.kind NOT LIKE 'supplier\_%' AND EXISTS (SELECT 1 FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = j.id AND w.kind IN ('supplier_due', 'store_purchase')))`, nil, func(r pgx.Rows) error {
		var id int64
		var kind string
		if err := r.Scan(&id, &kind); err != nil {
			return err
		}
		fail("W40 journal %d (%s) on a supplier's books comes from no receipt or return", id, kind)
		return nil
	}); err != nil {
		return nil, err
	}
	return bad, nil
}
