package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

// Leaving (docs/STAFF_REQUEST_DESIGN.md §7.7): a person asks to leave on a
// day, or the owner writes the day down for them; only the owner approves.
// The day after, they are taken off the store (leave_grant): their role,
// their shifts after the day, the rota's usual week. Their account with the
// store stays as it is: square, or "离职未结" (unsettled, the number then) for
// the owner to settle later. Nobody is taken off with money between them
// and the store without that being written down.

// ResignAsk is the last day worked.
type ResignAsk struct {
	LastDay string `json:"last_day"`
}

// ResignView is a leaving as a request shows it.
type ResignView struct {
	LastDay  string `json:"last_day"`
	Currency string `json:"currency"`
	// Due: the person's account now (+ the store owes them, − they owe)
	Due int64 `json:"due"`
	// Shifts: their shifts on the rota after the last day (given up then)
	Shifts int        `json:"shifts"`
	Done   *time.Time `json:"done_at"`
	// Unsettled: the account when they were taken off (0: square)
	Unsettled *int64 `json:"unsettled"`
}

var errStaffUnsettled = func(due int64, cur string) *Error {
	return ErrD(http.StatusConflict, "STAFF_UNSETTLED", "money is still between the store and this person",
		map[string]any{"due": due, "currency": cur})
}

// checkResign reads a leaving as asked: a day not long past, one at a time.
func checkResign(ctx context.Context, q Querier, b *rqBranch, userID int64, in *ResignAsk, skip int64, now time.Time) error {
	if in == nil {
		return ErrValidation("say the last day")
	}
	d, err := b.day(in.LastDay)
	if err != nil {
		return err
	}
	if d.Before(mustDay(b, b.today(now)).AddDate(0, 0, -rqPastDays)) {
		return ErrValidation(fmt.Sprintf("the last day at most %d days back", rqPastDays))
	}
	in.LastDay = d.Format(dayFmt)
	var open bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_requests WHERE branch_id=$1 AND user_id=$2 AND kind='resign'
		AND id <> $3 AND (status IN ('pending', 'returned') OR (status = 'approved' AND done_at IS NULL)))`, b.id, userID, skip).
		Scan(&open); err != nil {
		return err
	}
	if open {
		return ErrInvalidState("a leaving is asked already")
	}
	return nil
}

// approveResign: the person still works at the store.
func approveResign(ctx context.Context, tx pgx.Tx, b *rqBranch, r *requestRow, now time.Time) error {
	role, err := roleOf(ctx, tx, b.id, r.userID)
	if err != nil {
		return err
	}
	if role == "" {
		return ErrInvalidState("this person no longer works here")
	}
	return nil
}

// mayCallOff: an approved borrowing or purchase is called off while no
// money moved on it; a leaving while it is not carried out.
func mayCallOff(ctx context.Context, tx pgx.Tx, r *requestRow) error {
	switch r.kind {
	case "advance":
		paid, err := paidAgainst(ctx, tx, r.id)
		if err != nil {
			return err
		}
		if paid > 0 {
			return ErrInvalidState("money was paid out on it: take it back instead")
		}
	case "purchase":
		moved, err := purchaseMoved(ctx, tx, r.id)
		if err != nil {
			return err
		}
		if r.settle != "" || moved {
			return ErrInvalidState("money moved on it or it was bought: settle it instead")
		}
	case "resign":
		if r.doneAt != nil {
			return ErrInvalidState("they left already")
		}
	}
	return nil
}

func resignView(ctx context.Context, q Querier, b *rqBranch, r *requestRow, now time.Time) (*ResignView, error) {
	v := &ResignView{Currency: r.currency, Done: r.doneAt, Unsettled: r.unsettled}
	if r.detail.Resign != nil {
		v.LastDay = r.detail.Resign.LastDay
	}
	var err error
	if v.Currency == "" {
		if v.Currency, err = branchCurrency(ctx, q, r.branchID); err != nil {
			return nil, err
		}
	}
	if v.Due, err = staffDue(ctx, q, r.branchID, r.userID, v.Currency); err != nil {
		return nil, err
	}
	if r.doneAt == nil && v.LastDay != "" {
		if err := q.QueryRow(ctx, `SELECT count(*) FROM rota_shifts WHERE branch_id=$1 AND user_id=$2 AND day > $3::date`,
			r.branchID, r.userID, v.LastDay).Scan(&v.Shifts); err != nil {
			return nil, err
		}
	}
	return v, nil
}

// freeRotaFrom takes a person off a store's rota from a day on: off the
// usual week, and their shifts from then given up for the post (open).
func freeRotaFrom(ctx context.Context, tx pgx.Tx, branchID, userID int64, from string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM rota_templates WHERE branch_id=$1 AND user_id=$2`, branchID, userID); err != nil {
		return err
	}
	// open again: the post is told again (review 5b80f72 B16-7)
	_, err := tx.Exec(ctx, `UPDATE rota_shifts SET open=true, user_id=NULL, from_user_id=$2, announced_at=NULL WHERE branch_id=$1 AND user_id=$2
		AND day >= $3::date`, branchID, userID, from)
	return err
}

// leaveSquare is the owner or a manager taking someone off by hand (the
// staff page): with money between them and the store it goes only when they
// say so, and is written down as the person's leaving, unsettled (§7.7). A
// leaving approved and not carried out yet is carried out now.
func leaveSquare(ctx context.Context, tx pgx.Tx, b *rqBranch, userID int64, by *User, unsettled bool, now time.Time) error {
	cur, err := branchCurrency(ctx, tx, b.id)
	if err != nil {
		return err
	}
	// the person's account first (BALANCE_CHECK.md §6), so no payment slips
	// in between
	if _, err := tx.Exec(ctx, `SELECT 1 FROM wallet_accounts WHERE kind='staff_due' AND branch_id=$1 AND staff_user_id=$2
		AND currency=$3 FOR UPDATE`, b.id, userID, cur); err != nil {
		return err
	}
	due, err := staffDue(ctx, tx, b.id, userID, cur)
	if err != nil {
		return err
	}
	if due != 0 && !unsettled {
		return errStaffUnsettled(due, cur)
	}
	tag, err := tx.Exec(ctx, `UPDATE staff_requests SET done_at=$3, unsettled=$4, updated_at=$3 WHERE branch_id=$1 AND user_id=$2
		AND kind='resign' AND status='approved' AND done_at IS NULL`, b.id, userID, now, due)
	if err != nil || tag.RowsAffected() > 0 || due == 0 {
		return err
	}
	var merchantID int64
	if err := tx.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, b.id).Scan(&merchantID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(199, $1::int)`, b.id%2147483647); err != nil {
		return err
	}
	var no int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(max(no), 0) + 1 FROM staff_requests WHERE branch_id=$1 AND kind='resign'`, b.id).
		Scan(&no); err != nil {
		return err
	}
	det := requestDetail{Resign: &ResignAsk{LastDay: b.today(now)}}
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO staff_requests (merchant_id, branch_id, kind, no, user_id, status, approver, detail, filed_by,
			decided_by, decided_at, done_at, unsettled, currency, submitted_at, created_at, updated_at)
		VALUES ($1,$2,'resign',$3,$4,'approved','owner',$5,$6,$6,$7,$7,$8,$9,$7,$7,$7) RETURNING id`,
		merchantID, b.id, no, userID, det, by.ID, now, due, cur).Scan(&id); err != nil {
		return err
	}
	return addStep(ctx, tx, id, &by.ID, "filed", "")
}

// carryOutResigns takes off the stores the people whose last day is over
// (leave_grant, §17.3). Someone still out on a delivery goes the next time.
func (a *App) carryOutResigns(ctx context.Context, now time.Time) (int, error) {
	list, err := a.DB.Query(ctx, `SELECT `+requestCols+` FROM staff_requests r WHERE r.kind='resign' AND r.status='approved'
		AND r.done_at IS NULL ORDER BY r.id LIMIT 200`)
	if err != nil {
		return 0, err
	}
	rows, err := pgx.CollectRows(list, func(r pgx.CollectableRow) (*requestRow, error) { return scanRequestRow(r) })
	if err != nil {
		return 0, err
	}
	n := 0
	// one that fails is said and the others go on: a leaving stuck every
	// run does not hold up the ones after it (review 5b80f72 B16-32)
	var errs []error
	for _, r := range rows {
		b, err := loadRqBranch(ctx, a.DB, r.branchID)
		if err != nil {
			errs = append(errs, fmt.Errorf("leaving %d: %w", r.id, err))
			continue
		}
		if r.detail.Resign == nil || b.today(now) <= r.detail.Resign.LastDay {
			continue
		}
		err = a.inTx(ctx, func(tx pgx.Tx) error {
			r, err := lockRequestRow(ctx, tx, r.id)
			if err != nil || r.status != "approved" || r.doneAt != nil {
				return err
			}
			cur, err := branchCurrency(ctx, tx, b.id)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `SELECT 1 FROM wallet_accounts WHERE kind='staff_due' AND branch_id=$1 AND staff_user_id=$2
				AND currency=$3 FOR UPDATE`, b.id, r.userID, cur); err != nil {
				return err
			}
			due, err := staffDue(ctx, tx, b.id, r.userID, cur)
			if err != nil {
				return err
			}
			var username string
			err = tx.QueryRow(ctx, `SELECT u.username FROM user_branch_roles x JOIN users u ON u.id = x.user_id
				WHERE x.branch_id=$1 AND x.user_id=$2 FOR UPDATE OF u`, b.id, r.userID).Scan(&username)
			switch {
			case isNoRows(err):
				// taken off by hand meanwhile
			case err != nil:
				return err
			default:
				if d, err := openDeliveries(ctx, tx, r.userID, b.id); err != nil || d > 0 {
					return err
				}
				next := mustDay(b, r.detail.Resign.LastDay).AddDate(0, 0, 1).Format(dayFmt)
				if err := retireStaffTx(ctx, tx, b, r.userID, username, Actor{Type: "system"}, next, now); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE staff_requests SET done_at=$2, unsettled=$3, currency=$4, updated_at=$2 WHERE id=$1`,
				r.id, now, due, cur); err != nil {
				return err
			}
			if err := addStep(ctx, tx, r.id, nil, "left", ""); err != nil {
				return err
			}
			n++
			if due == 0 {
				return nil
			}
			// money still between them and the store: the owners settle it
			owners, err := requestApprovers(ctx, tx, b.id, r.userID, true)
			if err != nil {
				return err
			}
			name, err := userName(ctx, tx, r.userID)
			if err != nil {
				return err
			}
			return pushRequest(ctx, tx, owners, r, "sys.push.rq.left_unsettled", name, fmtMoney(due, cur), true)
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("leaving %d: %w", r.id, err))
		}
	}
	return n, errors.Join(errs...)
}
