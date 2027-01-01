package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/fnv"
	"maps"
	"math"
	"net/http"
	"slices"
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
//
// docs/RIDER_VERIFY_DESIGN.md: an order given to a rider is theirs at once,
// and the right digits are the departure itself, with no second step. Until
// then their phone gets nothing of the customer (lockForRider), and the two
// have no conversation (riderThread.atCounter).

const (
	// checkTries wrong tries in a row make the person wait checkWaitFor
	// before typing again (Q6): no lock, no penalty.
	checkTries   = 5
	checkWaitFor = time.Minute
)

// RiderCheck is what the rider's phone gets of an order waiting at the
// counter of a store that checks (§5.1, §5.5). An order that has it is
// locked: the customer's details come once the digits are typed.
type RiderCheck struct {
	// NoHead is the order number without its last 3 digits, all the rider
	// sees of it before they leave (Q7).
	NoHead string `json:"no_head"`
	// Print lets the phone check typed digits without signal (Q9): a salt
	// and the hash of the salt and the digits (checkPrint).
	Print string `json:"print"`
	// Printed: a ticket of the order was printed (Q12).
	Printed bool `json:"printed"`
	// DistanceM is about how far it is from the store, to the nearest half a
	// kilometre and never less: with the delivery area all the rider sees of
	// where it goes (docs/RIDER_VERIFY_DESIGN.md §3.1). None without a pin.
	DistanceM int `json:"distance_m,omitempty"`
	// Promise is when it was promised to the customer, as the dispatch desk
	// has it: which of the bags at the counter goes first.
	Promise *time.Time `json:"promise,omitempty"`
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
	// RunNo: of a 商家拼单's order, its number on the bag's label ("拼单 07",
	// docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ28)
	RunNo int `json:"run_no,omitempty"`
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
// its number and everything of its customer (lockForRider), and gets what
// the phone checks typed digits with.
func (a *App) ForRider(ctx context.Context, orders ...*Order) error {
	// and the rule for change stored at the door on the customer's yes
	// (docs/CHANGE_TO_BALANCE_DESIGN.md §4.4)
	if err := a.doorRules(ctx, orders); err != nil {
		return err
	}
	// a bag of a 商家拼单 to one place: where it goes and is left (SJ29, SJ30)
	if err := a.runTrips(ctx, orders); err != nil {
		return err
	}
	var branches []int64
	for _, o := range orders {
		if riderCheckable(o) {
			branches = append(branches, o.BranchID)
		}
	}
	if len(branches) == 0 {
		return nil
	}
	on := map[int64]*LatLng{}
	err := rowsEach(ctx, a.DB, `SELECT id, lat, lng FROM branches WHERE id = ANY($1) AND handoff_check`, []any{branches}, func(r pgx.Rows) error {
		var id int64
		var lat, lng *float64
		if err := r.Scan(&id, &lat, &lng); err != nil {
			return err
		}
		on[id] = nil
		if lat != nil && lng != nil {
			on[id] = &LatLng{*lat, *lng}
		}
		return nil
	})
	if err != nil {
		return err
	}
	locked := map[int64]*RiderCheck{}
	for _, o := range orders {
		store, checks := on[o.BranchID]
		if !riderCheckable(o) || !checks {
			continue
		}
		tail := noTail(o.OrderNo)
		o.Check = &RiderCheck{NoHead: o.OrderNo[:len(o.OrderNo)-3], Print: a.checkPrint(o.ID, tail), Printed: o.TicketPrintedAt != nil}
		if store != nil && o.DestLat != nil && o.DestLng != nil {
			o.Check.DistanceM = roughly(metresBetween(*store, LatLng{*o.DestLat, *o.DestLng}))
		}
		lockForRider(o)
		locked[o.ID] = o.Check
	}
	if len(locked) == 0 {
		return nil
	}
	return rowsEach(ctx, a.DB, `SELECT o.id, `+promiseSQL+`
		FROM orders o JOIN branches br ON br.id = o.branch_id LEFT JOIN delivery_zones z ON z.id = o.zone_id
		WHERE o.id = ANY($1)`, []any{slices.Collect(maps.Keys(locked))}, func(r pgx.Rows) error {
		var id int64
		var at time.Time
		if err := r.Scan(&id, &at); err != nil {
			return err
		}
		locked[id].Promise = &at
		return nil
	})
}

// roughly is a distance to the nearest half a kilometre, half a kilometre
// at least: how far, not where.
func roughly(m float64) int {
	return max(500, int(math.Round(m/500))*500)
}

// lockForRider takes off an order what its rider gets only once they typed
// the digits of its ticket (docs/RIDER_VERIFY_DESIGN.md §3.1): who the
// customer is and how to reach them, where they are, and what they wrote. A
// new field of the order that says any of it belongs here too; which bag,
// what is in it, the delivery area and what to take at the door stay.
func lockForRider(o *Order) {
	o.OrderNo = ""
	o.CustomerName, o.CustomerPhone, o.CustomerPhoneRaw, o.ContactPin = "", "", "", ""
	o.ContactPhone, o.ContactTitle, o.ContactWechat, o.ContactTelegram, o.ContactLine, o.ContactWhatsapp = "", "", "", "", "", ""
	o.AddressLine, o.PlaceName, o.PlaceID, o.AddressUnit, o.AddressNote, o.AddressPhoto = "", "", "", "", "", false
	o.DestLat, o.DestLng, o.ZoneDistanceM, o.OldAddress, o.RunTrip = nil, nil, nil, nil, nil
	o.Note, o.StaffNote, o.PaymentNote, o.PayCheckNote, o.MemberNo = "", "", "", "", nil
	o.Aftersale, o.ChangeRequest, o.RiderChat = nil, nil, nil
	if o.Swap != nil {
		o.Swap.Address = ""
	}
	// that the store changed the address or the name, not to what
	if o.Changed != nil {
		o.Changed.Diff = nil
	}
}

// lockedSQL says, of an order o of a store b, whether the rider of the
// argument has it and has not typed its digits, or no longer has it without
// ever having had it on the road: what is sent to their phone names nothing
// of the customer (§3.2).
const lockedSQL = `(b.handoff_check AND o.kind = 'goods' AND o.service_type = 'delivery'
	AND NOT EXISTS (SELECT 1 FROM delivery_tasks k WHERE k.order_id = o.id AND k.rider_id = $2 AND k.picked_up_at IS NOT NULL))`

// riderLocked: lockedSQL for one order and rider.
func riderLocked(ctx context.Context, q Querier, orderID, riderID int64) (bool, error) {
	var locked bool
	err := q.QueryRow(ctx, `SELECT `+lockedSQL+` FROM orders o JOIN branches b ON b.id = o.branch_id WHERE o.id = $1`,
		orderID, riderID).Scan(&locked)
	return locked, err
}

// ownTask is an order of the rider's waiting at the counter of a store
// that checks.
type ownTask struct {
	HandoffOrder
	branchID int64
	tail     string
}

const handoffSeqCols = `o.public_no, o.day_seq, COALESCE(to_char(o.seq_day, 'YYYY-MM-DD'), ''),
	COALESCE(o.seq_day = branch_biz_day(o.branch_id, now()), false), COALESCE(o.bags, 0), COALESCE(o.run_no, 0)`

func ownCheckTasks(ctx context.Context, q Querier, riderID int64) ([]ownTask, error) {
	rows, err := q.Query(ctx, `SELECT t.id, o.id, o.branch_id, o.order_no, `+handoffSeqCols+`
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
		if err := rows.Scan(&t.TaskID, &t.OrderID, &t.branchID, &no,
			&t.PublicNo, &t.DaySeq, &t.SeqDay, &t.SeqToday, &t.Bags, &t.RunNo); err != nil {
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
			&h.PublicNo, &h.DaySeq, &h.SeqDay, &h.SeqToday, &h.Bags, &h.RunNo); err != nil {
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
// a row count now, and, when one of them made checkTries and its minute is
// not over, until when they wait. Tries older than 10 minutes and those
// before a right one or before a wait no longer count. The wait stands
// whatever was tried after it: read only off the latest try, a wrong try
// sent as a step kept without signal (which never waited) put it out, and
// there was no end of tries (review 21f1e0c B37-5).
func checkStreak(ctx context.Context, q Querier, actor Actor) (int, *time.Time, error) {
	actor = triedBy(actor)
	var until *time.Time
	if err := q.QueryRow(ctx, `SELECT max(created_at) + make_interval(secs => $3) FROM handoff_checks
		WHERE actor_type = $1 AND actor_id = $2 AND tripped AND created_at + make_interval(secs => $3) > now()`,
		actor.Type, actor.ID, checkWaitFor.Seconds()).Scan(&until); err != nil {
		return 0, nil, err
	}
	if until != nil {
		return checkTries, until, nil
	}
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
	ok, offline                  bool
}

// triedAs is what a try counted as: how many wrong ones in a row with it,
// and, when it made checkTries, until when the person waits.
type triedAs struct {
	fails int
	until *time.Time
}

// triedBy is who a try is kept under: the calls of an open API key apart
// from the people of the store (actor_type key, the key's user).
func triedBy(a Actor) Actor {
	if a.Via == "api" {
		return Actor{Type: "key", ID: a.ID}
	}
	return a
}

// recordTry keeps a try, right or wrong, one of a person's after another: the
// tries before it are read again here, under a lock of the person's own.
// Read before only, tries sent at once all saw none wrong, and none of them
// waited: the thousand there are went through in one go (review d70f746
// B37-6). Who waits by now is refused, a right try too.
//
// The orders come before the person's lock, always: a right try has its
// order locked already, a wrong one asked for it only with its line, and the
// two sent together waited for each other (review bea0966 B37-3).
func recordTry(ctx context.Context, tx pgx.Tx, c handoffTry) (triedAs, error) {
	c.actor = triedBy(c.actor)
	var out triedAs
	if _, err := tx.Exec(ctx, `SELECT 1 FROM orders WHERE id = ANY($1) ORDER BY id FOR KEY SHARE`, []int64{c.orderID, c.matchedID}); err != nil {
		return out, err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('handoff-tries:' || $1::text || ':' || ($2::bigint)::text))`,
		c.actor.Type, c.actor.ID); err != nil {
		return out, err
	}
	fails, wait, err := checkStreak(ctx, tx, c.actor)
	if err != nil {
		return out, err
	}
	if wait != nil {
		return out, errCheckWait(wait)
	}
	if !c.ok {
		out.fails = fails + 1
	}
	var at time.Time
	if err := tx.QueryRow(ctx, `INSERT INTO handoff_checks (branch_id, order_id, actor_type, actor_id, typed, ok, matched_order_id, offline, tripped, created_at)
		VALUES ($1, NULLIF($2, 0::bigint), $3, NULLIF($4, 0::bigint), $5, $6, NULLIF($7, 0::bigint), $8, $9, clock_timestamp()) RETURNING created_at`,
		c.branchID, c.orderID, c.actor.Type, c.actor.ID, c.typed, c.ok, c.matchedID, c.offline, out.fails >= checkTries).Scan(&at); err != nil {
		return out, err
	}
	if out.fails >= checkTries {
		until := at.Add(checkWaitFor)
		out.until = &until
	}
	return out, nil
}

// waitingRes is the answer to a rider who waits, asked in the rider's app:
// the wait, not an error; nil when err is something else.
func waitingRes(err error) *HandoffCheckResult {
	var e *Error
	if !errors.As(err, &e) || e.Code != "CHECK_WAIT" {
		return nil
	}
	d, _ := e.Details.(map[string]any)
	until, _ := d["wait_until"].(*time.Time)
	return &HandoffCheckResult{Fails: checkTries, WaitUntil: until, Waiting: true}
}

// orWaiting answers a try that came to a wait in the meantime with the wait.
func orWaiting(res *HandoffCheckResult, err error) (*HandoffCheckResult, error) {
	if w := waitingRes(err); w != nil {
		return w, nil
	}
	return res, err
}

// checkOwn is the rider leaving with their own order: the digits typed are
// its ticket's, and that is the departure (docs/RIDER_VERIFY_DESIGN.md §2),
// all in one transaction. A task taken from them in between is
// NOT_ASSIGNED; an order that is being packed again ITEMS_NOT_READY, and the
// try is not kept.
func (a *App) checkOwn(ctx context.Context, t ownTask, riderID int64, typed string, offline bool) error {
	actor := Actor{Type: "rider", ID: riderID}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, t.OrderID)
		if err != nil {
			return err
		}
		var status string
		var rider int64
		err = tx.QueryRow(ctx, `SELECT status, rider_id FROM delivery_tasks WHERE id=$1 AND order_id=$2 FOR UPDATE`,
			t.TaskID, o.ID).Scan(&status, &rider)
		if isNoRows(err) || (err == nil && (rider != riderID || status != "assigned")) {
			return Err(http.StatusNotFound, "NOT_ASSIGNED", "this delivery is not assigned to you")
		} else if err != nil {
			return err
		}
		if err := mayDeliver(ctx, tx, riderID, o.BranchID); err != nil {
			return err
		}
		if _, err := recordTry(ctx, tx, handoffTry{branchID: o.BranchID, orderID: o.ID, matchedID: o.ID, actor: actor,
			typed: typed, ok: true, offline: offline}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE delivery_tasks SET checked_at=now(), checked_by=$2 WHERE id=$1`, t.TaskID, riderID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "handoff.checked", map[string]any{"typed": typed, "offline": offline}); err != nil {
			return err
		}
		if err := a.handoff(ctx, tx, o, actor); err != nil {
			return err
		}
		// a rider who sets off without clocking on is at work all the same
		return autoClockOn(ctx, tx, riderID, o.BranchID)
	})
}

// checkWrong records digits that are no order of the rider's, says whose
// they are and makes the person wait once they were wrong checkTries times
// in a row (§5.4, Q6; recordTry counts them). asked: the order the digits were typed for, none
// from the list; branch: the store to record it under when the digits are
// nobody's.
func (a *App) checkWrong(ctx context.Context, branches []int64, asked, branch int64, actor Actor, typed string,
	offline bool) (*HandoffCheckResult, error) {
	// a rider's own orders at the counter are not someone else's bag
	self := int64(0)
	if actor.Type == "rider" {
		self = actor.ID
	}
	other, otherID, otherBranch, err := whoseDigits(ctx, a.DB, branches, typed, self)
	if err != nil {
		return nil, err
	}
	res := &HandoffCheckResult{Other: other}
	if other != nil {
		branch = otherBranch
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		tried, err := recordTry(ctx, tx, handoffTry{branchID: branch, orderID: asked, matchedID: otherID, actor: actor,
			typed: typed, offline: offline})
		if err != nil {
			return err
		}
		res.Fails, res.WaitUntil = tried.fails, tried.until
		tripped := tried.until != nil
		// the order whose bag it was keeps the story (§8): "Mark typed 919,
		// stopped"; digits of nobody's go with the order they were typed for
		on := otherID
		if on == 0 {
			on = asked
		}
		// matched: the line is on the order whose bag it was
		detail := map[string]any{"typed": typed, "offline": offline, "tripped": tripped, "matched": otherID != 0}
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
// The order they are of leaves with the rider (checkOwn).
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
			return orWaiting(nil, err)
		}
		return &HandoffCheckResult{OK: true, Checked: &hits[0].HandoffOrder}, nil
	case len(hits) > 1:
		// nothing went wrong: the rider says which bag it is
		return &HandoffCheckResult{Choose: handoffOrders(hits)}, nil
	}
	return orWaiting(a.checkWrong(ctx, ownBranches(own), 0, own[0].branchID, actor, tail, false))
}

// RiderCheckTask checks digits typed on one delivery's page (§5.3): the
// right ones and the order leaves with the rider. The digits of another
// order of the rider's at the counter are the bag in their hand: that one
// leaves instead, which is no wrong try (§5.4).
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
			return orWaiting(nil, err)
		}
		return &HandoffCheckResult{OK: true, Checked: &this.HandoffOrder}, nil
	}
	switch {
	case len(hits) == 1:
		if err := a.checkOwn(ctx, hits[0], riderID, tail, false); err != nil {
			return orWaiting(nil, err)
		}
		return &HandoffCheckResult{Checked: &hits[0].HandoffOrder}, nil
	case len(hits) > 1:
		return &HandoffCheckResult{Choose: handoffOrders(hits)}, nil
	}
	return orWaiting(a.checkWrong(ctx, []int64{branchID}, orderID, branchID, actor, tail, false))
}

// riderCheckOffline checks again, as a step kept on a phone without signal
// is sent, the digits the phone checked there (Q9). Digits that are wrong
// here were not checked by the phone, and count as tries like any other.
// The minute's wait after checkTries wrong ones holds for this way too, for
// right digits as well: the phone sends the step again once it is over
// (docs/reviews/KNOWN.md B37-5).
func (a *App) riderCheckOffline(ctx context.Context, taskID, riderID int64, typed string) (bool, error) {
	tail := checkTail(typed)
	if tail == "" {
		return false, errCheckDigits
	}
	_, wait, err := checkStreak(ctx, a.DB, Actor{Type: "rider", ID: riderID})
	if err != nil {
		return false, err
	}
	if wait != nil {
		return false, errCheckWait(wait)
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
		res, err := a.checkWrong(ctx, []int64{t.branchID}, t.OrderID, t.branchID, Actor{Type: "rider", ID: riderID}, tail, true)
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
	var was bool
	err := tx.QueryRow(ctx, `SELECT handoff_check FROM branches WHERE id=$1 FOR UPDATE`, branchID).Scan(&was)
	if isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	// a chain's head office may lock it for every store (§7, 设置下发)
	if err := checkHQLocks(ctx, tx, branchID, map[string]SettingValue{"handoff_check": {On: ptr(on)}}); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE branches SET handoff_check=$2 WHERE id=$1`, branchID, on); err != nil {
		return err
	}
	if err := audit(ctx, tx, branchID, 0, actor, "dispatch.handoff_check", map[string]any{"on": on}); err != nil {
		return err
	}
	return tellHandoffRiders(ctx, tx, branchID)
}

// tellHandoffRiders tells the riders with orders at the store's counter
// that its check was turned on or off: a rider's phone hears only of what
// names the rider. The head office's hand-down of the setting did not tell
// them, and a rider who set off was told 409 CHECK_REQUIRED on a page with
// no box to type in (review 21f1e0c B09…B12a-16).
func tellHandoffRiders(ctx context.Context, tx pgx.Tx, branchID int64) error {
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

// ---- staff handing a bag over (§6.1, Q3) ----

// checkPick is an order staff hand over and the 3 digits they typed from
// the ticket on its bag.
type checkPick struct {
	OrderID int64
	Typed   string
}

// staffNeed is an order of a staff hand-over the ticket is to be checked
// for.
type staffNeed struct {
	HandoffOrder
	branchID int64
	tail     string
	typed    string
	taskID   int64
	checked  bool
	// own: the bag goes to the rider whose task it is (or to whoever has
	// it: no rider named), not to another rider
	own bool
}

// errCheckWait: the person typed wrong digits checkTries times in a row
// and waits (Q6).
func errCheckWait(until *time.Time) error {
	return ErrD(http.StatusTooManyRequests, "CHECK_WAIT", "wrong digits 5 times in a row: wait a minute",
		map[string]any{"wait_until": until})
}

// staffCheck checks the digits staff typed from the bags they hand to a
// rider (§6.1, Q3; rider: the one they go to, 0 the order's own). A bag
// handed to an outside courier is not checked (brian 2026-12-31, §16). An
// order that needs no check passes: not a delivery of goods of a store that
// checks, not packed and waiting at the counter, already checked by the
// rider it goes to, or one the hand-over itself refuses (no rider yet).
//
// Missing digits are CHECK_REQUIRED, naming the orders to type them for;
// wrong ones CHECK_WRONG, naming the order and, at the back office, whose
// bag it is (an open API key is told no more than wrong, §6.1); someone
// waiting after checkTries wrong tries is CHECK_WAIT. Every try is kept,
// right ones as the order's "核对小票通过".
func (a *App) staffCheck(ctx context.Context, picks []checkPick, rider int64, actor Actor) error {
	return a.staffCheckAs(ctx, picks, rider, toRider, actor)
}

// what staff check a bag for
type checkHow int

const (
	toRider checkHow = iota // the hand-over to a rider
	// one row of the desk's sheet, before the hand-over is sent (§6.1, 图
	// 05): the try is kept, nothing else is done
	sheetRow
)

// StaffCheckOrder checks the 3 digits staff typed from the bag of one order
// in the desk's sheet, row by row, before "出发" is sent with all of them
// (§6.1). Right is nil, also for an order that needs no check; wrong is
// CHECK_WRONG naming whose bag it is, as the hand-over itself would.
func (a *App) StaffCheckOrder(ctx context.Context, orderID int64, typed string, actor Actor) error {
	if checkTail(typed) == "" {
		return ErrD(http.StatusUnprocessableEntity, "CHECK_DIGITS", "type the last 3 digits of the order number",
			map[string]any{"field": "check_digits", "order_id": orderID})
	}
	return a.staffCheckAs(ctx, []checkPick{{OrderID: orderID, Typed: typed}}, 0, sheetRow, actor)
}

func (a *App) staffCheckAs(ctx context.Context, picks []checkPick, rider int64, how checkHow, actor Actor) error {
	if len(picks) == 0 {
		return nil
	}
	ids := make([]int64, len(picks))
	typed := map[int64]string{}
	for i, p := range picks {
		ids[i] = p.OrderID
		typed[p.OrderID] = p.Typed
	}
	needs := []staffNeed{}
	err := rowsEach(ctx, a.DB, `SELECT o.id, o.branch_id, o.order_no, COALESCE(t.id, 0), COALESCE(t.rider_id, 0),
			t.checked_at IS NOT NULL, `+handoffSeqCols+`
		FROM orders o JOIN branches b ON b.id = o.branch_id
			LEFT JOIN delivery_tasks t ON t.order_id = o.id AND t.status = 'assigned'
		WHERE o.id = ANY($1) AND b.handoff_check AND o.kind = 'goods' AND o.service_type = 'delivery'
			AND o.acceptance_status = 'accepted' AND o.fulfillment_status = 'awaiting_handoff'
			AND length(o.order_no) = $2
		ORDER BY o.id`, []any{ids, orderno.Len}, func(r pgx.Rows) error {
		var n staffNeed
		var no string
		var taskRider int64
		if err := r.Scan(&n.OrderID, &n.branchID, &no, &n.taskID, &taskRider, &n.checked,
			&n.PublicNo, &n.DaySeq, &n.SeqDay, &n.SeqToday, &n.Bags, &n.RunNo); err != nil {
			return err
		}
		switch {
		case how == sheetRow:
			// every bag waiting at the counter is looked at
		case rider == 0 && n.taskID == 0:
			return nil // no rider yet: the hand-over says so
		case n.checked && (rider == 0 || rider == taskRider):
			return nil // the rider it goes to checked it already
		}
		n.tail, n.typed = noTail(no), typed[n.OrderID]
		n.own = rider == 0 || rider == taskRider
		needs = append(needs, n)
		return nil
	})
	if err != nil || len(needs) == 0 {
		return err
	}
	reveal := actor.Via != "api"
	// the orders to type the digits for, all at once (the desk asks for them in one sheet)
	var missing []HandoffOrder
	for _, n := range needs {
		if n.typed == "" {
			missing = append(missing, n.HandoffOrder)
		}
	}
	if len(missing) > 0 {
		details := map[string]any{"field": "check_digits"}
		if reveal {
			details["orders"] = missing
		}
		return ErrD(http.StatusUnprocessableEntity, "CHECK_REQUIRED",
			"check the ticket first: type the last 3 digits of the order number on the bag", details)
	}
	for _, n := range needs {
		if checkTail(n.typed) == "" {
			return ErrD(http.StatusUnprocessableEntity, "CHECK_DIGITS", "type the last 3 digits of the order number",
				map[string]any{"field": "check_digits", "order_id": n.OrderID, "public_no": n.PublicNo})
		}
	}
	_, wait, err := checkStreak(ctx, a.DB, actor)
	if err != nil {
		return err
	}
	if wait != nil {
		return errCheckWait(wait)
	}
	for _, n := range needs {
		tail := checkTail(n.typed)
		if tail == n.tail {
			if err := a.staffChecked(ctx, n, tail, how != sheetRow, actor); err != nil {
				return err
			}
			continue
		}
		res, err := a.checkWrong(ctx, []int64{n.branchID}, n.OrderID, n.branchID, actor, tail, false)
		if err != nil {
			return err
		}
		details := map[string]any{"order_id": n.OrderID, "public_no": n.PublicNo, "fails": res.Fails}
		if n.DaySeq != nil {
			details["day_seq"], details["seq_day"], details["seq_today"] = *n.DaySeq, n.SeqDay, n.SeqToday
		}
		if n.RunNo != 0 {
			details["run_no"] = n.RunNo // what the sheet calls the bag (B37-4)
		}
		if res.WaitUntil != nil {
			details["wait_until"] = res.WaitUntil
		}
		if reveal && res.Other != nil {
			details["other"] = res.Other
		}
		return ErrD(http.StatusUnprocessableEntity, "CHECK_WRONG", "the digits are not those of this order's ticket", details)
	}
	return nil
}

// staffChecked keeps a right try of staff's: a line on the order, and, on
// the hand-over (handing), the rider's task marked checked when it has one.
// The hand-over after the sheet's rows checked the same digits a moment
// before keeps no second line.
func (a *App) staffChecked(ctx context.Context, n staffNeed, tail string, handing bool, actor Actor) error {
	by := triedBy(actor)
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var again bool
		if handing {
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM handoff_checks WHERE order_id=$1 AND ok
					AND actor_type=$2 AND actor_id IS NOT DISTINCT FROM NULLIF($3, 0::bigint) AND typed=$4
					AND created_at > now() - interval '10 minutes')`,
				n.OrderID, by.Type, by.ID, tail).Scan(&again); err != nil {
				return err
			}
		}
		if !again {
			if _, err := recordTry(ctx, tx, handoffTry{branchID: n.branchID, orderID: n.OrderID, matchedID: n.OrderID,
				actor: actor, typed: tail, ok: true}); err != nil {
				return err
			}
			if err := audit(ctx, tx, n.branchID, n.OrderID, actor, "handoff.checked", map[string]any{"typed": tail, "offline": false}); err != nil {
				return err
			}
		}
		// only the task of the rider the bag goes to. Handed to another
		// rider, the task is still the first rider's: marked, and the
		// hand-over then refused (TAKEN, not this store's rider), it let the
		// first rider leave with a bag without typing its digits (review
		// 21f1e0c B37-9). The task of the rider it goes to starts unchecked
		// and the hand-over, checked here, does not ask it.
		if handing && n.taskID != 0 && n.own {
			if _, err := tx.Exec(ctx, `UPDATE delivery_tasks SET checked_at=now(), checked_by=$2
				WHERE id=$1 AND status='assigned' AND checked_at IS NULL`, n.taskID, actor.ID); err != nil {
				return err
			}
		}
		return nil
	})
}

// ---- the dispatch desk (§6.2) ----

// StoppedTry is a try that named the bag of another order: someone held the
// wrong bag and was stopped at the counter (Q10).
type StoppedTry struct {
	At     time.Time `json:"at"`
	ByType string    `json:"by_type"` // rider, staff or key
	By     string    `json:"by"`
	Typed  string    `json:"typed"`
	// Bag is the order whose bag it was; For the order they checked it for,
	// none when typed in the rider's list.
	Bag HandoffOrder  `json:"bag"`
	For *HandoffOrder `json:"for,omitempty"`
}

// boardChecks reads what the dispatch desk shows of the checks: the orders
// whose rider is waiting after wrong tries, and today's stopped tries (a
// bag of an order that had not left yet, on the store's clock).
func boardChecks(ctx context.Context, q Querier, branchID int64) ([]int64, []StoppedTry, int, error) {
	rows, err := q.Query(ctx, `SELECT t.order_id FROM delivery_tasks t
		WHERE t.branch_id = $1 AND t.status = 'assigned' AND t.checked_at IS NULL
			AND EXISTS (SELECT 1 FROM handoff_checks c WHERE c.actor_type = 'rider' AND c.actor_id = t.rider_id AND c.tripped
				AND c.created_at > now() - interval '10 minutes'
				AND NOT EXISTS (SELECT 1 FROM handoff_checks k WHERE k.actor_type = 'rider' AND k.actor_id = t.rider_id
					AND k.ok AND k.id > c.id))
		ORDER BY t.order_id`, branchID)
	if err != nil {
		return nil, nil, 0, err
	}
	stuck, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, nil, 0, err
	}
	stopped := []StoppedTry{}
	total := 0
	err = rowsEach(ctx, q, `SELECT c.created_at, c.actor_type, COALESCE(NULLIF(u.display_name, ''), u.username, ''), c.typed,
			m.id, COALESCE(f.id, 0), m.public_no, m.day_seq, COALESCE(to_char(m.seq_day, 'YYYY-MM-DD'), ''),
			COALESCE(m.seq_day = branch_biz_day(m.branch_id, now()), false), COALESCE(m.bags, 0), COALESCE(m.run_no, 0),
			COALESCE(f.public_no, ''), f.day_seq, COALESCE(to_char(f.seq_day, 'YYYY-MM-DD'), ''),
			COALESCE(f.seq_day = branch_biz_day(f.branch_id, now()), false), COALESCE(f.run_no, 0),
			count(*) OVER ()
		FROM handoff_checks c JOIN branches br ON br.id = c.branch_id
			JOIN orders m ON m.id = c.matched_order_id
			LEFT JOIN orders f ON f.id = c.order_id AND c.order_id <> c.matched_order_id
			LEFT JOIN users u ON u.id = c.actor_id
		WHERE c.branch_id = $1 AND NOT c.ok
			AND c.created_at >= (date_trunc('day', now() AT TIME ZONE br.timezone) AT TIME ZONE br.timezone)
			AND (m.handed_off_at IS NULL OR m.handed_off_at > c.created_at)
			AND (m.closed_at IS NULL OR m.closed_at > c.created_at)
		ORDER BY c.id DESC LIMIT 20`, []any{branchID}, func(r pgx.Rows) error {
		var x StoppedTry
		var f HandoffOrder
		if err := r.Scan(&x.At, &x.ByType, &x.By, &x.Typed, &x.Bag.OrderID, &f.OrderID, &x.Bag.PublicNo, &x.Bag.DaySeq, &x.Bag.SeqDay, &x.Bag.SeqToday,
			&x.Bag.Bags, &x.Bag.RunNo, &f.PublicNo, &f.DaySeq, &f.SeqDay, &f.SeqToday, &f.RunNo, &total); err != nil {
			return err
		}
		if f.PublicNo != "" {
			x.For = &f
		}
		stopped = append(stopped, x)
		return nil
	})
	return stuck, stopped, total, err
}
