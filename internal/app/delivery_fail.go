package app

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// 送不到的外卖单 (docs/DELIVERY_FAIL_DESIGN.md), the first batch, which
// moves no money (§9): a rider who cannot reach the customer waits at the
// door before the delivery counts as failed, with a photo (§4.1, Q1–Q3);
// the customer is told and can answer (§4.2, Q4, Q5); the store sees why
// and is reminded (§4.3, Q6); a customer's failed deliveries are counted
// for next time (§4.6, Q9).

// FailCodes are why a delivery failed: the customer could not be reached,
// refused it, the address was not found, the vehicle broke down, other.
var FailCodes = []string{"unreachable", "refused", "address", "vehicle", "other"}

// failFault is whose fault a delivery that failed for code is taken to be
// until the store says otherwise when it closes it (§4.4): cannot reach or
// refused, the customer's; the vehicle, the store's; the rest not said.
func failFault(code string) string {
	switch code {
	case "unreachable", "refused":
		return "customer"
	case "vehicle":
		return "store"
	}
	return ""
}

// failPhoto: a delivery that failed for these needs a photo at the door (Q3).
func failPhoto(code string) bool { return code == "unreachable" || code == "refused" }

const (
	// FailWaitMin and FailWaitMax bound the store's wait at the door (Q2).
	FailWaitMin, FailWaitMax = 3, 30
	// FailRemindMin and FailRemindMax bound when the store is reminded (Q6).
	FailRemindMin, FailRemindMax = 5, 60
	// FailRecordDays is how far back a customer's failed deliveries count (Q9).
	FailRecordDays = 30
	// RedeliverAskEvery: the customer's "bring it again" once in this long (§7).
	RedeliverAskEvery = 10 * time.Minute
	// waitBackMax: a wait started on a phone without signal is taken from
	// when the phone says, at most this long ago (offline.ts sends "at").
	waitBackMax = time.Hour
)

// FailInput is the rider's or the desk's report of a delivery that failed:
// why (FailCodes), in words besides (needed for "other"). PhotoLater: the
// rider took the door photo but had no signal to send it; the phone sends
// it when it can.
type FailInput struct {
	Code       string `json:"code"`
	Reason     string `json:"reason"`
	PhotoLater bool   `json:"photo_later"`
}

func (in *FailInput) clean() error {
	in.Code, in.Reason = strings.TrimSpace(in.Code), strings.TrimSpace(in.Reason)
	if !slices.Contains(FailCodes, in.Code) {
		return ErrValidation("code is one of unreachable, refused, address, vehicle, other")
	}
	if in.Code == "other" && in.Reason == "" {
		return ErrValidation("say why in words")
	}
	if len([]rune(in.Reason)) > 200 {
		return ErrValidation("the reason must be at most 200 characters")
	}
	return nil
}

// RiderWait starts the wait at the door of a customer the rider cannot reach
// (§4.1, Q1): the order counts as arrived, the customer is told the rider
// waits the store's minutes. at is when the phone started it, for a step
// taken without signal (nil: now). A second call changes nothing.
func (a *App) RiderWait(ctx context.Context, taskID, riderID int64, at *time.Time) (*Order, error) {
	return a.riderCommand(ctx, taskID, riderID, func(tx pgx.Tx, o *lockedOrder, status string) error {
		if status != "picked_up" && status != "arrived" {
			return ErrInvalidState("only an order you are carrying can be waited for")
		}
		var started *time.Time
		var picked *time.Time
		var minutes int
		if err := tx.QueryRow(ctx, `SELECT t.wait_started_at, t.picked_up_at, b.fail_wait_minutes
			FROM delivery_tasks t JOIN branches b ON b.id = t.branch_id WHERE t.id=$1`, taskID).Scan(&started, &picked, &minutes); err != nil {
			return err
		}
		if started != nil {
			return nil
		}
		from := time.Now()
		if at != nil && at.Before(from) && from.Sub(*at) <= waitBackMax {
			from = *at
		}
		if picked != nil && from.Before(*picked) {
			from = *picked
		}
		if _, err := tx.Exec(ctx, `UPDATE delivery_tasks SET wait_started_at=$2, wait_minutes=$3,
			status='arrived', arrived_at=COALESCE(arrived_at, $2) WHERE id=$1`, taskID, from, minutes); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET fulfillment_status='arrived', version=version+1, updated_at=now()
			WHERE id=$1`, o.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, Actor{Type: "rider", ID: riderID}, "delivery.wait",
			map[string]any{"minutes": minutes, "from": from}); err != nil {
			return err
		}
		// waiting at the door after a breakdown: nobody comes for it any more
		if err := a.swapLeftTx(ctx, tx, o.ID, riderID, Actor{Type: "rider", ID: riderID}); err != nil {
			return err
		}
		// at a 商家拼单's place without having said so: its other bags are there
		// too, and everyone is told (review d70f746 B37-2)
		waits := orderNews{Args: []string{"n", strconv.Itoa(minutes)}}
		if status == "picked_up" {
			// the text of the wait first: a new store has so many a day, and
			// those of the bags that arrived took the last (review 1184f67 B37-1)
			waits.Only = "text"
			if err := a.notifyCustomerWith(ctx, tx, o.ID, "rider_waiting", &waits); err != nil {
				return err
			}
			waits.Only = "app"
			if err := a.runArriveTx(ctx, tx, o, riderID); err != nil {
				return err
			}
		}
		// last: a phone shows the last of an order's news only, and how long
		// the rider waits is what this customer has to know (review bea0966
		// B37-2)
		if err := a.notifyCustomerWith(ctx, tx, o.ID, "rider_waiting", &waits); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: []int64{riderID}})
	})
}

// RiderContact counts a call or a text to the customer while the rider
// waits at the door (kind "call" or "text"), for the store to see (§4.3).
func (a *App) RiderContact(ctx context.Context, taskID, riderID int64, kind string) (*Order, error) {
	col := map[string]string{"call": "calls", "text": "texts"}[kind]
	if col == "" {
		return nil, ErrValidation("kind is call or text")
	}
	return a.riderCommand(ctx, taskID, riderID, func(tx pgx.Tx, o *lockedOrder, status string) error {
		if status != "picked_up" && status != "arrived" {
			return nil // the delivery is over: nothing to count
		}
		if _, err := tx.Exec(ctx, `UPDATE delivery_tasks SET `+col+`=`+col+`+1 WHERE id=$1`, taskID); err != nil {
			return err
		}
		if err := bump(ctx, tx, o.ID); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID, RiderIDs: []int64{riderID}})
	})
}

// waitLeft is how long the rider still has to wait before "cannot reach"
// counts (§4.1): the whole wait when it has not started.
func waitLeft(ctx context.Context, tx pgx.Tx, taskID int64) (time.Duration, bool, error) {
	var started *time.Time
	var minutes, whole int
	if err := tx.QueryRow(ctx, `SELECT t.wait_started_at, t.wait_minutes, b.fail_wait_minutes
		FROM delivery_tasks t JOIN branches b ON b.id = t.branch_id WHERE t.id=$1`, taskID).Scan(&started, &minutes, &whole); err != nil {
		return 0, false, err
	}
	if started == nil {
		return time.Duration(whole) * time.Minute, false, nil
	}
	return time.Until(started.Add(time.Duration(minutes) * time.Minute)), true, nil
}

// photoTaken says the rider took a photo at the door on this trip: after
// they picked the order up (an earlier trip's photo does not count).
func photoTaken(ctx context.Context, tx pgx.Tx, taskID int64) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM delivery_proofs p JOIN delivery_tasks t ON t.id = p.task_id
		WHERE p.task_id=$1 AND p.created_at >= COALESCE(t.picked_up_at, t.assigned_at))`, taskID).Scan(&ok)
	return ok, err
}

// riderFailCheck is what the rider's own report needs (§4.1): "cannot
// reach" only once the wait at the door is over, "cannot reach" and
// "refused" with a photo.
func riderFailCheck(ctx context.Context, tx pgx.Tx, taskID int64, in FailInput) error {
	if in.Code == "unreachable" {
		left, started, err := waitLeft(ctx, tx, taskID)
		if err != nil {
			return err
		}
		if left > 0 {
			return ErrD(http.StatusConflict, "WAIT_NOT_OVER", "wait at the door first",
				map[string]any{"left": int(left.Seconds() + 0.999), "started": started})
		}
	}
	if failPhoto(in.Code) && !in.PhotoLater {
		ok, err := photoTaken(ctx, tx, taskID)
		if err != nil {
			return err
		}
		if !ok {
			return Err(http.StatusUnprocessableEntity, "PHOTO_REQUIRED", "take a photo at the door first")
		}
	}
	return nil
}

// failTx records that the order the rider carries came back undelivered
// (§4.1): why, when, who said so, whose fault it is taken to be; the
// customer is told (§4.2).
func (a *App) failTx(ctx context.Context, tx pgx.Tx, o *lockedOrder, taskID, riderID int64, in FailInput, actor Actor) error {
	var by *int64
	if actor.Type == "rider" || actor.Type == "staff" {
		by = &actor.ID
	}
	if _, err := tx.Exec(ctx, `UPDATE delivery_tasks SET status='failed', fail_reason=$2, fail_code=$3, failed_at=now(),
		failed_by=$4, photo_later=$5 WHERE id=$1`, taskID, in.Reason, in.Code, by, in.PhotoLater && failPhoto(in.Code)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET fulfillment_status='delivery_failed', fail_fault=$2, version=version+1,
		updated_at=now() WHERE id=$1`, o.ID, failFault(in.Code)); err != nil {
		return err
	}
	if err := tripDrop(ctx, tx, o.ID, "failed", failWords(in)); err != nil {
		return err
	}
	if err := recordFail(ctx, tx, o.BranchID, o.ID, &riderID, nil, in.Code, in.Reason, actor); err != nil {
		return err
	}
	detail := map[string]any{"reason": in.Reason, "code": in.Code}
	if actor.Type != "rider" {
		detail["rider_id"] = riderID
	}
	if err := audit(ctx, tx, o.BranchID, o.ID, actor, "delivery.failed", detail); err != nil {
		return err
	}
	// not on the road any more: a change of rider going for it is called off
	if err := a.swapLeftTx(ctx, tx, o.ID, riderID, actor); err != nil {
		return err
	}
	return a.notifyCustomerWith(ctx, tx, o.ID, "delivery_failed", &orderNews{Args: []string{"code", in.Code}})
}

// failWords is why a delivery failed in a word for the records that keep
// one line (the rider's trips): the code, and the words when there are any;
// "other" is only its words. The pages put the code in words (tripFailText).
func failWords(in FailInput) string {
	switch {
	case in.Code == "other":
		return in.Reason
	case in.Reason == "":
		return in.Code
	}
	return in.Code + ": " + in.Reason
}

// CustomerRedeliver is the customer's "I am here, bring it again" on a
// delivery that failed (§4.2, Q5): the store sees it on the failed order. It
// moves nothing else; once in RedeliverAskEvery.
func (a *App) CustomerRedeliver(ctx context.Context, token string) (*Order, error) {
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT id FROM orders WHERE access_token_hash=$1`, hashToken(token)).Scan(&id); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		o, err := lockOrder(ctx, tx, id)
		if err != nil {
			return err
		}
		if o.Acceptance != "accepted" || o.Fulfillment != "delivery_failed" {
			return ErrInvalidState("only a delivery that failed can be asked for again")
		}
		var asked *time.Time
		if err := tx.QueryRow(ctx, `SELECT redeliver_asked_at FROM orders WHERE id=$1`, id).Scan(&asked); err != nil {
			return err
		}
		if asked != nil && time.Since(*asked) < RedeliverAskEvery {
			left := RedeliverAskEvery - time.Since(*asked)
			return ErrD(http.StatusTooManyRequests, "ASKED_ALREADY", "the store was told a moment ago",
				map[string]any{"left": int(left.Seconds() + 0.999)})
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET redeliver_asked_at=now(), version=version+1, updated_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, id, Actor{Type: "customer"}, "delivery.redeliver_asked", nil); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: id})
	})
	if err != nil {
		return nil, wrap("customer redeliver", err)
	}
	return loadOrder(ctx, a.DB, id)
}

// loadCourierFails sets CourierFail on the failed deliveries an outside
// courier brought back (§4.5): its last failed job, when no rider's task
// failed.
func loadCourierFails(ctx context.Context, q Querier, orders []*Order) error {
	want := []int64{}
	for _, o := range orders {
		if o.FulfillmentStatus == "delivery_failed" && (o.Delivery == nil || o.Delivery.Status != "failed") {
			want = append(want, o.ID)
		}
	}
	if len(want) == 0 {
		return nil
	}
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (j.order_id) j.order_id, j.service, j.rider, j.fail_code, j.note, j.ended_at,
			COALESCE(u.display_name, ''), j.fee, j.ended_at + make_interval(mins => b.fail_remind_minutes)
		FROM courier_jobs j JOIN branches b ON b.id = j.branch_id LEFT JOIN users u ON u.id = j.ended_by
		WHERE j.order_id = ANY($1) AND j.status = 'failed' ORDER BY j.order_id, j.id DESC`, want)
	if err != nil {
		return err
	}
	byID := map[int64]*CourierFailInfo{}
	for rows.Next() {
		var id int64
		f := &CourierFailInfo{}
		if err := rows.Scan(&id, &f.Service, &f.Rider, &f.Code, &f.Reason, &f.FailedAt, &f.FailedBy, &f.Fee, &f.RemindAt); err != nil {
			rows.Close()
			return err
		}
		byID[id] = f
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, o := range orders {
		if f := byID[o.ID]; f != nil && slices.Contains(want, o.ID) {
			o.CourierFail = f
		}
	}
	return nil
}

// failCodeSQL is why the failed delivery o failed: its rider's, else the
// outside courier's that brought it back last (§4.5).
const failCodeSQL = `COALESCE(NULLIF((SELECT t.fail_code FROM delivery_tasks t WHERE t.order_id = o.id AND t.status = 'failed'), ''),
	(SELECT j.fail_code FROM courier_jobs j WHERE j.order_id = o.id AND j.status = 'failed' ORDER BY j.id DESC LIMIT 1), '')`

// ---- the customer's failed deliveries (§4.6, Q9) ----

// FailRecord is how many of a customer's deliveries failed through their
// fault in the last FailRecordDays at the merchant's stores; Orders lists
// them when asked for (newest first).
type FailRecord struct {
	N      int              `json:"n"`
	Orders []FailRecordLine `json:"orders,omitempty"`
}

// FailRecordLine is one of them: the order, when, why, and what the store
// kept of what was paid (§4.4; the second batch).
type FailRecordLine struct {
	PublicNo  string    `json:"public_no"`
	CreatedAt time.Time `json:"created_at"`
	Code      string    `json:"code"`
	Reason    string    `json:"reason"`
	Closed    bool      `json:"closed"`
	// closed: why it was closed (fail_<code> or the staff's words) and
	// what the store kept of what was paid (SB3)
	CloseReason string `json:"close_reason,omitempty"`
	Kept        int64  `json:"kept,omitempty"`
	Currency    string `json:"currency"`
}

// failMine picks the failed deliveries of a customer: by the merchant ($1),
// the member ($2, 0 for none) or the phone ($3, empty for none), not the order $4.
var failMine = `o.merchant_id = $1 AND o.fail_fault = 'customer' AND o.id <> $4
	AND o.created_at > now() - make_interval(days => ` + strconv.Itoa(FailRecordDays) + `)
	AND ((NULLIF($2::bigint, 0) IS NOT NULL AND o.member_id = $2) OR ($3 <> '' AND o.customer_phone = $3))`

// failRecords works out FailRecord for each delivery order of a store's
// list (the count only).
func failRecords(ctx context.Context, q Querier, orders []*Order) error {
	ids := []int64{}
	for _, o := range orders {
		if o.ServiceType == "delivery" && o.Kind == KindGoods && o.CustomerPhone != "" {
			ids = append(ids, o.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := q.Query(ctx, `SELECT x.id, (SELECT count(*) FROM orders o WHERE `+
		strings.NewReplacer("$1", "x.merchant_id", "$2", "COALESCE(x.member_id, 0)", "$3", "x.customer_phone", "$4", "x.id").Replace(failMine)+`)
		FROM orders x WHERE x.id = ANY($1)`, ids)
	if err != nil {
		return err
	}
	n := map[int64]int{}
	for rows.Next() {
		var id int64
		var c int
		if err := rows.Scan(&id, &c); err != nil {
			rows.Close()
			return err
		}
		n[id] = c
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, o := range orders {
		if c := n[o.ID]; c > 0 {
			o.FailRecord = &FailRecord{N: c}
		}
	}
	return nil
}

// failRecordLines is how many of a customer's failed deliveries a list shows.
const failRecordLines = 20

// failRecordOf lists the failed deliveries of a customer by member or phone:
// the newest failRecordLines of them, and how many there are in all (the
// number the order's card shows, failRecords; it was the length of the
// list, 20 of 23: review 21f1e0c B37-13).
func failRecordOf(ctx context.Context, q Querier, merchantID, memberID int64, phone string, except int64) (*FailRecord, error) {
	// why: as the failure itself was written down (delivery_fails, the last
	// of the order's). The rider's task forgets it when the order is sent
	// again, so a delivery that failed and then arrived had no reason here
	// (B37-12).
	rows, err := q.Query(ctx, `SELECT o.public_no, o.created_at, COALESCE(f.code, ''), COALESCE(f.words, ''),
			o.acceptance_status = 'cancelled', COALESCE(o.close_reason, ''), o.fail_kept, o.currency
		FROM orders o LEFT JOIN LATERAL (SELECT x.code, x.words FROM delivery_fails x WHERE x.order_id = o.id
				ORDER BY x.id DESC LIMIT 1) f ON true
		WHERE `+failMine+` ORDER BY o.created_at DESC, o.id DESC LIMIT `+strconv.Itoa(failRecordLines), merchantID, memberID, phone, except)
	if err != nil {
		return nil, err
	}
	lines, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (FailRecordLine, error) {
		var l FailRecordLine
		return l, r.Scan(&l.PublicNo, &l.CreatedAt, &l.Code, &l.Reason, &l.Closed, &l.CloseReason, &l.Kept, &l.Currency)
	})
	if err != nil {
		return nil, err
	}
	n := len(lines)
	if n == failRecordLines {
		if err := q.QueryRow(ctx, `SELECT count(*) FROM orders o WHERE `+failMine, merchantID, memberID, phone, except).Scan(&n); err != nil {
			return nil, err
		}
	}
	return &FailRecord{N: n, Orders: lines}, nil
}

// OrderFailRecord lists the failed deliveries of the customer of an order,
// the order itself left out.
func (a *App) OrderFailRecord(ctx context.Context, orderID int64) (*FailRecord, error) {
	var merchantID, memberID int64
	var phone string
	err := a.DB.QueryRow(ctx, `SELECT merchant_id, COALESCE(member_id, 0), customer_phone FROM orders WHERE id=$1`, orderID).
		Scan(&merchantID, &memberID, &phone)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	return failRecordOf(ctx, a.DB, merchantID, memberID, phone, orderID)
}

// ---- the store's minutes (§6) ----

// setFailMinutesTx sets how long riders wait at the door and when the store
// is reminded of a failed delivery.
func setFailMinutesTx(ctx context.Context, tx pgx.Tx, branchID int64, wait, remind *int, actor Actor) error {
	detail := map[string]any{}
	if wait != nil {
		if _, err := tx.Exec(ctx, `UPDATE branches SET fail_wait_minutes=$2 WHERE id=$1`, branchID, *wait); err != nil {
			return err
		}
		detail["wait"] = *wait
	}
	if remind != nil {
		if _, err := tx.Exec(ctx, `UPDATE branches SET fail_remind_minutes=$2 WHERE id=$1`, branchID, *remind); err != nil {
			return err
		}
		detail["remind"] = *remind
	}
	return audit(ctx, tx, branchID, 0, actor, "dispatch.fail_minutes", detail)
}

func checkFailMinutes(wait, remind *int) error {
	if wait != nil && (*wait < FailWaitMin || *wait > FailWaitMax) {
		return ErrValidation("the wait at the door is 3 to 30 minutes")
	}
	if remind != nil && (*remind < FailRemindMin || *remind > FailRemindMax) {
		return ErrValidation("the reminder is 5 to 60 minutes after")
	}
	return nil
}

// ---- failed deliveries nobody dealt with (§4.3) ----

// FailedOpen is a delivery that failed and is still waiting for the store:
// the counting sheet lists them (Q6).
type FailedOpen struct {
	OrderID  int64      `json:"order_id"`
	PublicNo string     `json:"public_no"`
	Code     string     `json:"code"`
	FailedAt *time.Time `json:"failed_at"`
	Rider    string     `json:"rider"`
}

func failedOpen(ctx context.Context, q Querier, branchID int64) ([]FailedOpen, error) {
	// the rider who failed, or the outside courier that brought it back (§4.5)
	rows, err := q.Query(ctx, `SELECT o.id, o.public_no, COALESCE(NULLIF(t.fail_code, ''), j.fail_code, ''),
			COALESCE(t.failed_at, j.ended_at), COALESCE(u.display_name, j.service, '')
		FROM orders o LEFT JOIN delivery_tasks t ON t.order_id = o.id AND t.status = 'failed' LEFT JOIN users u ON u.id = t.rider_id
			LEFT JOIN LATERAL (SELECT x.fail_code, x.ended_at, x.service FROM courier_jobs x WHERE x.order_id = o.id AND x.status = 'failed'
				ORDER BY x.id DESC LIMIT 1) j ON t.id IS NULL
		WHERE o.branch_id=$1 AND o.acceptance_status = 'accepted' AND o.fulfillment_status = 'delivery_failed'
		ORDER BY COALESCE(t.failed_at, j.ended_at) NULLS FIRST, o.id`, branchID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (FailedOpen, error) {
		var f FailedOpen
		return f, r.Scan(&f.OrderID, &f.PublicNo, &f.Code, &f.FailedAt, &f.Rider)
	})
}

// ---- the customer's phone (§4.2, Q4) ----

// orderPushJob tells the customer's phone of the order's news.
type orderPushJob struct {
	CustomerID int64    `json:"customer_id"`
	Event      string   `json:"event"`
	Args       []string `json:"args,omitempty"`
	Body       string   `json:"body"`
	URL        string   `json:"url"`
}

// orderPushEvents are the order's news that reach the phone at once, not
// only the message box: the rider is at the door, it could not be
// delivered, the store closed it and what happens to what was paid.
var orderPushEvents = []string{"rider_waiting", "run_arrived", "run_left", "run_postponed", "delivery_failed", "delivery_closed", "delivery_closed_back", "delivery_closed_kept",
	"delivery_closed_all", "pay_ask_expired", "rider_swap", "rider_swap_ontime", "rider_swap_plain", "rider_swap_remake"}

func (a *App) runOrderPush(ctx context.Context, p orderPushJob) error {
	m := PushMessage{TitleKey: "sys.order." + p.Event, Args: p.Args, Body: p.Body, URL: p.URL, Tag: "order"}
	if p.Event == "delivery_failed" {
		// why, in the phone's own language
		for i := 0; i+1 < len(p.Args); i += 2 {
			if p.Args[i] == "code" {
				m.Args = []string{}
				m.ArgKeys = []string{"why", "sys.order.fail_code." + p.Args[i+1]}
			}
		}
	}
	if strings.HasPrefix(p.Event, "rider_swap") {
		// what happened to the rider, in the phone's own language (docs/RIDER_SWAP_DESIGN.md §4.6)
		m.Args = []string{}
		for i := 0; i+1 < len(p.Args); i += 2 {
			if p.Args[i] == "trouble" {
				m.ArgKeys = []string{"why", "sys.order.trouble." + p.Args[i+1]}
			} else {
				m.Args = append(m.Args, p.Args[i], p.Args[i+1])
			}
		}
	}
	return a.pushCustomer(ctx, p.CustomerID, m)
}
