package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The month's sheet (docs/STAFF_REQUEST_DESIGN.md §7.6, "月结单"): the system
// pays no wages. For each person it lists what the borrowings agreed to come
// off the pay, their account at the month's end and now, and the month's
// work for reference (days, hours, leave, late, overtime to be paid). The
// owner pays the wages outside and writes down, person by person, what came
// off the pay or was paid with it ("已结"): one staff_payroll journal on the
// person's account and the store's store_staff_payroll. A settlement written
// down wrong is undone (staff_reverse) and written again.

const acctStaffPayroll = "store_staff_payroll" // settled with the wages: off the pay −, paid with it +

var errMonth = ErrValidation("month is YYYY-MM, not after this month")

// PayrollSettled is a settlement written down.
type PayrollSettled struct {
	ID      int64     `json:"id"`
	Deduct  int64     `json:"deduct"`
	WithPay int64     `json:"with_pay"`
	Note    string    `json:"note"`
	By      string    `json:"by"`
	At      time.Time `json:"at"`
}

// PayrollLine is one person on the month's sheet.
type PayrollLine struct {
	UserID int64  `json:"user_id"`
	Name   string `json:"name"`
	Role   string `json:"role"`
	Gone   bool   `json:"gone"`
	// Deduct: what the borrowings agreed to come off the pay this month and
	// the month's fines to come off it, less the month's bonuses to go with
	// it, no more than they owe now; WithPay: the other way round, no more
	// than the store owes them (§7.6, §8.3, §8.4)
	Deduct  int64 `json:"deduct"`
	WithPay int64 `json:"with_pay"`
	// the month's fines off the pay and bonuses with it, in effect
	Fines   int64 `json:"fines"`
	Bonuses int64 `json:"bonuses"`
	// the account at the month's end and now (+ the store owes them)
	MonthEnd int64 `json:"month_end"`
	Due      int64 `json:"due"`
	// for reference: days and hours worked, leave, the rota's marks,
	// overtime to be paid for (hours)
	Days     int     `json:"days"`
	Hours    float64 `json:"hours"`
	Overtime float64 `json:"overtime"`
	StaffTally
	Settled *PayrollSettled `json:"settled"`
}

// PayrollSheet is a store's sheet of a month.
type PayrollSheet struct {
	Month    string        `json:"month"`
	Currency string        `json:"currency"`
	Timezone string        `json:"timezone"`
	Lines    []PayrollLine `json:"lines"`
	// what the settled lines came to
	Deducted int64 `json:"deducted"`
	PaidWith int64 `json:"paid_with"`
	Settled  int   `json:"settled"`
	// CanSettle: the reader writes settlements down
	CanSettle bool `json:"can_settle"`
}

// payrollMonth reads a month of the store: its first day and the moments it
// starts and ends.
func payrollMonth(b *rqBranch, month string, now time.Time) (time.Time, time.Time, error) {
	m, err := time.ParseInLocation("2006-01", month, b.loc)
	if err != nil {
		return time.Time{}, time.Time{}, errMonth
	}
	local := now.In(b.loc)
	if m.After(time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, b.loc)) {
		return time.Time{}, time.Time{}, errMonth
	}
	return m, m.AddDate(0, 1, 0), nil
}

func mayPayroll(u *User, branchID int64) error {
	if err := mayLedger(u, branchID); err != nil {
		return err
	}
	return mayPay(u, branchID)
}

// PayrollSheetOf reads a store's sheet of a month.
func (a *App) PayrollSheetOf(ctx context.Context, u *User, branchID int64, month string, now time.Time) (*PayrollSheet, error) {
	if err := mayLedger(u, branchID); err != nil {
		return nil, err
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	start, end, err := payrollMonth(b, month, now)
	if err != nil {
		return nil, err
	}
	cur, err := branchCurrency(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := &PayrollSheet{Month: month, Currency: cur, Timezone: b.loc.String(), Lines: []PayrollLine{},
		CanSettle: mayPayroll(u, branchID) == nil}
	first := start.Format(dayFmt)
	// everyone working there, anyone with money still between them and the
	// store, and anyone settled for the month
	if err := rowsEach(ctx, a.DB, `SELECT u.id, u.display_name, COALESCE(ubr.role, ''),
			ubr.user_id IS NULL OR NOT u.active OR u.deleted_at IS NOT NULL, COALESCE(w.balance, 0),
			COALESCE((SELECT p.balance_after FROM wallet_postings p JOIN wallet_journals j ON j.id = p.journal_id
				WHERE p.account_id = w.id AND j.created_at < $4 ORDER BY p.seq DESC LIMIT 1), 0),
			l.id, l.deduct, l.with_pay, l.note, COALESCE(lb.display_name, ''), l.created_at
		FROM users u LEFT JOIN user_branch_roles ubr ON ubr.user_id = u.id AND ubr.branch_id = $1
		LEFT JOIN wallet_accounts w ON w.kind = 'staff_due' AND w.branch_id = $1 AND w.staff_user_id = u.id AND w.currency = $2
		LEFT JOIN staff_payroll_lines l ON l.branch_id = $1 AND l.user_id = u.id AND l.month = $3::date AND l.undone_at IS NULL
		LEFT JOIN users lb ON lb.id = l.by_user
		WHERE (ubr.user_id IS NOT NULL AND ubr.role <> 'owner') OR COALESCE(w.balance, 0) <> 0 OR l.id IS NOT NULL
		ORDER BY u.display_name, u.id`, []any{branchID, cur, first, end}, func(r pgx.Rows) error {
		x := PayrollLine{}
		var lid *int64
		var ld, lw *int64
		var lnote, lby *string
		var lat *time.Time
		if err := r.Scan(&x.UserID, &x.Name, &x.Role, &x.Gone, &x.Due, &x.MonthEnd, &lid, &ld, &lw, &lnote, &lby, &lat); err != nil {
			return err
		}
		if lid != nil {
			x.Settled = &PayrollSettled{ID: *lid, Deduct: *ld, WithPay: *lw, Note: *lnote, By: *lby, At: *lat}
			out.Settled++
			out.Deducted += *ld
			out.PaidWith += *lw
		}
		out.Lines = append(out.Lines, x)
		return nil
	}); err != nil {
		return nil, err
	}
	// the month's work, for reference
	type work struct {
		days    int
		minutes float64
	}
	worked := map[int64]*work{}
	if err := rowsEach(ctx, a.DB, `SELECT user_id, count(DISTINCT (started_at AT TIME ZONE $4)::date),
			COALESCE(sum(extract(epoch FROM (COALESCE(ended_at, LEAST(now(), $3)) - started_at)) / 60), 0)::float8
		FROM staff_shifts WHERE branch_id=$1 AND NOT voided AND started_at >= $2 AND started_at < $3 GROUP BY user_id`,
		[]any{branchID, start, end, b.loc.String()}, func(r pgx.Rows) error {
			var id int64
			w := &work{}
			if err := r.Scan(&id, &w.days, &w.minutes); err != nil {
				return err
			}
			worked[id] = w
			return nil
		}); err != nil {
		return nil, err
	}
	overtime := map[int64]float64{}
	if err := rowsEach(ctx, a.DB, `SELECT user_id, COALESCE(sum((detail->'overtime'->>'hours')::float8), 0) FROM staff_requests
		WHERE branch_id=$1 AND kind='overtime' AND status='approved' AND detail->'overtime'->>'pay' = 'pay'
			AND (detail->'overtime'->>'day')::date >= $2::date AND (detail->'overtime'->>'day')::date < $3::date GROUP BY user_id`,
		[]any{branchID, first, end.Format(dayFmt)}, func(r pgx.Rows) error {
			var id int64
			var h float64
			if err := r.Scan(&id, &h); err != nil {
				return err
			}
			overtime[id] = h
			return nil
		}); err != nil {
		return nil, err
	}
	tally, err := a.staffTallies(ctx, branchID, b.loc, start, end, now)
	if err != nil {
		return nil, err
	}
	money, err := moneyMonth(ctx, a.DB, branchID, start, end)
	if err != nil {
		return nil, err
	}
	plan, err := payrollPlan(ctx, a.DB, branchID, cur, start, end)
	if err != nil {
		return nil, err
	}
	for i := range out.Lines {
		x := &out.Lines[i]
		x.Deduct = plan[x.UserID]
		m := money[x.UserID]
		x.Fines, x.Bonuses = m[0], m[1]
		if net := x.Deduct + x.Fines - x.Bonuses; net >= 0 {
			x.Deduct, x.WithPay = min(net, max(0, -x.Due)), 0
		} else {
			x.Deduct, x.WithPay = 0, min(-net, max(0, x.Due))
		}
		if w := worked[x.UserID]; w != nil {
			x.Days, x.Hours = w.days, round2(w.minutes/60)
		}
		x.Overtime = round2(overtime[x.UserID])
		if t := tally[x.UserID]; t != nil {
			x.StaffTally = *t
		}
	}
	return out, nil
}

// payrollPlan is what the sheet proposes to take from each person's wages for
// loans agreed to come off them: per loan, its monthly amount, but no more
// than is still owed of that loan. The account is one balance, so what is
// owed now is read as the newest debts (what came back paid off the oldest
// first): a loan paid back long ago proposes nothing when the person owes for
// something else (review 5b80f72 B05-6). Loans paid out before end count.
//
// A fine to come off the pay is not one of those debts once its month is
// past: it came off with that month's wages (the sheet's own Fines), so what
// was paid then paid it, not the oldest debt. Read as still owed, a fine
// written after a loan took its amount off the loan every month after: 1,000
// lent at 500 a month and a fine of 100 proposed 600, 400 and then nothing,
// with 100 owed for good (review 21f1e0c B05+B06+B07+B08-1). The fines of
// the sheet's own month (from start) are still to come off, and stay.
func payrollPlan(ctx context.Context, q Querier, branchID int64, cur string, start, end time.Time) (map[int64]int64, error) {
	plan := map[int64]int64{}
	left := map[int64]int64{}        // what the person owes now, not yet matched to a debt
	ofLoan := map[[2]int64]int64{}   // person, loan: what is still owed of it
	perMonth := map[[2]int64]int64{} // person, loan: its monthly amount
	err := rowsEach(ctx, q, `SELECT a.staff_user_id, -a.balance, -p.amount,
			COALESCE(r.id, 0), COALESCE((r.detail->'advance'->>'per_month')::bigint, 0)
		FROM wallet_accounts a JOIN wallet_postings p ON p.account_id = a.id JOIN wallet_journals j ON j.id = p.journal_id
			LEFT JOIN staff_money_moves m ON m.journal_id = j.id AND m.created_at < $3
			LEFT JOIN staff_requests r ON r.id = m.request_id AND r.kind = 'advance' AND r.status = 'approved'
				AND r.detail->'advance'->>'repay' = 'payroll'
		WHERE a.kind = 'staff_due' AND a.branch_id = $1 AND a.currency = $2 AND a.balance < 0 AND p.amount < 0
			AND j.reverses IS NULL AND NOT EXISTS (SELECT 1 FROM wallet_journals x WHERE x.reverses = j.id)
			AND NOT EXISTS (SELECT 1 FROM staff_actions f WHERE f.journal_id = j.id AND f.level = 'fine' AND f.how = 'payroll'
				AND f.status = 'effective' AND f.effective_at < $4)
		ORDER BY a.staff_user_id, p.seq DESC`, []any{branchID, cur, end, start}, func(r pgx.Rows) error {
		var user, owed, debt, loan, monthly int64
		if err := r.Scan(&user, &owed, &debt, &loan, &monthly); err != nil {
			return err
		}
		if _, seen := left[user]; !seen {
			left[user] = owed
		}
		part := min(debt, left[user])
		left[user] -= part
		if loan != 0 && part > 0 {
			k := [2]int64{user, loan}
			ofLoan[k] += part
			perMonth[k] = monthly
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for k, owed := range ofLoan {
		plan[k[0]] += min(perMonth[k], owed)
	}
	return plan, nil
}

// PayrollInput is what came off a person's pay, or went with it.
type PayrollInput struct {
	UserID  int64  `json:"user_id"`
	Deduct  int64  `json:"deduct"`
	WithPay int64  `json:"with_pay"`
	Note    string `json:"note"`
}

// SettlePayroll writes down a person's month as settled with their wages:
// what came off the pay (at most what they owe) or went with it (at most
// what the store owes them), one staff_payroll journal; nothing moved is
// written down too. One Idempotency-Key, one settlement.
func (a *App) SettlePayroll(ctx context.Context, u *User, branchID int64, month string, in PayrollInput, idemKey string,
	now time.Time) (*PayrollSettled, error) {
	if err := mayPayroll(u, branchID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(idemKey) == "" {
		return nil, ErrValidation("a settlement carries an Idempotency-Key")
	}
	if in.Deduct < 0 || in.WithPay < 0 || in.Deduct > moneyMax || in.WithPay > moneyMax || (in.Deduct > 0 && in.WithPay > 0) {
		return nil, ErrValidation("either off the pay or with it, not both")
	}
	var err error
	if in.Note, err = cleanText(in.Note, 200, "the note"); err != nil {
		return nil, err
	}
	b, err := loadRqBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	start, _, err := payrollMonth(b, month, now)
	if err != nil {
		return nil, err
	}
	cur, err := branchCurrency(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("staff-payroll:%d", branchID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON([]any{month, in}), &id); err != nil || replayed {
			return err
		}
		var known bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_branch_roles WHERE branch_id=$1 AND user_id=$2 AND role <> 'owner')
			OR EXISTS (SELECT 1 FROM wallet_accounts WHERE kind='staff_due' AND branch_id=$1 AND staff_user_id=$2)`, branchID, in.UserID).
			Scan(&known); err != nil {
			return err
		}
		if !known {
			return ErrNotFound
		}
		// the person's account first (BALANCE_CHECK.md §6)
		_, due, err := staffBook(ctx, tx, acctStaffDue, branchID, in.UserID, cur)
		if err != nil {
			return err
		}
		if in.Deduct > max(0, -due) {
			return errNothingOwed(max(0, -due))
		}
		if in.WithPay > max(0, due) {
			return errPayTooMuch(max(0, due))
		}
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_payroll_lines WHERE branch_id=$1 AND month=$2::date AND user_id=$3
			AND undone_at IS NULL)`, branchID, start.Format(dayFmt), in.UserID).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return Err(http.StatusConflict, "PAYROLL_SETTLED", "this month is settled for them already: undo it first")
		}
		if err := tx.QueryRow(ctx, `SELECT nextval(pg_get_serial_sequence('staff_payroll_lines', 'id'))`).Scan(&id); err != nil {
			return err
		}
		var jid *int64
		if net := in.Deduct - in.WithPay; net != 0 {
			j, err := postStaff(ctx, tx, "staff_payroll", fmt.Sprintf("staff_payroll:%d", id), branchID, in.UserID, cur, acctStaffPayroll,
				net, Actor{Type: "staff", ID: u.ID}, month, 0)
			if err != nil {
				return err
			}
			jid = &j
		}
		if _, err := tx.Exec(ctx, `INSERT INTO staff_payroll_lines (id, branch_id, month, user_id, currency, deduct, with_pay, note, journal_id,
				by_user, idem_key, created_at) VALUES ($1,$2,$3::date,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
			id, branchID, start.Format(dayFmt), in.UserID, cur, in.Deduct, in.WithPay, in.Note, jid, u.ID, scope+":"+idemKey, now); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "staff.payroll",
			map[string]any{"line": id, "user": in.UserID, "month": month, "deduct": in.Deduct, "with_pay": in.WithPay}); err != nil {
			return err
		}
		if jid != nil {
			key, amount := "sys.push.jc.payroll_deduct", in.Deduct
			if in.WithPay > 0 {
				key, amount = "sys.push.jc.payroll_with", in.WithPay
			}
			msg := PushMessage{TitleKey: key, Body: fmtMoney(amount, cur), Tag: fmt.Sprintf("staff-payroll-%d", id),
				URL: "/work?tab=me&ledger=1", Args: []string{"month", month}}
			if err := enqueue(ctx, tx, "push", pushJob{UserID: in.UserID, Message: msg}); err != nil {
				return err
			}
		}
		return idemSave(ctx, tx, scope, idemKey, id)
	})
	if err != nil {
		return nil, err
	}
	var x PayrollSettled
	err = a.DB.QueryRow(ctx, `SELECT l.id, l.deduct, l.with_pay, l.note, COALESCE(u.display_name, ''), l.created_at
		FROM staff_payroll_lines l LEFT JOIN users u ON u.id = l.by_user WHERE l.id=$1`, id).
		Scan(&x.ID, &x.Deduct, &x.WithPay, &x.Note, &x.By, &x.At)
	return &x, err
}

// UndoPayroll undoes a settlement written down wrong (staff_reverse of its
// journal); the month is open for them again.
func (a *App) UndoPayroll(ctx context.Context, u *User, branchID, lineID int64, now time.Time) error {
	if err := mayPayroll(u, branchID); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var userID, deduct, withPay int64
		var cur string
		var jid *int64
		var undone *time.Time
		err := tx.QueryRow(ctx, `SELECT user_id, currency, deduct, with_pay, journal_id, undone_at FROM staff_payroll_lines
			WHERE id=$1 AND branch_id=$2 FOR UPDATE`, lineID, branchID).Scan(&userID, &cur, &deduct, &withPay, &jid, &undone)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil || undone != nil {
			return err
		}
		var rid *int64
		if jid != nil {
			r, err := postStaff(ctx, tx, "staff_reverse", fmt.Sprintf("staff_reverse:payroll:%d", lineID), branchID, userID, cur,
				acctStaffPayroll, withPay-deduct, Actor{Type: "staff", ID: u.ID}, "payroll undone", *jid)
			if err != nil {
				return err
			}
			rid = &r
		}
		if _, err := tx.Exec(ctx, `UPDATE staff_payroll_lines SET undone_at=$2, undo_journal=$3, undone_by=$4 WHERE id=$1`,
			lineID, now, rid, u.ID); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "staff.payroll_undo", map[string]any{"line": lineID})
	})
}
