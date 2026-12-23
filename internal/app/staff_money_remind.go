package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// Money reminders (docs/STAFF_REQUEST_DESIGN.md §7.4, §17.3 request_remind),
// each once: money paid out that the person has not said they got in 3 days
// (7 days: marked for the owner); a borrowing to be paid back by tomorrow
// while they still owe; a claim or a purchase approved, money owed to the
// person and not paid in 3 days (7 days: marked late in "待付款").

const (
	moneyRemindAge = 3 * 24 * time.Hour
	moneyLateAge   = 7 * 24 * time.Hour
)

// errRemindLater rolls back a reminder mark that was not sent.
var errRemindLater = errors.New("not reminded now")

// requestPayers are who pay the staff at a store: the owners and those
// with the permission.
func requestPayers(ctx context.Context, q Querier, branchID int64) ([]int64, error) {
	conf, err := branchPerms(ctx, q, []int64{branchID})
	if err != nil {
		return nil, err
	}
	var out []int64
	err = rowsEach(ctx, q, `SELECT u.id, r.role FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id=$1 AND u.active AND u.deleted_at IS NULL ORDER BY u.id`, []any{branchID}, func(r pgx.Rows) error {
		var id int64
		var role string
		if err := r.Scan(&id, &role); err != nil {
			return err
		}
		if role == "owner" || ((role == "manager" || role == "cashier") && slices.Contains(permsFor(conf, branchID, role), PermRequestPay)) {
			out = append(out, id)
		}
		return nil
	})
	return out, err
}

// remindMoney sends the money reminders due.
func (a *App) remindMoney(ctx context.Context, now time.Time) (int, error) {
	n := 0
	// paid out, not said got in 3 days: the person
	type move struct {
		id, userID, amount int64
		cur                string
	}
	rows, err := a.DB.Query(ctx, `SELECT id, user_id, amount, currency FROM staff_money_moves WHERE kind <> 'receive' AND received_at IS NULL
		AND disputed_at IS NULL AND cancelled_at IS NULL AND reminded_at IS NULL AND created_at < $1 ORDER BY id LIMIT 500`,
		now.Add(-moneyRemindAge))
	if err != nil {
		return 0, err
	}
	moves, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (move, error) {
		var m move
		return m, r.Scan(&m.id, &m.userID, &m.amount, &m.cur)
	})
	if err != nil {
		return 0, err
	}
	for _, m := range moves {
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE staff_money_moves SET reminded_at=$2 WHERE id=$1 AND reminded_at IS NULL AND received_at IS NULL
				AND disputed_at IS NULL AND cancelled_at IS NULL`, m.id, now)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			n++
			msg := PushMessage{TitleKey: "sys.push.jc.unconfirmed", Body: fmtMoney(m.amount, m.cur), Tag: fmt.Sprintf("staff-money-%d", m.id),
				URL: "/work?tab=me&ledger=1"}
			return enqueue(ctx, tx, "push", pushJob{UserID: m.userID, Message: msg})
		})
		if err != nil {
			return n, err
		}
	}
	// a borrowing to pay back by tomorrow (the store's day) while they owe:
	// the person; a claim or a purchase owed to the person 3 days: the payers
	list, err := a.DB.Query(ctx, `SELECT `+requestCols+` FROM staff_requests r JOIN branches b ON b.id = r.branch_id
		WHERE r.status = 'approved' AND r.money_reminded_at IS NULL AND (
			(r.kind = 'advance' AND r.detail->'advance'->>'by_day' <> ''
				AND (r.detail->'advance'->>'by_day')::date <= (($1::timestamptz AT TIME ZONE b.timezone)::date + 1)
				AND EXISTS (SELECT 1 FROM staff_money_moves m WHERE m.request_id = r.id AND m.cancelled_at IS NULL)
				AND COALESCE((SELECT w.balance FROM wallet_accounts w WHERE w.kind = 'staff_due' AND w.branch_id = r.branch_id
					AND w.staff_user_id = r.user_id AND w.currency = r.currency), 0) < 0)
			OR (r.kind = 'expense' AND r.decided_at < $2)
			OR (r.kind = 'purchase' AND r.settle = 'done' AND r.done_at < $2))
		ORDER BY r.money_looked_at NULLS FIRST, r.id LIMIT 500`, now, now.Add(-moneyRemindAge))
	if err != nil {
		return n, err
	}
	reqs, err := pgx.CollectRows(list, func(r pgx.CollectableRow) (*requestRow, error) { return scanRequestRow(r) })
	if err != nil {
		return n, err
	}
	for _, r := range reqs {
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE staff_requests SET money_reminded_at=$2 WHERE id=$1 AND money_reminded_at IS NULL`, r.id, now)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			if r.kind == "advance" {
				n++
				day := r.detail.Advance.ByDay
				msg := PushMessage{TitleKey: "sys.push.jc.repay_due", Body: requestNo(r.kind, r.no) + " · " + day,
					Tag: fmt.Sprintf("request-%d", r.id), URL: "/work?tab=me&ledger=1", Args: []string{"day", day}}
				return enqueue(ctx, tx, "push", pushJob{UserID: r.userID, Message: msg})
			}
			paid, err := paidAgainst(ctx, tx, r.id)
			if err != nil {
				return err
			}
			due, err := staffDue(ctx, tx, r.branchID, r.userID, r.currency)
			if err != nil {
				return err
			}
			if may, left := requestToPay(r, paid, due); may <= 0 {
				return nil // paid in full: nothing to remind of, ever
			} else if left <= 0 {
				// what they owe the store covers it for now: not reminded, so
				// that a later turn still can be (review 5b80f72 B05-11)
				return errRemindLater
			}
			payers, err := requestPayers(ctx, tx, r.branchID)
			if err != nil {
				return err
			}
			name, err := userName(ctx, tx, r.userID)
			if err != nil {
				return err
			}
			n++
			return pushRequest(ctx, tx, payers, r, "sys.push.jc.unpaid", name, "", true)
		})
		if errors.Is(err, errRemindLater) {
			// looked at, and behind the ones not looked at yet next time: a
			// claim taken by what the person owed has no payment to come and
			// stays "later" for good; 500 of those, the oldest by number,
			// were all a turn read, and nobody after them was ever reminded
			// (review 21f1e0c B05…B08-2)
			if _, err := a.DB.Exec(ctx, `UPDATE staff_requests SET money_looked_at=$2 WHERE id=$1`, r.id, now); err != nil {
				return n, err
			}
			continue
		}
		if err != nil {
			return n, err
		}
	}
	return n, nil
}
