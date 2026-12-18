package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash/fnv"
	"net/http"
	"time"

	"github.com/brianabc121/waimai/internal/orderno"
	"github.com/jackc/pgx/v5"
)

// 出发前核对订单号 (docs/HANDOFF_CHECK_DESIGN.md): before a delivery of the
// store's own leaves, the rider types the last 3 digits of the order number,
// printed big on the bag's ticket. Only the right digits start the
// delivery: a bag of another order, of another rider or of nobody yet is
// stopped at the counter. It keeps riders from taking the wrong bag; it is
// no lock against someone set on cheating (§9).

const (
	// checkTries wrong tries in a row make the person wait checkWaitFor
	// before typing again (Q6): no lock, no penalty.
	checkTries   = 5
	checkWaitFor = time.Minute
)

// RiderCheck is what the rider's phone gets of an order waiting at the
// counter of a store that checks (§5.1, §5.5).
type RiderCheck struct {
	// NoHead is the order number without its last 3 digits, all the rider
	// sees of it before they leave (Q7).
	NoHead string `json:"no_head"`
	// Print lets the phone check typed digits without signal (Q9): a salt
	// and the hash of the salt and the digits (checkPrint).
	Print string `json:"print"`
	// Checked: this rider typed the right digits already.
	Checked bool `json:"checked"`
	// Printed: a ticket of the order was printed (Q12).
	Printed bool `json:"printed"`
}

// HandoffCheckResult answers 3 digits typed before a delivery leaves.
type HandoffCheckResult struct {
	// OK: the order asked about is checked; from the rider's list, where
	// no order is asked about, one of the rider's own is (Checked).
	OK bool `json:"ok"`
	// Checked is the order the digits checked: the one asked about, or
	// another of the rider's own waiting at the counter (§5.4).
	Checked *HandoffOrder `json:"checked,omitempty"`
	// Choose: two or more of the rider's own orders end in these digits;
	// the rider says which bag they hold (§5.4).
	Choose []HandoffOrder `json:"choose,omitempty"`
	// Other is the order of the store the digits are of when it is not the
	// rider's: nil when they are nobody's.
	Other *HandoffOrder `json:"other,omitempty"`
	// Fails: wrong tries in a row; at checkTries the person waits until
	// WaitUntil (Q6). A try while waiting is not looked at: Waiting.
	Fails     int        `json:"fails"`
	WaitUntil *time.Time `json:"wait_until,omitempty"`
	Waiting   bool       `json:"waiting,omitempty"`
}

// HandoffOrder names an order by what the bag shows: its number of the day.
type HandoffOrder struct {
	// TaskID and OrderID: of the rider's own orders only.
	TaskID   int64  `json:"task_id,omitempty"`
	OrderID  int64  `json:"order_id,omitempty"`
	PublicNo string `json:"public_no"`
	DaySeq   *int   `json:"day_seq,omitempty"`
	SeqDay   string `json:"seq_day,omitempty"`
	SeqToday bool   `json:"seq_today,omitempty"`
	// State of an order that is not the rider's: rider (another rider has
	// it, RiderName), none (nobody has it yet), gone (it left, was
	// delivered or closed).
	State     string `json:"state,omitempty"`
	RiderName string `json:"rider_name,omitempty"`
	Bags      int    `json:"bags,omitempty"`
}

// checkTail reads 3 typed digits, of any script the order number is read
// in (orderno.Digits): "" when they are not 3 digits.
func checkTail(s string) string {
	d := orderno.Digits(s)
	if len(d) != 3 {
		return ""
	}
	return d
}

func noTail(no string) string {
	if len(no) < 3 {
		return ""
	}
	return no[len(no)-3:]
}

var errCheckDigits = ErrD(http.StatusUnprocessableEntity, "CHECK_DIGITS", "type the last 3 digits of the order number",
	map[string]any{"field": "digits"})

// checkPrint is what lets the rider's phone check typed digits without
// signal (Q9): a salt of the server's for the order, and a short hash of
// the salt and the 3 digits (FNV-1a, 32 bits), which the phone works out
// again for what is typed (web/src/handoffCheck.ts). It hides the digits
// from a glance at the screen, not from someone who tries all 1000 (§5.5).
func (a *App) checkPrint(orderID int64, tail string) string {
	m := hmac.New(sha256.New, a.Secret)
	fmt.Fprintf(m, "handoff-check:%d", orderID)
	salt := hex.EncodeToString(m.Sum(nil))[:8]
	return salt + "." + checkHash(salt, tail)
}

func checkHash(salt, tail string) string {
	h := fnv.New32a()
	h.Write([]byte(salt + tail))
	return fmt.Sprintf("%08x", h.Sum32())
}

// riderCheckable: an order a rider of the store has and not yet took, of
// the kind that is checked (Q4): goods the store delivers itself.
func riderCheckable(o *Order) bool {
	return o.Delivery != nil && o.Delivery.Status == "assigned" && o.Kind == KindGoods && o.ServiceType == "delivery" &&
		len(o.OrderNo) == orderno.Len
}

// ForRider readies orders for their rider's phone (§5.1, Q7): an order
// still at the counter of a store that checks loses the last 3 digits of
// its number and gets what the phone checks typed digits with.
func (a *App) ForRider(ctx context.Context, orders ...*Order) error {
	var branches []int64
	for _, o := range orders {
		if riderCheckable(o) {
			branches = append(branches, o.BranchID)
		}
	}
	if len(branches) == 0 {
		return nil
	}
	rows, err := a.DB.Query(ctx, `SELECT id FROM branches WHERE id = ANY($1) AND handoff_check`, branches)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	on := map[int64]bool{}
	for _, id := range ids {
		on[id] = true
	}
	for _, o := range orders {
		if !riderCheckable(o) || !on[o.BranchID] {
			continue
		}
		tail := noTail(o.OrderNo)
		o.Check = &RiderCheck{NoHead: o.OrderNo[:len(o.OrderNo)-3], Print: a.checkPrint(o.ID, tail),
			Checked: o.Delivery.CheckedAt != nil, Printed: o.TicketPrintedAt != nil}
		o.OrderNo = ""
	}
	return nil
}

// ownTask is an order of the rider's waiting at the counter of a store
// that checks.
type ownTask struct {
	HandoffOrder
	branchID int64
	tail     string
	checked  bool
}

const handoffSeqCols = `o.public_no, o.day_seq, COALESCE(to_char(o.seq_day, 'YYYY-MM-DD'), ''),
	COALESCE(o.seq_day = branch_biz_day(o.branch_id, now()), false), o.bags`

func ownCheckTasks(ctx context.Context, q Querier, riderID int64) ([]ownTask, error) {
	rows, err := q.Query(ctx, `SELECT t.id, o.id, o.branch_id, o.order_no, t.checked_at IS NOT NULL, `+handoffSeqCols+`
		FROM delivery_tasks t JOIN orders o ON o.id = t.order_id JOIN branches b ON b.id = o.branch_id
		WHERE t.rider_id = $1 AND t.status = 'assigned' AND o.kind = 'goods' AND o.service_type = 'delivery' AND b.handoff_check
		ORDER BY o.created_at, o.id`, riderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ownTask
	for rows.Next() {
		var t ownTask
		var no string
		if err := rows.Scan(&t.TaskID, &t.OrderID, &t.branchID, &no, &t.checked,
			&t.PublicNo, &t.DaySeq, &t.SeqDay, &t.SeqToday, &t.Bags); err != nil {
			return nil, err
		}
		t.tail = noTail(no)
		out = append(out, t)
	}
	return out, rows.Err()
}

// whoseDigits finds the order of these stores the digits are of when it is
// not one the rider has at the counter (§5.4): among the deliveries of the
// last 12 hours, one another rider has comes first, then one nobody has
// yet, then one that is gone. It answers the order and its store.
func whoseDigits(ctx context.Context, q Querier, branches []int64, tail string, riderID int64) (*HandoffOrder, int64, int64, error) {
	rows, err := q.Query(ctx, `SELECT o.id, o.branch_id, o.acceptance_status, o.fulfillment_status,
			COALESCE(t.status, ''), COALESCE(t.rider_id, 0), COALESCE(NULLIF(u.display_name, ''), u.username, ''), `+handoffSeqCols+`
		FROM orders o LEFT JOIN delivery_tasks t ON t.order_id = o.id LEFT JOIN users u ON u.id = t.rider_id
		WHERE o.branch_id = ANY($1) AND right(o.order_no, 3) = $2 AND o.kind = 'goods' AND o.service_type = 'delivery'
			AND (o.created_at > now() - interval '12 hours' OR o.release_at > now() - interval '12 hours')
		ORDER BY o.created_at DESC, o.id DESC LIMIT 50`, branches, tail)
	if err != nil {
		return nil, 0, 0, err
	}
	defer rows.Close()
	var best *HandoffOrder
	var bestID, bestBranch int64
	rank := 9
	for rows.Next() {
		var h HandoffOrder
		var id, branch, rider int64
		var acc, ful, task string
		if err := rows.Scan(&id, &branch, &acc, &ful, &task, &rider, &h.RiderName,
			&h.PublicNo, &h.DaySeq, &h.SeqDay, &h.SeqToday, &h.Bags); err != nil {
			return nil, 0, 0, err
		}
		r := 2
		switch {
		case task == "assigned" && rider == riderID:
			continue // the rider's own: not someone else's
		case task == "assigned":
			h.State, r = "rider", 0
		case acc == "accepted" && (ful == "none" || ful == "awaiting_handoff" || ful == "delivery_failed"):
			h.State, h.RiderName, r = "none", "", 1
		default:
			h.State, h.RiderName = "gone", ""
		}
		if r < rank {
			hh := h
			best, bestID, bestBranch, rank = &hh, id, branch, r
		}
	}
	return best, bestID, bestBranch, rows.Err()
}

// checkStreak reads the person's latest tries (Q6): how many wrong ones in
// a row count now, and, when the last of them was the one that made
// checkTries, until when they wait. Tries older than 10 minutes and those
// before a right one or before a wait no longer count.
func checkStreak(ctx context.Context, q Querier, actor Actor) (int, *time.Time, error) {
	rows, err := q.Query(ctx, `SELECT ok, tripped, created_at + make_interval(secs => $3), created_at + make_interval(secs => $3) > now()
		FROM handoff_checks WHERE actor_type = $1 AND actor_id = $2 AND created_at > now() - interval '10 minutes'
		ORDER BY id DESC LIMIT $4`, actor.Type, actor.ID, checkWaitFor.Seconds(), checkTries)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	fails := 0
	for i := 0; rows.Next(); i++ {
		var ok, tripped, waiting bool
		var until time.Time
		if err := rows.Scan(&ok, &tripped, &until, &waiting); err != nil {
			return 0, nil, err
		}
		if ok {
			break
		}
		if tripped {
			if i == 0 && waiting {
				return checkTries, &until, nil
			}
			break
		}
		fails++
	}
	return fails, nil, rows.Err()
}

// handoffTry is one try, as handoff_checks keeps it.
type handoffTry struct {
	branchID, orderID, matchedID int64
	actor                        Actor
	typed                        string
	ok, offline, tripped         bool
}

func recordTry(ctx context.Context, tx pgx.Tx, c handoffTry) (time.Time, error) {
	var at time.Time
	err := tx.QueryRow(ctx, `INSERT INTO handoff_checks (branch_id, order_id, actor_type, actor_id, typed, ok, matched_order_id, offline, tripped)
		VALUES ($1, NULLIF($2, 0::bigint), $3, NULLIF($4, 0::bigint), $5, $6, NULLIF($7, 0::bigint), $8, $9) RETURNING created_at`,
		c.branchID, c.orderID, c.actor.Type, c.actor.ID, c.typed, c.ok, c.matchedID, c.offline, c.tripped).Scan(&at)
	return at, err
}

// checkOwn marks the rider's own order checked: the digits typed are its
// ticket's. A task taken from them in between is NOT_ASSIGNED.
func (a *App) checkOwn(ctx context.Context, t ownTask, riderID int64, typed string, offline bool) error {
	actor := Actor{Type: "rider", ID: riderID}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, t.OrderID)
		if err != nil {
			return err
		}
		var status string
		var rider int64
		var checked *time.Time
		err = tx.QueryRow(ctx, `SELECT status, rider_id, checked_at FROM delivery_tasks WHERE id=$1 AND order_id=$2 FOR UPDATE`,
			t.TaskID, o.ID).Scan(&status, &rider, &checked)
		if isNoRows(err) || (err == nil && (rider != riderID || status != "assigned")) {
			return Err(http.StatusNotFound, "NOT_ASSIGNED", "this delivery is not assigned to you")
		} else if err != nil {
			return err
		}
		if _, err := recordTry(ctx, tx, handoffTry{branchID: o.BranchID, orderID: o.ID, matchedID: o.ID, actor: actor,
			typed: typed, ok: true, offline: offline}); err != nil {
			return err
		}
		if checked != nil {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE delivery_tasks SET checked_at=now(), checked_by=$2 WHERE id=$1`, t.TaskID, riderID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "handoff.checked", map[string]any{"typed": typed, "offline": offline}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: []int64{riderID}})
	})
}

// checkWrong records digits that are no order of the rider's, says whose
// they are and makes the person wait once they were wrong checkTries times
// in a row (§5.4, Q6). asked: the order the digits were typed for, none
// from the list; branch: the store to record it under when the digits are
// nobody's.
func (a *App) checkWrong(ctx context.Context, branches []int64, asked, branch int64, actor Actor, typed string,
	fails int, offline bool) (*HandoffCheckResult, error) {
	other, otherID, otherBranch, err := whoseDigits(ctx, a.DB, branches, typed, actor.ID)
	if err != nil {
		return nil, err
	}
	res := &HandoffCheckResult{Other: other, Fails: fails + 1}
	if other != nil {
		branch = otherBranch
	}
	tripped := !offline && res.Fails >= checkTries
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		at, err := recordTry(ctx, tx, handoffTry{branchID: branch, orderID: asked, matchedID: otherID, actor: actor,
			typed: typed, offline: offline, tripped: tripped})
		if err != nil {
			return err
		}
		if tripped {
			until := at.Add(checkWaitFor)
			res.WaitUntil = &until
		}
		// the order whose bag it was keeps the story (§8): "Mark typed 919,
		// stopped"; digits of nobody's go with the order they were typed for
		on := otherID
		if on == 0 {
			on = asked
		}
		detail := map[string]any{"typed": typed, "offline": offline, "tripped": tripped}
		if asked != 0 && asked != otherID {
			detail["for_order_id"] = asked
		}
		if actor.Type == "rider" {
			detail["rider_id"] = actor.ID
		}
		if err := audit(ctx, tx, branch, on, actor, "handoff.check_wrong", detail); err != nil {
			return err
		}
		// the desk hears of it at once (§6.2)
		return notify(ctx, tx, Event{BranchID: branch, OrderID: on})
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// RiderCheck checks digits typed on the rider's list (§5.2): they are
// matched against every order of theirs waiting at a counter that checks.
func (a *App) RiderCheck(ctx context.Context, riderID int64, typed string) (*HandoffCheckResult, error) {
	tail := checkTail(typed)
	if tail == "" {
		return nil, errCheckDigits
	}
	actor := Actor{Type: "rider", ID: riderID}
	fails, wait, err := checkStreak(ctx, a.DB, actor)
	if err != nil {
		return nil, err
	}
	if wait != nil {
		return &HandoffCheckResult{Fails: fails, WaitUntil: wait, Waiting: true}, nil
	}
	own, err := ownCheckTasks(ctx, a.DB, riderID)
	if err != nil {
		return nil, err
	}
	if len(own) == 0 {
		return nil, Err(http.StatusConflict, "NOTHING_TO_CHECK", "no order of yours waits at a counter that checks the ticket")
	}
	var hits []ownTask
	for _, t := range own {
		if t.tail == tail {
			hits = append(hits, t)
		}
	}
	switch {
	case len(hits) == 1:
		if err := a.checkOwn(ctx, hits[0], riderID, tail, false); err != nil {
			return nil, err
		}
		return &HandoffCheckResult{OK: true, Checked: &hits[0].HandoffOrder}, nil
	case len(hits) > 1:
		// nothing went wrong: the rider says which bag it is
		return &HandoffCheckResult{Choose: handoffOrders(hits)}, nil
	}
	return a.checkWrong(ctx, ownBranches(own), 0, own[0].branchID, actor, tail, fails, false)
}

// RiderCheckTask checks digits typed on one delivery's page (§5.3). The
// digits of another order of the rider's at the counter check that one
// instead, which is no wrong try (§5.4).
func (a *App) RiderCheckTask(ctx context.Context, taskID, riderID int64, typed string) (*HandoffCheckResult, error) {
	tail := checkTail(typed)
	if tail == "" {
		return nil, errCheckDigits
	}
	var orderID, branchID int64
	var status, no string
	var on bool
	err := a.DB.QueryRow(ctx, `SELECT o.id, o.branch_id, t.status, o.order_no,
			b.handoff_check AND o.kind = 'goods' AND o.service_type = 'delivery'
		FROM delivery_tasks t JOIN orders o ON o.id = t.order_id JOIN branches b ON b.id = o.branch_id
		WHERE t.id = $1 AND t.rider_id = $2`, taskID, riderID).Scan(&orderID, &branchID, &status, &no, &on)
	if isNoRows(err) {
		return nil, Err(http.StatusNotFound, "NOT_ASSIGNED", "this delivery is not assigned to you")
	} else if err != nil {
		return nil, err
	}
	if status == "cancelled" {
		return nil, Err(http.StatusNotFound, "NOT_ASSIGNED", "this delivery is not assigned to you")
	}
	// gone already, or nothing to check: there is nothing to stop
	if status != "assigned" || !on {
		return &HandoffCheckResult{OK: true}, nil
	}
	actor := Actor{Type: "rider", ID: riderID}
	fails, wait, err := checkStreak(ctx, a.DB, actor)
	if err != nil {
		return nil, err
	}
	if wait != nil {
		return &HandoffCheckResult{Fails: fails, WaitUntil: wait, Waiting: true}, nil
	}
	own, err := ownCheckTasks(ctx, a.DB, riderID)
	if err != nil {
		return nil, err
	}
	var this *ownTask
	var hits []ownTask
	for i, t := range own {
		switch {
		case t.TaskID == taskID:
			this = &own[i]
		case t.tail == tail:
			hits = append(hits, t)
		}
	}
	if this == nil {
		// a store that turned checking on a moment ago, read in between
		return nil, ErrInvalidState("the delivery changed: open it again")
	}
	if this.tail == tail {
		if err := a.checkOwn(ctx, *this, riderID, tail, false); err != nil {
			return nil, err
		}
		return &HandoffCheckResult{OK: true, Checked: &this.HandoffOrder}, nil
	}
	switch {
	case len(hits) == 1:
		if err := a.checkOwn(ctx, hits[0], riderID, tail, false); err != nil {
			return nil, err
		}
		return &HandoffCheckResult{Checked: &hits[0].HandoffOrder}, nil
	case len(hits) > 1:
		return &HandoffCheckResult{Choose: handoffOrders(hits)}, nil
	}
	return a.checkWrong(ctx, []int64{branchID}, orderID, branchID, actor, tail, fails, false)
}

// riderCheckOffline checks again, as a step kept on a phone without signal
// is sent, the digits the phone checked there (Q9). It does not make the
// rider wait: the phone already took them as right.
func (a *App) riderCheckOffline(ctx context.Context, taskID, riderID int64, typed string) (bool, error) {
	tail := checkTail(typed)
	if tail == "" {
		return false, errCheckDigits
	}
	own, err := ownCheckTasks(ctx, a.DB, riderID)
	if err != nil {
		return false, err
	}
	for _, t := range own {
		if t.TaskID != taskID {
			continue
		}
		if t.tail == tail {
			return true, a.checkOwn(ctx, t, riderID, tail, true)
		}
		res, err := a.checkWrong(ctx, []int64{t.branchID}, t.OrderID, t.branchID, Actor{Type: "rider", ID: riderID}, tail, 0, true)
		if err != nil {
			return false, err
		}
		return false, ErrD(http.StatusUnprocessableEntity, "CHECK_WRONG",
			"the digits are not those of this order's ticket: go back to the store", res)
	}
	// not waiting at a counter that checks (any more): pickup says why
	return true, nil
}

// checkNeeded says whether the rider must check the ticket of the locked
// order before taking it (Q2, Q4).
func checkNeeded(ctx context.Context, tx pgx.Tx, o *lockedOrder, taskID int64) (bool, error) {
	if o.Kind != KindGoods || o.ServiceType != "delivery" {
		return false, nil
	}
	var need bool
	err := tx.QueryRow(ctx, `SELECT b.handoff_check AND t.checked_at IS NULL FROM branches b, delivery_tasks t
		WHERE b.id = $1 AND t.id = $2`, o.BranchID, taskID).Scan(&need)
	return need, err
}

var errCheckRequired = Err(http.StatusConflict, "CHECK_REQUIRED",
	"check the ticket first: type the last 3 digits of the order number on the bag")

func handoffOrders(ts []ownTask) []HandoffOrder {
	out := make([]HandoffOrder, len(ts))
	for i, t := range ts {
		out[i] = t.HandoffOrder
	}
	return out
}

func ownBranches(ts []ownTask) []int64 {
	var out []int64
	seen := map[int64]bool{}
	for _, t := range ts {
		if !seen[t.branchID] {
			seen[t.branchID] = true
			out = append(out, t.branchID)
		}
	}
	return out
}

// TicketPrinted records that a ticket of the order was printed (Q12): the
// rider of an order at the counter is told when there is none yet.
func (a *App) TicketPrinted(ctx context.Context, orderID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var branch int64
		err := tx.QueryRow(ctx, `UPDATE orders SET ticket_printed_at = now() WHERE id = $1 RETURNING branch_id`, orderID).Scan(&branch)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT rider_id FROM delivery_tasks WHERE order_id = $1 AND status = 'assigned'`, orderID)
		if err != nil {
			return err
		}
		riders, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branch, OrderID: orderID, RiderIDs: riders})
	})
}

// setHandoffCheckTx turns the store's check on or off (Q2). The riders with
// orders at the counter hear of it: their phones show or hide the box.
func setHandoffCheckTx(ctx context.Context, tx pgx.Tx, branchID int64, on bool, actor Actor) error {
	tag, err := tx.Exec(ctx, `UPDATE branches SET handoff_check=$2 WHERE id=$1`, branchID, on)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := audit(ctx, tx, branchID, 0, actor, "dispatch.handoff_check", map[string]any{"on": on}); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT rider_id FROM delivery_tasks WHERE branch_id = $1 AND status = 'assigned'`, branchID)
	if err != nil {
		return err
	}
	riders, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: branchID, RiderIDs: riders})
}
