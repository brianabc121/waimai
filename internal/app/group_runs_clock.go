package app

// The 商家拼单 clock (docs/MERCHANT_GROUP_ORDER_DESIGN.md §8): at a run's
// deadline, or when the store closes it now, its orders are accepted
// together when it has what it needs, or each refused as the store refuses
// an order when it does not (SJ23, SJ37). A run called off has each of its
// orders refused, or cancelled once accepted.

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// runsPerTick: so many runs are closed in one tick at most
const runsPerTick = 20

// runRetryMinutes: an order of a run called off that could not be closed is
// tried again this long after
const runRetryMinutes = 10

// runToClose is the SQL of an order of a run that is off (cancelled, or not
// gone ahead) and still to be closed: nobody took it yet, or it is accepted
// and still at the store (closeRun).
const runToClose = `(o.acceptance_status = 'pending'
	OR o.acceptance_status = 'accepted' AND o.fulfillment_status IN ('none', 'awaiting_handoff', 'awaiting_pickup'))`

// RunGroupRunClock closes the runs whose deadline came and finishes those
// whose orders were not all answered yet (one the store's accept refused
// is left to the order desk: it is answered by hand there). Of a run that is
// off it closes whatever is left at the store, accepted ones too, until none
// is: the run said it is off to everyone (SJ37; review d70f746 B43-2). A closed run
// whose orders are all finished, handed over, left at the shelf or brought
// back and closed, is done (送完, SJ29–SJ30).
func (a *App) RunGroupRunClock(ctx context.Context) (int, error) {
	// the weekly plans whose hour came start their runs (SJ33, group_run_places.go)
	// one plan or one run that fails is said at the end, and holds up none
	// of the others, of any store (review d70f746 B43-5)
	made, planErr := a.runPlacePlans(ctx)
	errs := []error{planErr}
	if _, err := a.DB.Exec(ctx, `UPDATE group_runs r SET status='done', updated_at=now()
		WHERE r.status = 'closed' AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.group_run_id = r.id
		  AND o.acceptance_status IN ('pending', 'accepted') AND o.completed_at IS NULL)`); err != nil {
		errs = append(errs, err)
	}
	rows, err := a.DB.Query(ctx, `SELECT r.id FROM group_runs r
		WHERE (r.status = 'open' AND r.closes_at <= now())
		   OR (r.status = 'closed' AND r.ended_at > now() - interval '1 day' AND EXISTS (
		        SELECT 1 FROM orders o WHERE o.group_run_id = r.id AND o.acceptance_status = 'pending' AND o.accept_deadline > now()
		          AND NOT `+runPayWaitsSQL+`
		          AND NOT EXISTS (SELECT 1 FROM audit_logs l WHERE l.order_id = o.id AND l.action = 'group_run.stuck')))
		   OR (r.status IN ('failed', 'cancelled') AND r.ended_at > now() - interval '8 days' AND EXISTS (
		        SELECT 1 FROM orders o WHERE o.group_run_id = r.id AND `+runToClose+`
		          AND NOT EXISTS (SELECT 1 FROM audit_logs l WHERE l.order_id = o.id AND l.action = 'group_run.stuck'
		            AND COALESCE((l.detail->>'last')::timestamptz, l.created_at) > now() - make_interval(mins => $2))))
		ORDER BY r.closes_at LIMIT $1`, runsPerTick, runRetryMinutes)
	if err != nil {
		return made, errors.Join(append(errs, err)...)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return made, errors.Join(append(errs, err)...)
	}
	n := made
	for _, id := range ids {
		m, err := a.closeRun(ctx, id, Actor{Type: "system"})
		n += m
		if err != nil {
			errs = append(errs, fmt.Errorf("run %d: %w", id, err))
		}
	}
	return n, errors.Join(errs...)
}

// closeRun ends taking orders on a run whose deadline came (or that was
// called off) and answers each of its orders, one transaction each. by
// is who called it off, on each order it closes (review d70f746 B43-25);
// the clock, or a deadline closing it, is the system. It returns how many
// it answered.
func (a *App) closeRun(ctx context.Context, id int64, by Actor) (int, error) {
	var r *runRow
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// behind every order being placed on it (checkRun)
		if err := runLock(ctx, tx, id); err != nil {
			return err
		}
		var err error
		if r, err = loadRun(ctx, tx, id, true); err != nil {
			return err
		}
		if r.status != "open" {
			return nil
		}
		// by the database's clock, which "close it now" wrote the deadline by:
		// this server's, a little behind, left it open (review d70f746 B43-24)
		var open bool
		if err := tx.QueryRow(ctx, `SELECT closes_at > clock_timestamp() FROM group_runs WHERE id=$1`, id).Scan(&open); err != nil || open {
			return err
		}
		n, goods, err := runCountsMet(ctx, tx, id, r.pay)
		if err != nil {
			return err
		}
		met := (r.needOrders == nil || n >= *r.needOrders) && (r.needAmount == nil || goods >= *r.needAmount)
		r.status, r.endReason = "closed", ""
		if !met {
			r.status = "failed"
			if r.needOrders != nil {
				r.endReason = fmt.Sprintf("没凑够 %d 单", *r.needOrders)
			} else {
				r.endReason = "没凑够成团金额"
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE group_runs SET status=$2, end_reason=$3, ended_at=now(), updated_at=now() WHERE id=$1`,
			id, r.status, r.endReason); err != nil {
			return err
		}
		// an order the clock cannot answer is the order desk's from now. One
		// locked (lines being added, a transfer being looked at) keeps its
		// time, after the deadline: this waits for no order behind the
		// run's lock, as those take the lock after the order's
		if _, err := tx.Exec(ctx, `UPDATE orders SET accept_deadline = now() + make_interval(mins => b.accept_timeout_minutes)
			FROM branches b WHERE b.id = orders.branch_id AND orders.id IN (SELECT x.id FROM orders x
				WHERE x.group_run_id=$1 AND x.acceptance_status='pending' FOR UPDATE SKIP LOCKED)`, id); err != nil {
			return err
		}
		// a grey line in the groups it was sent to (SJ23)
		if err := a.runEndLine(ctx, tx, r, n); err != nil {
			return err
		}
		return notifyRun(ctx, tx, r)
	})
	if err != nil || r == nil {
		return 0, err
	}
	var orders []int64
	switch r.status {
	case "closed":
		orders, err = runOrders(ctx, a.DB, id, `o.acceptance_status = 'pending'`)
	case "failed", "cancelled":
		orders, err = runOrders(ctx, a.DB, id, runToClose)
	default:
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	sys := Actor{Type: "system"}
	done := 0
	for _, oid := range orders {
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			o, err := lockOrder(ctx, tx, oid)
			if err != nil {
				return err
			}
			switch {
			case r.status == "closed" && o.Acceptance == "pending" && r.pay == "first":
				// paid: with the others; a transfer to look at: the
				// store's (DecideRunPay); nothing: cancelled (SJ47)
				paid, waits, err := runPaidAtLock(ctx, tx, oid)
				if err != nil {
					return err
				}
				switch {
				case paid:
					return a.acceptTx(ctx, tx, o, sys)
				case waits:
					return nil
				}
				return a.closeOrder(ctx, tx, o, "cancelled", runUnpaidWhy, sys)
			case r.status == "closed" && o.Acceptance == "pending":
				return a.acceptTx(ctx, tx, o, sys)
			case r.status == "closed":
				// answered since the list was read: the clock and the store
				// ending it by hand close a run at once, and what the one
				// accepted is not for the other to cancel
				return nil
			case o.Acceptance == "pending":
				return a.closeOrder(ctx, tx, o, "rejected", runWhy(r), by)
			case o.Acceptance == "accepted":
				switch o.Fulfillment {
				case "none", "awaiting_handoff", "awaiting_pickup":
					return a.closeOrder(ctx, tx, o, "cancelled", runWhy(r), by)
				}
			}
			return nil
		})
		if err != nil {
			// left to the order desk, once; of a run that is off, tried again
			// in a while (RunGroupRunClock)
			why := err.Error()
			if err := a.inTx(ctx, func(tx pgx.Tx) error {
				// one line an order says it, with how often it was tried and
				// when last: a line each ten minutes for eight days was a
				// thousand of them (review bea0966 B34…B44-8)
				tag, err := tx.Exec(ctx, `UPDATE audit_logs SET detail = detail || jsonb_build_object('error', $2::text,
						'tries', COALESCE((detail->>'tries')::int, 1) + 1, 'last', now())
					WHERE id = (SELECT max(id) FROM audit_logs WHERE order_id = $1 AND action = 'group_run.stuck')`, oid, why)
				if err != nil || tag.RowsAffected() > 0 {
					return err
				}
				return audit(ctx, tx, r.branchID, oid, sys, "group_run.stuck", map[string]any{"error": why})
			}); err != nil {
				return done, err
			}
			continue
		}
		done++
	}
	return done, nil
}

// runWhy is the reason an order of a run is refused with.
func runWhy(r *runRow) string {
	if r.status == "cancelled" {
		return "拼单取消：" + r.endReason
	}
	return "拼单不成团：" + r.endReason
}

// runOrders lists a run's orders that match where, by their number.
func runOrders(ctx context.Context, q Querier, id int64, where string) ([]int64, error) {
	rows, err := q.Query(ctx, `SELECT o.id FROM orders o WHERE o.group_run_id=$1 AND `+where+` ORDER BY o.run_no`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}
