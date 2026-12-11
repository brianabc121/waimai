package app

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// ReconStaff is the money between the store and its staff in the period
// (对账“员工往来”, docs/STAFF_REQUEST_DESIGN.md §16.3, PRICING_CHECK.md
// P7): what was paid out and taken back, at the moment it moved. Only the
// drawer's cash counts in the drawer: paid out (CashOut) leaves it, handed
// back (CashIn) comes in, and cash paid out that the payer undid because
// the person did not get it (CashBack) comes back on the day it was undone.
// Transfers and what the owner paid from their own pocket are listed only.
// Paid to a purchase's supplier (§7.3) counts the same way: from the drawer
// at the moment it was paid (SupplierCash), back in it when it was undone
// (SupplierBack).
type ReconStaff struct {
	Count    int   `json:"count"`
	CashOut  int64 `json:"cash_out"`
	CashBack int64 `json:"cash_back"`
	CashIn   int64 `json:"cash_in"`
	BankOut  int64 `json:"bank_out"`
	BankIn   int64 `json:"bank_in"`
	OwnerOut int64 `json:"owner_out"`
	OwnerIn  int64 `json:"owner_in"`
	// paid to suppliers
	SupplierCount int   `json:"supplier_count"`
	SupplierCash  int64 `json:"supplier_cash"`
	SupplierBack  int64 `json:"supplier_back"`
	SupplierBank  int64 `json:"supplier_bank"`
	SupplierOwner int64 `json:"supplier_owner"`
}

// staffRecon fills the period's staff money (the whole store only: staff
// are not a brand's).
func staffRecon(ctx context.Context, q Querier, branchID int64, w reconWin, out *ReconStaff) error {
	made := w.in("m.created_at")
	if err := q.QueryRow(ctx, `SELECT count(*),
			COALESCE(sum(m.amount) FILTER (WHERE m.way = 'cash' AND m.kind <> 'receive'), 0),
			COALESCE(sum(m.amount) FILTER (WHERE m.way = 'cash' AND m.kind = 'receive'), 0),
			COALESCE(sum(m.amount) FILTER (WHERE m.way = 'bank' AND m.kind <> 'receive'), 0),
			COALESCE(sum(m.amount) FILTER (WHERE m.way = 'bank' AND m.kind = 'receive'), 0),
			COALESCE(sum(m.amount) FILTER (WHERE m.way = 'owner' AND m.kind <> 'receive'), 0),
			COALESCE(sum(m.amount) FILTER (WHERE m.way = 'owner' AND m.kind = 'receive'), 0)
		FROM staff_money_moves m JOIN branches b ON b.id = m.branch_id
		WHERE m.branch_id = $1 AND `+made, branchID, w.from, w.to).
		Scan(&out.Count, &out.CashOut, &out.CashIn, &out.BankOut, &out.BankIn, &out.OwnerOut, &out.OwnerIn); err != nil {
		return err
	}
	if err := q.QueryRow(ctx, `SELECT COALESCE(sum(m.amount), 0) FROM staff_money_moves m JOIN branches b ON b.id = m.branch_id
		WHERE m.branch_id = $1 AND m.way = 'cash' AND m.kind <> 'receive' AND m.cancelled_at IS NOT NULL AND `+w.in("m.cancelled_at"),
		branchID, w.from, w.to).Scan(&out.CashBack); err != nil {
		return err
	}
	if err := q.QueryRow(ctx, `SELECT count(*), COALESCE(sum(s.amount) FILTER (WHERE s.way = 'cash'), 0),
			COALESCE(sum(s.amount) FILTER (WHERE s.way = 'bank'), 0), COALESCE(sum(s.amount) FILTER (WHERE s.way = 'owner'), 0)
		FROM staff_supplier_pays s JOIN branches b ON b.id = s.branch_id WHERE s.branch_id = $1 AND `+w.in("s.created_at"),
		branchID, w.from, w.to).Scan(&out.SupplierCount, &out.SupplierCash, &out.SupplierBank, &out.SupplierOwner); err != nil {
		return err
	}
	return q.QueryRow(ctx, `SELECT COALESCE(sum(s.amount), 0) FROM staff_supplier_pays s JOIN branches b ON b.id = s.branch_id
		WHERE s.branch_id = $1 AND s.way = 'cash' AND s.cancelled_at IS NOT NULL AND `+w.in("s.cancelled_at"),
		branchID, w.from, w.to).Scan(&out.SupplierBack)
}

// checkStaffMoney checks the staff's books (docs/BALANCE_CHECK.md §2,
// W28–W32) against the requests and the moves they come from.
func checkStaffMoney(ctx context.Context, q Querier) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	// W28 a person's account at a store is what their approved claims and
	// settled purchases gave them, less what was paid out to them and not
	// undone, plus what they handed back, plus what came off their pay and
	// less what went with it, plus their bonuses and less their fines in
	// effect
	if err := rowsEach(ctx, q, `WITH x AS (
			SELECT branch_id, user_id, currency, amount FROM staff_requests WHERE kind = 'expense' AND status = 'approved'
			UNION ALL SELECT branch_id, user_id, currency, spent FROM staff_requests WHERE kind = 'purchase' AND status = 'approved'
				AND settle = 'done' AND COALESCE(detail->'purchase'->>'how', '') <> 'supplier' AND spent > 0
			UNION ALL SELECT branch_id, user_id, currency, -amount FROM staff_money_moves WHERE kind <> 'receive' AND cancelled_at IS NULL
			UNION ALL SELECT branch_id, user_id, currency, amount FROM staff_money_moves WHERE kind = 'receive'
			UNION ALL SELECT branch_id, user_id, currency, deduct - with_pay FROM staff_payroll_lines WHERE undone_at IS NULL
			UNION ALL SELECT branch_id, user_id, currency, CASE level WHEN 'bonus' THEN amount ELSE -amount END FROM staff_actions
				WHERE journal_id IS NOT NULL AND reverse_journal IS NULL),
		s AS (SELECT branch_id, user_id, currency, sum(amount) AS due FROM x GROUP BY 1, 2, 3)
		SELECT COALESCE(w.branch_id, s.branch_id), COALESCE(w.staff_user_id, s.user_id), COALESCE(w.currency, s.currency),
			COALESCE(w.balance, 0), COALESCE(s.due, 0)
		FROM (SELECT branch_id, staff_user_id, currency, balance FROM wallet_accounts WHERE kind = 'staff_due') w
		FULL JOIN s ON s.branch_id = w.branch_id AND s.user_id = w.staff_user_id AND s.currency = w.currency
		WHERE COALESCE(w.balance, 0) <> COALESCE(s.due, 0)`, nil, func(r pgx.Rows) error {
		var branch, user, bal, due int64
		var cur string
		if err := r.Scan(&branch, &user, &cur, &bal, &due); err != nil {
			return err
		}
		fail("W28 store %d person %d (%s): account %d, from the claims, purchases, money moved and payroll %d", branch, user, cur, bal, due)
		return nil
	}); err != nil {
		return nil, err
	}
	// W29 the store's side: the drawer's cash and the rest are the moves of
	// that way (paid out +, handed back −, undone not at all)
	if err := rowsEach(ctx, q, `WITH s AS (
			SELECT branch_id, currency, CASE way WHEN 'cash' THEN 'store_staff_cash' ELSE 'store_staff_bank' END AS kind,
				sum(CASE WHEN kind = 'receive' THEN -amount ELSE amount END) AS net
			FROM staff_money_moves WHERE cancelled_at IS NULL GROUP BY 1, 2, 3)
		SELECT COALESCE(w.branch_id, s.branch_id), COALESCE(w.kind, s.kind), COALESCE(w.currency, s.currency),
			COALESCE(w.balance, 0), COALESCE(s.net, 0)
		FROM (SELECT branch_id, kind, currency, balance FROM wallet_accounts WHERE kind IN ('store_staff_cash', 'store_staff_bank')) w
		FULL JOIN s ON s.branch_id = w.branch_id AND s.kind = w.kind AND s.currency = w.currency
		WHERE COALESCE(w.balance, 0) <> COALESCE(s.net, 0)`, nil, func(r pgx.Rows) error {
		var branch, bal, net int64
		var kind, cur string
		if err := r.Scan(&branch, &kind, &cur, &bal, &net); err != nil {
			return err
		}
		fail("W29 store %d %s (%s): account %d, the moves %d", branch, kind, cur, bal, net)
		return nil
	}); err != nil {
		return nil, err
	}
	// W30 the store's cost is its approved claims and settled purchases
	// (never above zero); an approved claim, a settled purchase, is its
	// approved receipts, booked once; any other has no journal
	if err := rowsEach(ctx, q, `WITH s AS (SELECT branch_id, currency, sum(CASE kind WHEN 'expense' THEN amount ELSE spent END) AS cost
			FROM staff_requests WHERE status = 'approved' AND (kind = 'expense' OR (kind = 'purchase' AND settle = 'done'
				AND COALESCE(detail->'purchase'->>'how', '') <> 'supplier')) GROUP BY 1, 2)
		SELECT COALESCE(w.branch_id, s.branch_id), COALESCE(w.currency, s.currency), COALESCE(w.balance, 0), COALESCE(s.cost, 0)
		FROM (SELECT branch_id, currency, balance FROM wallet_accounts WHERE kind = 'store_staff_cost') w
		FULL JOIN s ON s.branch_id = w.branch_id AND s.currency = w.currency
		WHERE COALESCE(w.balance, 0) <> -COALESCE(s.cost, 0) OR COALESCE(w.balance, 0) > 0`, nil, func(r pgx.Rows) error {
		var branch, bal, cost int64
		var cur string
		if err := r.Scan(&branch, &cur, &bal, &cost); err != nil {
			return err
		}
		fail("W30 store %d (%s): cost account %d, approved claims and settled purchases %d", branch, cur, bal, cost)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, q, `SELECT r.id, r.status, r.amount,
			COALESCE((SELECT sum(x.amount) FROM staff_receipts x WHERE x.request_id = r.id AND x.ok), 0),
			(SELECT count(*) FROM wallet_journals j WHERE j.kind = 'staff_expense' AND j.idem_key = 'staff_expense:' || r.id),
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = r.journal_id AND w.kind = 'staff_due' AND w.staff_user_id = r.user_id AND w.branch_id = r.branch_id), 0),
			(SELECT j.kind FROM wallet_journals j WHERE j.id = r.journal_id)
		FROM staff_requests r WHERE r.kind = 'expense' AND (r.status = 'approved' OR r.journal_id IS NOT NULL)`, nil,
		func(row pgx.Rows) error {
			var id, amount, receipts, n, due int64
			var status string
			var jkind *string
			if err := row.Scan(&id, &status, &amount, &receipts, &n, &due, &jkind); err != nil {
				return err
			}
			if status != "approved" || amount != receipts || n != 1 || jkind == nil || *jkind != "staff_expense" || due != amount {
				fail("W30 claim %d (%s) of %d: approved receipts %d, %d journals, the person's account got %d", id, status, amount,
					receipts, n, due)
			}
			return nil
		}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, q, `SELECT r.id, r.status, COALESCE(r.settle, ''), COALESCE(r.detail->'purchase'->>'how', ''), r.spent,
			COALESCE((SELECT sum(x.amount) FROM staff_receipts x WHERE x.request_id = r.id AND x.ok), 0),
			(SELECT count(*) FROM wallet_journals j WHERE j.kind = 'staff_expense' AND j.idem_key = 'staff_expense:' || r.id),
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = r.journal_id AND w.kind = 'staff_due' AND w.staff_user_id = r.user_id AND w.branch_id = r.branch_id), 0),
			r.journal_id IS NOT NULL
		FROM staff_requests r WHERE r.kind = 'purchase'`, nil, func(row pgx.Rows) error {
		var id, receipts, n, due int64
		var spent *int64
		var status, settle, how string
		var booked bool
		if err := row.Scan(&id, &status, &settle, &how, &spent, &receipts, &n, &due, &booked); err != nil {
			return err
		}
		if settle == "done" && how != "supplier" && status == "approved" {
			if spent == nil || *spent != receipts || (*spent > 0 && (n != 1 || due != *spent)) || (*spent == 0 && (n != 0 || booked)) {
				fail("W30 purchase %d settled at %v: approved receipts %d, %d journals, the person's account got %d", id, spent, receipts, n, due)
			}
		} else if n != 0 || booked {
			fail("W30 purchase %d (%s, %s, %s) has a journal", id, status, settle, how)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	// W31 every move is one journal of its own kind on the person's account
	// and the store's side of its way; an undone one is one staff_reverse
	// of it; no staff journal stands without its move or claim
	if err := rowsEach(ctx, q, `SELECT m.id, m.kind, m.amount, j.kind,
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = m.journal_id AND w.kind = 'staff_due' AND w.staff_user_id = m.user_id AND w.branch_id = m.branch_id), 0),
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = m.journal_id AND w.kind = CASE m.way WHEN 'cash' THEN 'store_staff_cash' ELSE 'store_staff_bank' END), 0),
			m.cancelled_at IS NOT NULL, c.kind, c.reverses = m.journal_id,
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = m.cancel_journal AND w.kind = 'staff_due' AND w.staff_user_id = m.user_id), 0)
		FROM staff_money_moves m JOIN wallet_journals j ON j.id = m.journal_id LEFT JOIN wallet_journals c ON c.id = m.cancel_journal`,
		nil, func(r pgx.Rows) error {
			var id, amount, due, store, back int64
			var kind, jkind string
			var cancelled bool
			var ckind *string
			var rev *bool
			if err := r.Scan(&id, &kind, &amount, &jkind, &due, &store, &cancelled, &ckind, &rev, &back); err != nil {
				return err
			}
			want := -amount
			if kind == "receive" {
				want = amount
			}
			if jkind != "staff_"+kind || due != want || store != -want {
				fail("W31 move %d (%s %d): journal %s, the person's account %d, the store's side %d", id, kind, amount, jkind, due, store)
			}
			if cancelled && (ckind == nil || *ckind != "staff_reverse" || rev == nil || !*rev || back != -want) {
				fail("W31 move %d undone without its staff_reverse (the person's account got back %d)", id, back)
			}
			return nil
		}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, q, `SELECT j.id, j.kind FROM wallet_journals j
		WHERE j.kind IN ('staff_advance', 'staff_expense', 'staff_pay', 'staff_receive', 'staff_reverse', 'staff_payroll',
				'staff_reward', 'staff_fine')
			AND NOT EXISTS (SELECT 1 FROM staff_money_moves m WHERE m.journal_id = j.id OR m.cancel_journal = j.id)
			AND NOT EXISTS (SELECT 1 FROM staff_actions x WHERE x.journal_id = j.id OR x.reverse_journal = j.id)
			AND NOT EXISTS (SELECT 1 FROM staff_requests r WHERE r.journal_id = j.id)
			AND NOT EXISTS (SELECT 1 FROM staff_payroll_lines l WHERE l.journal_id = j.id OR l.undo_journal = j.id)`, nil, func(r pgx.Rows) error {
		var id int64
		var kind string
		if err := r.Scan(&id, &kind); err != nil {
			return err
		}
		fail("W31 journal %d (%s) has no move, claim, purchase, settlement, fine or bonus", id, kind)
		return nil
	}); err != nil {
		return nil, err
	}
	// W32 money paid against a request: only an approved one, to its person,
	// never more than it, of the kind it takes — a borrowing given (advance),
	// a claim paid (pay), a purchase given first up to its budget (advance)
	// and, settled, made up to what was spent (pay); a supplier paid only for
	// an approved purchase paid that way
	if err := rowsEach(ctx, q, `SELECT r.id, r.kind, r.status, r.amount, r.spent, COALESCE(r.settle, ''),
			COALESCE(r.detail->'purchase'->>'how', ''),
			COALESCE(sum(m.amount) FILTER (WHERE m.kind = 'advance'), 0), COALESCE(sum(m.amount) FILTER (WHERE m.kind = 'pay'), 0),
			bool_or(m.user_id <> r.user_id), bool_or(m.kind = 'receive')
		FROM staff_requests r JOIN staff_money_moves m ON m.request_id = r.id AND m.cancelled_at IS NULL
		GROUP BY r.id`, nil, func(row pgx.Rows) error {
		var id, amount, advanced, paid int64
		var spent *int64
		var kind, status, settle, how string
		var other, recv bool
		if err := row.Scan(&id, &kind, &status, &amount, &spent, &settle, &how, &advanced, &paid, &other, &recv); err != nil {
			return err
		}
		ok := status == "approved" && !other && !recv
		switch kind {
		case "advance":
			ok = ok && paid == 0 && advanced <= amount
		case "expense":
			ok = ok && advanced == 0 && paid <= amount
		case "purchase":
			s := int64(0)
			if spent != nil && settle == "done" {
				s = *spent
			}
			ok = ok && how != "supplier" && (how == "advance" || advanced == 0) && advanced <= amount &&
				(paid == 0 || (settle == "done" && paid <= max(0, s-advanced)))
		default:
			ok = false
		}
		if !ok {
			fail("W32 request %d (%s, %s) of %d: given first %d, paid %d (to someone else: %v)", id, kind, status, amount, advanced, paid,
				other)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, q, `SELECT s.id, r.kind, r.status, COALESCE(r.detail->'purchase'->>'how', '') FROM staff_supplier_pays s
		JOIN staff_requests r ON r.id = s.request_id WHERE s.cancelled_at IS NULL
			AND (r.kind <> 'purchase' OR r.status <> 'approved' OR COALESCE(r.detail->'purchase'->>'how', '') <> 'supplier'
				OR r.branch_id <> s.branch_id)`, nil, func(row pgx.Rows) error {
		var id int64
		var kind, status, how string
		if err := row.Scan(&id, &kind, &status, &how); err != nil {
			return err
		}
		fail("W32 supplier payment %d for a %s (%s, %s)", id, kind, status, how)
		return nil
	}); err != nil {
		return nil, err
	}
	// W33 what was settled with the wages: the store's side is every
	// settlement not undone (off the pay −, with it +); each is one
	// staff_payroll journal of its own on the person's account (none when
	// nothing moved), and an undone one is one staff_reverse of it
	if err := rowsEach(ctx, q, `WITH s AS (SELECT branch_id, currency, sum(with_pay - deduct) AS net FROM staff_payroll_lines
			WHERE undone_at IS NULL GROUP BY 1, 2)
		SELECT COALESCE(w.branch_id, s.branch_id), COALESCE(w.currency, s.currency), COALESCE(w.balance, 0), COALESCE(s.net, 0)
		FROM (SELECT branch_id, currency, balance FROM wallet_accounts WHERE kind = 'store_staff_payroll') w
		FULL JOIN s ON s.branch_id = w.branch_id AND s.currency = w.currency
		WHERE COALESCE(w.balance, 0) <> COALESCE(s.net, 0)`, nil, func(r pgx.Rows) error {
		var branch, bal, net int64
		var cur string
		if err := r.Scan(&branch, &cur, &bal, &net); err != nil {
			return err
		}
		fail("W33 store %d (%s): payroll account %d, the settlements %d", branch, cur, bal, net)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, q, `SELECT l.id, l.deduct - l.with_pay, j.kind, j.idem_key = 'staff_payroll:' || l.id,
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = l.journal_id AND w.kind = 'staff_due' AND w.staff_user_id = l.user_id AND w.branch_id = l.branch_id), 0),
			l.undone_at IS NOT NULL, c.kind, c.reverses = l.journal_id,
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = l.undo_journal AND w.kind = 'staff_due' AND w.staff_user_id = l.user_id), 0)
		FROM staff_payroll_lines l LEFT JOIN wallet_journals j ON j.id = l.journal_id LEFT JOIN wallet_journals c ON c.id = l.undo_journal`,
		nil, func(r pgx.Rows) error {
			var id, net, due, back int64
			var jkind, ckind *string
			var own, rev *bool
			var undone bool
			if err := r.Scan(&id, &net, &jkind, &own, &due, &undone, &ckind, &rev, &back); err != nil {
				return err
			}
			if net == 0 {
				if jkind != nil || ckind != nil {
					fail("W33 settlement %d moved nothing but has a journal", id)
				}
				return nil
			}
			if jkind == nil || *jkind != "staff_payroll" || own == nil || !*own || due != net {
				fail("W33 settlement %d of %d: journal %v, the person's account got %d", id, net, jkind, due)
			}
			if undone && (ckind == nil || *ckind != "staff_reverse" || rev == nil || !*rev || back != -net) {
				fail("W33 settlement %d undone without its staff_reverse (the person's account got back %d)", id, back)
			}
			return nil
		}); err != nil {
		return nil, err
	}
	// W34 nobody is taken off a store with money between them and the store
	// unless it is written down as their leaving (§7.7, "离职未结")
	if err := rowsEach(ctx, q, `SELECT w.branch_id, w.staff_user_id, w.currency, w.balance FROM wallet_accounts w
		WHERE w.kind = 'staff_due' AND w.balance <> 0
			AND NOT EXISTS (SELECT 1 FROM user_branch_roles x WHERE x.branch_id = w.branch_id AND x.user_id = w.staff_user_id)
			AND NOT EXISTS (SELECT 1 FROM staff_requests r WHERE r.branch_id = w.branch_id AND r.user_id = w.staff_user_id
				AND r.kind = 'resign' AND r.status = 'approved' AND r.done_at IS NOT NULL AND r.unsettled <> 0)`, nil,
		func(r pgx.Rows) error {
			var branch, user, bal int64
			var cur string
			if err := r.Scan(&branch, &user, &cur, &bal); err != nil {
				return err
			}
			fail("W34 store %d person %d (%s) left with %d between them and the store, not written down", branch, user, cur, bal)
			return nil
		}); err != nil {
		return nil, err
	}
	// W44 money paid against a request is in the request's own money, and a
	// person's money at a store is in one currency at a time: the store's
	// money does not change while any of it is open (codex review 08d6ec0 H05)
	if err := rowsEach(ctx, q, `SELECT m.id, m.request_id, m.currency, r.currency FROM staff_money_moves m
		JOIN staff_requests r ON r.id = m.request_id WHERE m.currency <> r.currency`, nil, func(r pgx.Rows) error {
		var move, req int64
		var cur, want string
		if err := r.Scan(&move, &req, &cur, &want); err != nil {
			return err
		}
		fail("W44 payment %d in %s against request %d in %s", move, cur, req, want)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, q, `SELECT branch_id, staff_user_id, string_agg(currency, ',' ORDER BY currency) FROM wallet_accounts
		WHERE kind = 'staff_due' AND balance <> 0 GROUP BY 1, 2 HAVING count(*) > 1`, nil, func(r pgx.Rows) error {
		var branch, user int64
		var curs string
		if err := r.Scan(&branch, &user, &curs); err != nil {
			return err
		}
		fail("W44 store %d person %d owes or is owed in more than one money: %s", branch, user, curs)
		return nil
	}); err != nil {
		return nil, err
	}
	more, err := checkActionMoney(ctx, q)
	return append(bad, more...), err
}

// checkActionMoney checks fines and bonuses against the books
// (docs/BALANCE_CHECK.md §2, W35–W36).
func checkActionMoney(ctx context.Context, q Querier) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	// W35 the store's fines account is its fines in effect (never below
	// zero), its bonuses account less its bonuses in effect (never above);
	// a fine or bonus in effect with money is one journal of its own kind on
	// the person's account; revoked in effect, one staff_reverse of it; any
	// other — a draft, explaining, waiting, recorded only — has none
	if err := rowsEach(ctx, q, `WITH s AS (SELECT branch_id, currency, CASE level WHEN 'bonus' THEN 'store_staff_reward' ELSE 'store_staff_fine' END
				AS kind, sum(CASE level WHEN 'bonus' THEN -amount ELSE amount END) AS net
			FROM staff_actions WHERE journal_id IS NOT NULL AND reverse_journal IS NULL GROUP BY 1, 2, 3)
		SELECT COALESCE(w.branch_id, s.branch_id), COALESCE(w.kind, s.kind), COALESCE(w.currency, s.currency), COALESCE(w.balance, 0),
			COALESCE(s.net, 0)
		FROM (SELECT branch_id, kind, currency, balance FROM wallet_accounts WHERE kind IN ('store_staff_reward', 'store_staff_fine')) w
		FULL JOIN s ON s.branch_id = w.branch_id AND s.kind = w.kind AND s.currency = w.currency
		WHERE COALESCE(w.balance, 0) <> COALESCE(s.net, 0) OR (COALESCE(w.kind, s.kind) = 'store_staff_fine' AND COALESCE(w.balance, 0) < 0)
			OR (COALESCE(w.kind, s.kind) = 'store_staff_reward' AND COALESCE(w.balance, 0) > 0)`, nil, func(r pgx.Rows) error {
		var branch, bal, net int64
		var kind, cur string
		if err := r.Scan(&branch, &kind, &cur, &bal, &net); err != nil {
			return err
		}
		fail("W35 store %d %s (%s): account %d, the fines or bonuses in effect %d", branch, kind, cur, bal, net)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, q, `SELECT x.id, x.level, x.status, x.how, x.amount, j.kind, j.idem_key = j.kind || ':' || x.id,
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = x.journal_id AND w.kind = 'staff_due' AND w.staff_user_id = x.user_id AND w.branch_id = x.branch_id), 0),
			c.kind, c.reverses = x.journal_id,
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = x.reverse_journal AND w.kind = 'staff_due' AND w.staff_user_id = x.user_id), 0),
			x.reverse_journal IS NOT NULL
		FROM staff_actions x LEFT JOIN wallet_journals j ON j.id = x.journal_id LEFT JOIN wallet_journals c ON c.id = x.reverse_journal
		WHERE x.level IN ('fine', 'bonus') OR x.journal_id IS NOT NULL OR x.reverse_journal IS NOT NULL`, nil, func(r pgx.Rows) error {
		var id, amount, due, back int64
		var level, status, how string
		var jkind, ckind *string
		var own, rev *bool
		var reversed bool
		if err := r.Scan(&id, &level, &status, &how, &amount, &jkind, &own, &due, &ckind, &rev, &back, &reversed); err != nil {
			return err
		}
		money := (level == "fine" || level == "bonus") && how != "record" && amount > 0
		want, kind := -amount, "staff_fine"
		if level == "bonus" {
			want, kind = amount, "staff_reward"
		}
		switch {
		case jkind == nil:
			if reversed || (status == "effective" && money) {
				fail("W35 %s %d (%s, %s %d) in effect without its journal", level, id, status, how, amount)
			}
		case !money || (status != "effective" && status != "revoked"):
			fail("W35 %s %d (%s, %s %d) has a journal", level, id, status, how, amount)
		case *jkind != kind || own == nil || !*own || due != want:
			fail("W35 %s %d of %d: journal %s, the person's account got %d", level, id, amount, *jkind, due)
		case status == "revoked" && (ckind == nil || *ckind != "staff_reverse" || rev == nil || !*rev || back != -want):
			fail("W35 %s %d revoked without its staff_reverse (the person's account got back %d)", level, id, back)
		case status == "effective" && reversed:
			fail("W35 %s %d in effect but booked back", level, id)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	// W44 money moved against a fine or bonus is in the fine's or bonus's
	// own money, like a request's (codex review 08d6ec0 H05)
	if err := rowsEach(ctx, q, `SELECT m.id, m.action_id, m.currency, x.currency FROM staff_money_moves m
		JOIN staff_actions x ON x.id = m.action_id WHERE m.currency <> x.currency`, nil, func(r pgx.Rows) error {
		var move, act int64
		var cur, want string
		if err := r.Scan(&move, &act, &cur, &want); err != nil {
			return err
		}
		fail("W44 payment %d in %s against fine or bonus %d in %s", move, cur, act, want)
		return nil
	}); err != nil {
		return nil, err
	}
	// W36 money moved against a fine or bonus in cash: a bonus paid to its
	// person, a fine handed in by its person, once it was in effect, never
	// more than it
	if err := rowsEach(ctx, q, `SELECT x.id, x.level, x.how, x.amount, x.journal_id IS NOT NULL,
			COALESCE(sum(m.amount), 0), bool_or(m.user_id <> x.user_id OR m.branch_id <> x.branch_id),
			bool_or(m.kind <> CASE x.level WHEN 'fine' THEN 'receive' ELSE 'pay' END), bool_or(m.created_at < x.effective_at)
		FROM staff_actions x JOIN staff_money_moves m ON m.action_id = x.id AND m.cancelled_at IS NULL GROUP BY x.id`, nil,
		func(r pgx.Rows) error {
			var id, amount, moved int64
			var level, how string
			var booked bool
			var other, wrong, early *bool
			if err := r.Scan(&id, &level, &how, &amount, &booked, &moved, &other, &wrong, &early); err != nil {
				return err
			}
			if !booked || how != "cash" || moved > amount || (other != nil && *other) || (wrong != nil && *wrong) ||
				(early != nil && *early) {
				fail("W36 %s %d (%s) of %d: moved %d against it (booked %v, to someone else %v, the wrong way %v, before it counted %v)",
					level, id, how, amount, moved, booked, other, wrong, early)
			}
			return nil
		}); err != nil {
		return nil, err
	}
	return bad, nil
}
