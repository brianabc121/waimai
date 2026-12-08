package app

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// ReconStaff is the money between the store and its staff in the period
// (对账“员工往来”, docs/STAFF_REQUEST_DESIGN.md §16.3, PRICING_CHECK.md
// P9): what was paid out and taken back, at the moment it moved. Only the
// drawer's cash counts in the drawer: paid out (CashOut) leaves it, handed
// back (CashIn) comes in, and cash paid out that the payer undid because
// the person did not get it (CashBack) comes back on the day it was undone.
// Transfers and what the owner paid from their own pocket are listed only.
type ReconStaff struct {
	Count    int   `json:"count"`
	CashOut  int64 `json:"cash_out"`
	CashBack int64 `json:"cash_back"`
	CashIn   int64 `json:"cash_in"`
	BankOut  int64 `json:"bank_out"`
	BankIn   int64 `json:"bank_in"`
	OwnerOut int64 `json:"owner_out"`
	OwnerIn  int64 `json:"owner_in"`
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
	return q.QueryRow(ctx, `SELECT COALESCE(sum(m.amount), 0) FROM staff_money_moves m JOIN branches b ON b.id = m.branch_id
		WHERE m.branch_id = $1 AND m.way = 'cash' AND m.kind <> 'receive' AND m.cancelled_at IS NOT NULL AND `+w.in("m.cancelled_at"),
		branchID, w.from, w.to).Scan(&out.CashBack)
}

// checkStaffMoney checks the staff's books (docs/BALANCE_CHECK.md §2,
// W28–W32) against the requests and the moves they come from.
func checkStaffMoney(ctx context.Context, q Querier) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	// W28 a person's account at a store is what their approved claims gave
	// them, less what was paid out to them and not undone, plus what they
	// handed back
	if err := rowsEach(ctx, q, `WITH x AS (
			SELECT branch_id, user_id, currency, amount FROM staff_requests WHERE kind = 'expense' AND status = 'approved'
			UNION ALL SELECT branch_id, user_id, currency, -amount FROM staff_money_moves WHERE kind <> 'receive' AND cancelled_at IS NULL
			UNION ALL SELECT branch_id, user_id, currency, amount FROM staff_money_moves WHERE kind = 'receive'),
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
		fail("W28 store %d person %d (%s): account %d, from the claims and the money moved %d", branch, user, cur, bal, due)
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
	// W30 the store's cost is its approved claims (never above zero); an
	// approved claim is its approved receipts, booked once; any other has no
	// journal
	if err := rowsEach(ctx, q, `WITH s AS (SELECT branch_id, currency, sum(amount) AS cost FROM staff_requests
			WHERE kind = 'expense' AND status = 'approved' GROUP BY 1, 2)
		SELECT COALESCE(w.branch_id, s.branch_id), COALESCE(w.currency, s.currency), COALESCE(w.balance, 0), COALESCE(s.cost, 0)
		FROM (SELECT branch_id, currency, balance FROM wallet_accounts WHERE kind = 'store_staff_cost') w
		FULL JOIN s ON s.branch_id = w.branch_id AND s.currency = w.currency
		WHERE COALESCE(w.balance, 0) <> -COALESCE(s.cost, 0) OR COALESCE(w.balance, 0) > 0`, nil, func(r pgx.Rows) error {
		var branch, bal, cost int64
		var cur string
		if err := r.Scan(&branch, &cur, &bal, &cost); err != nil {
			return err
		}
		fail("W30 store %d (%s): cost account %d, approved claims %d", branch, cur, bal, cost)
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
		WHERE j.kind IN ('staff_advance', 'staff_expense', 'staff_pay', 'staff_receive', 'staff_reverse')
			AND NOT EXISTS (SELECT 1 FROM staff_money_moves m WHERE m.journal_id = j.id OR m.cancel_journal = j.id)
			AND NOT EXISTS (SELECT 1 FROM staff_requests r WHERE r.journal_id = j.id)`, nil, func(r pgx.Rows) error {
		var id int64
		var kind string
		if err := r.Scan(&id, &kind); err != nil {
			return err
		}
		fail("W31 journal %d (%s) has no move or claim", id, kind)
		return nil
	}); err != nil {
		return nil, err
	}
	// W32 money paid against a request: only an approved one, never more
	// than it, and to its person
	if err := rowsEach(ctx, q, `SELECT r.id, r.status, r.amount, COALESCE(sum(m.amount), 0), bool_or(m.user_id <> r.user_id)
		FROM staff_requests r JOIN staff_money_moves m ON m.request_id = r.id AND m.cancelled_at IS NULL
		GROUP BY r.id HAVING r.status <> 'approved' OR sum(m.amount) > r.amount OR bool_or(m.user_id <> r.user_id)
			OR bool_or(m.kind = 'receive') OR bool_or((m.kind = 'advance') <> (r.kind = 'advance'))`, nil, func(row pgx.Rows) error {
		var id, amount, paid int64
		var status string
		var other bool
		if err := row.Scan(&id, &status, &amount, &paid, &other); err != nil {
			return err
		}
		fail("W32 request %d (%s) of %d: paid against it %d (to someone else: %v)", id, status, amount, paid, other)
		return nil
	}); err != nil {
		return nil, err
	}
	return bad, nil
}
