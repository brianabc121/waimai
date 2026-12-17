package app

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/config"
)

// Voice calls between a customer and the rider of their order
// (docs/RIDER_CHAT_DESIGN.md §8). This system keeps who rings whom and how the
// call went; the sound itself goes through a LiveKit server, which lets a
// browser in only with a pass signed here. A call belongs to an order's
// conversation: it can be made while the conversation is open, and leaves a
// line in it when it ends.

const (
	// riderCallRing is how long a call rings before it counts as missed.
	riderCallRing = 30 * time.Second
	// riderCallMax ends a call that is still going.
	riderCallMax = 30 * time.Minute
	// riderCallLost: a side whose page has not asked about the call for this
	// long is gone (the pages ask every few seconds while a call is on).
	riderCallLost = 45 * time.Second
)

var (
	errRiderCallOff  = Err(http.StatusServiceUnavailable, "RIDER_CALL_OFF", "voice calls are not set up on this server")
	errRiderCallBusy = Err(http.StatusConflict, "RIDER_CALL_BUSY", "you are in another call")
	errRiderCallOver = Err(http.StatusConflict, "RIDER_CALL_OVER", "the call has ended")
)

// liveKit is the server that carries the sound, and the key that signs passes.
type liveKit struct{ URL, Key, Secret string }

func liveKitOf(cfg *config.Config) *liveKit {
	k := &liveKit{strings.TrimSpace(cfg.LiveKitURL), strings.TrimSpace(cfg.LiveKitAPIKey), strings.TrimSpace(cfg.LiveKitAPISecret)}
	if k.URL == "" || k.Key == "" || k.Secret == "" {
		return nil
	}
	return k
}

func (a *App) liveKit() *liveKit {
	a.mu.RLock()
	cfg := a.effective
	a.mu.RUnlock()
	if cfg == nil {
		cfg = &a.base
	}
	return liveKitOf(cfg)
}

// pass signs what lets one person into one room, to speak and to listen, for
// as long as a call may last.
func (k *liveKit) pass(room, identity, name string, now time.Time) (string, error) {
	return jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": k.Key, "sub": identity, "name": name,
		"nbf": now.Add(-time.Minute).Unix(), "exp": now.Add(riderCallMax + riderCallRing + time.Minute).Unix(),
		"video": map[string]any{"room": room, "roomJoin": true, "canPublish": true, "canSubscribe": true, "canPublishData": false},
	}).SignedString([]byte(k.Secret))
}

// RiderCall is a call as one of its two sides sees it.
type RiderCall struct {
	ID       int64  `json:"id"`
	OrderID  int64  `json:"order_id,omitempty"` // the rider's (docs/ORDER_NO_DESIGN.md §5.2)
	Token    string `json:"token,omitempty"`    // of the order's page, for the customer
	PublicNo string `json:"public_no"`
	Store    string `json:"store"`
	// Peer is the other side's name, PeerRole what they are (customer or rider).
	Peer     string `json:"peer"`
	PeerRole string `json:"peer_role"`
	// Mine: the viewer is the one who rang.
	Mine       bool       `json:"mine"`
	State      string     `json:"state"`  // ringing, active, ended
	Result     string     `json:"result"` // once ended
	StartedAt  time.Time  `json:"started_at"`
	AnsweredAt *time.Time `json:"answered_at"`
	Sec        int        `json:"sec"`
	// Now is the server's clock, so that the page counts from the right moment.
	Now     time.Time `json:"now"`
	RingSec int       `json:"ring_sec"`
	MaxSec  int       `json:"max_sec"`
	// URL and Pass let the page into the room: for the caller from the start,
	// for the other side once it answered.
	URL  string `json:"url,omitempty"`
	Pass string `json:"pass,omitempty"`
}

type riderCall struct {
	ID, OrderID, RiderID, CustomerID int64
	Caller, State, Result            string
	StartedAt                        time.Time
	AnsweredAt, EndedAt              *time.Time
	CallerSeen                       time.Time
	CalleeSeen                       *time.Time
	Sec                              int
	PublicNo, Store, Customer, Rider string
	nonce                            []byte
}

const riderCallCols = `c.id, c.order_id, c.rider_id, c.customer_id, c.caller, c.state, c.result, c.started_at, c.answered_at, c.ended_at,
	c.caller_seen_at, c.callee_seen_at, c.sec, o.public_no, COALESCE(NULLIF(o.brand_name, ''), b.name), o.customer_name,
	COALESCE(NULLIF(u.display_name, ''), u.username), o.token_nonce`

const riderCallFrom = ` FROM rider_calls c JOIN orders o ON o.id = c.order_id JOIN branches b ON b.id = o.branch_id JOIN users u ON u.id = c.rider_id `

func scanRiderCall(row pgx.Row) (*riderCall, error) {
	c := &riderCall{}
	err := row.Scan(&c.ID, &c.OrderID, &c.RiderID, &c.CustomerID, &c.Caller, &c.State, &c.Result, &c.StartedAt, &c.AnsweredAt, &c.EndedAt,
		&c.CallerSeen, &c.CalleeSeen, &c.Sec, &c.PublicNo, &c.Store, &c.Customer, &c.Rider, &c.nonce)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return c, err
}

// has reports whether the viewer is one of the two sides of the call.
func (c *riderCall) has(v RiderChatViewer) bool {
	return (v.CustomerID != 0 && v.CustomerID == c.CustomerID) || (v.CustomerID == 0 && v.RiderID != 0 && v.RiderID == c.RiderID)
}

// riderCallFor loads a call for one of its sides.
func riderCallFor(ctx context.Context, q Querier, v RiderChatViewer, id int64, lock bool) (*riderCall, error) {
	sql := `SELECT ` + riderCallCols + riderCallFrom + `WHERE c.id=$1`
	if lock {
		sql += ` FOR UPDATE OF c`
	}
	c, err := scanRiderCall(q.QueryRow(ctx, sql, id))
	if err != nil {
		return nil, err
	}
	if !c.has(v) {
		return nil, ErrNotFound
	}
	return c, nil
}

func (a *App) riderCallView(c *riderCall, v RiderChatViewer) *RiderCall {
	side := v.side()
	out := &RiderCall{ID: c.ID, OrderID: c.OrderID, PublicNo: c.PublicNo, Store: c.Store, Mine: c.Caller == side, State: c.State, Result: c.Result,
		StartedAt: c.StartedAt, AnsweredAt: c.AnsweredAt, Sec: c.Sec, Now: time.Now(),
		RingSec: int(riderCallRing.Seconds()), MaxSec: int(riderCallMax.Seconds())}
	identity, name := fmt.Sprintf("rider-%d", c.RiderID), c.Rider
	if side == "customer" {
		out.Token, out.Peer, out.PeerRole, out.OrderID = a.orderToken(c.nonce), c.Rider, "rider", 0
		identity, name = fmt.Sprintf("customer-%d", c.CustomerID), c.Customer
	} else {
		out.Peer, out.PeerRole = c.Customer, "customer"
	}
	if k := a.liveKit(); k != nil && c.State != "ended" && (out.Mine || c.State == "active") {
		pass, err := k.pass(fmt.Sprintf("rider-call-%d", c.ID), identity, name, out.Now)
		if err != nil {
			log.Printf("rider call %d: pass: %v", c.ID, err)
		} else {
			out.URL, out.Pass = k.URL, pass
		}
	}
	return out
}

// riderCallFinish ends a call and writes its line into the conversation.
func riderCallFinish(ctx context.Context, tx pgx.Tx, c *riderCall, result string) error {
	sec := 0
	if c.State == "active" && c.AnsweredAt != nil {
		end := time.Now()
		if result == "dropped" { // they spoke until one of them was last seen
			end = c.CallerSeen
			if c.CalleeSeen != nil && c.CalleeSeen.Before(end) {
				end = *c.CalleeSeen
			}
		}
		sec = min(max(int(end.Sub(*c.AnsweredAt).Seconds()), 0), int(riderCallMax.Seconds()))
	}
	tag, err := tx.Exec(ctx, `UPDATE rider_calls SET state='ended', result=$2, sec=$3, ended_at=now() WHERE id=$1 AND state <> 'ended'`, c.ID, result, sec)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	c.State, c.Result, c.Sec = "ended", result, sec
	var riderID *int64
	if c.Caller == "rider" {
		riderID = &c.RiderID
	}
	var msg int64
	if err := tx.QueryRow(ctx, `INSERT INTO rider_messages (order_id, sender, rider_id, kind, body, sec) VALUES ($1,$2,$3,'call',$4,$5) RETURNING id`,
		c.OrderID, c.Caller, riderID, result, sec).Scan(&msg); err != nil {
		return err
	}
	// a call that did not reach the other side is something they have not seen
	callee, unseen := "rider", 0
	if c.Caller == "rider" {
		callee = "customer"
	}
	if result == "missed" || result == "cancelled" || result == "busy" {
		unseen = 1
	}
	if _, err := tx.Exec(ctx, fmt.Sprintf(`UPDATE rider_threads SET msg_count=msg_count+1, last_kind='call', last_text=$2, last_sealed=NULL, last_sender=$3, last_at=now(),
		%[1]s_unread=%[1]s_unread+$4 WHERE order_id=$1`, callee), c.OrderID, result, c.Caller, unseen); err != nil {
		return err
	}
	return notify(ctx, tx, Event{OrderID: c.OrderID, CustomerID: c.CustomerID, RiderIDs: []int64{c.RiderID}})
}

// overdue says how a call that should not be going any more ends, or "".
func (c *riderCall) overdue(now time.Time) string {
	switch c.State {
	case "ringing":
		if now.Sub(c.StartedAt) > riderCallRing+3*time.Second {
			return "missed"
		}
	case "active":
		if c.AnsweredAt != nil && now.Sub(*c.AnsweredAt) > riderCallMax {
			return "ok"
		}
		if now.Sub(c.CallerSeen) > riderCallLost || (c.CalleeSeen != nil && now.Sub(*c.CalleeSeen) > riderCallLost) {
			return "dropped"
		}
	}
	return ""
}

// riderCallsSweep ends the overdue calls among those the condition selects.
func riderCallsSweep(ctx context.Context, tx pgx.Tx, where string, args ...any) (int, error) {
	rows, err := tx.Query(ctx, `SELECT `+riderCallCols+riderCallFrom+`WHERE c.state <> 'ended' AND `+where+` ORDER BY c.id FOR UPDATE OF c`, args...)
	if err != nil {
		return 0, err
	}
	calls, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*riderCall, error) { return scanRiderCall(r) })
	if err != nil {
		return 0, err
	}
	n, now := 0, time.Now()
	for _, c := range calls {
		if result := c.overdue(now); result != "" {
			if err := riderCallFinish(ctx, tx, c, result); err != nil {
				return n, err
			}
			n++
		}
	}
	return n, nil
}

// SweepRiderCalls is the worker's part: calls nobody answered, calls that
// ran too long and calls whose two sides have gone are ended.
func (a *App) SweepRiderCalls(ctx context.Context) (int, error) {
	var live bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rider_calls WHERE state <> 'ended')`).Scan(&live); err != nil || !live {
		return 0, err
	}
	n := 0
	err := a.inTx(ctx, func(tx pgx.Tx) (err error) {
		n, err = riderCallsSweep(ctx, tx, `true`)
		return err
	})
	return n, err
}

// RiderCallStart rings the other side of an order's conversation.
func (a *App) RiderCallStart(ctx context.Context, v RiderChatViewer, orderID int64) (*RiderCall, error) {
	if a.liveKit() == nil {
		return nil, errRiderCallOff
	}
	side := v.side()
	var call *riderCall
	rang := false
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := a.riderChatWritable(ctx, tx, v, orderID)
		if err != nil {
			return err
		}
		// one at a time per person, whatever order they are called about
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('rider_call:rider'), $1::int), pg_advisory_xact_lock(hashtext('rider_call:customer'), $2::int)`,
			int32(t.RiderID), int32(t.CustomerID)); err != nil {
			return err
		}
		if _, err := riderCallsSweep(ctx, tx, `(c.rider_id=$1 OR c.customer_id=$2)`, t.RiderID, t.CustomerID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT c.id, c.order_id, c.rider_id, c.customer_id, c.caller, c.state FROM rider_calls c
			WHERE c.state <> 'ended' AND (c.rider_id=$1 OR c.customer_id=$2) ORDER BY c.id`, t.RiderID, t.CustomerID)
		if err != nil {
			return err
		}
		type live struct {
			id, order, rider, customer int64
			caller, state              string
		}
		on, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (live, error) {
			var l live
			return l, r.Scan(&l.id, &l.order, &l.rider, &l.customer, &l.caller, &l.state)
		})
		if err != nil {
			return err
		}
		var same int64
		meBusy, peerBusy := false, false
		for _, l := range on {
			mine := (side == "customer" && l.customer == t.CustomerID) || (side == "rider" && l.rider == t.RiderID)
			switch {
			case l.order == orderID && l.rider == t.RiderID:
				same = l.id
			case mine:
				meBusy = true
			default:
				peerBusy = true
			}
		}
		if same != 0 {
			// tapped twice, or both rang at the same moment: it is that call
			if call, err = riderCallFor(ctx, tx, v, same, true); err != nil {
				return err
			}
			if call.Caller != side && call.State == "ringing" {
				return a.riderCallAnswer(ctx, tx, call)
			}
			return nil
		}
		if meBusy {
			return errRiderCallBusy
		}
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO rider_calls (order_id, rider_id, customer_id, caller) VALUES ($1,$2,$3,$4) RETURNING id`,
			orderID, t.RiderID, t.CustomerID, side).Scan(&id); err != nil {
			return err
		}
		if call, err = riderCallFor(ctx, tx, v, id, true); err != nil {
			return err
		}
		if peerBusy {
			return riderCallFinish(ctx, tx, call, "busy")
		}
		rang = true
		return notify(ctx, tx, Event{OrderID: orderID, CustomerID: t.CustomerID, RiderIDs: []int64{t.RiderID}})
	})
	if err != nil {
		return nil, err
	}
	if rang {
		// a page that is closed or asleep only hears a push
		go a.riderCallAlert(call)
	}
	return a.riderCallView(call, v), nil
}

// riderCallAlert pushes "… is calling" to the side that is being rung.
func (a *App) riderCallAlert(c *riderCall) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tag := fmt.Sprintf("rider-call-%d", c.OrderID)
	var err error
	if c.Caller == "customer" {
		err = a.sendPush(ctx, pushJob{UserID: c.RiderID, Message: PushMessage{TitleKey: "sys.push.rider_call.customer",
			Body: strings.TrimSpace(c.PublicNo + " " + c.Customer), Tag: tag, URL: fmt.Sprintf("/work/chat/%d", c.OrderID)}})
	} else {
		err = a.pushCustomer(ctx, c.CustomerID, PushMessage{TitleKey: "sys.push.rider_call.rider",
			Body: strings.TrimSpace(c.Store + " " + c.PublicNo), Tag: tag, URL: "/chat/rider/" + a.orderToken(c.nonce)})
	}
	if err != nil {
		log.Printf("rider call %d: push: %v", c.ID, err)
	}
}

func (a *App) riderCallAnswer(ctx context.Context, tx pgx.Tx, c *riderCall) error {
	now := time.Now()
	if _, err := tx.Exec(ctx, `UPDATE rider_calls SET state='active', answered_at=$2, caller_seen_at=$2, callee_seen_at=$2 WHERE id=$1`, c.ID, now); err != nil {
		return err
	}
	c.State, c.AnsweredAt, c.CallerSeen, c.CalleeSeen = "active", &now, now, &now
	return notify(ctx, tx, Event{OrderID: c.OrderID, CustomerID: c.CustomerID, RiderIDs: []int64{c.RiderID}})
}

// RiderCallAnswer is the rung side picking up.
func (a *App) RiderCallAnswer(ctx context.Context, v RiderChatViewer, id int64) (*RiderCall, error) {
	if a.liveKit() == nil {
		return nil, errRiderCallOff
	}
	var call *riderCall
	err := a.inTx(ctx, func(tx pgx.Tx) (err error) {
		if call, err = riderCallFor(ctx, tx, v, id, true); err != nil {
			return err
		}
		if call.Caller == v.side() {
			return ErrValidation("the caller cannot answer")
		}
		if result := call.overdue(time.Now()); result != "" {
			return riderCallFinish(ctx, tx, call, result)
		}
		if call.State == "ringing" {
			return a.riderCallAnswer(ctx, tx, call)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if call.State == "ended" {
		return nil, errRiderCallOver
	}
	return a.riderCallView(call, v), nil
}

// RiderCallEnd hangs up: the caller gives up, the rung side refuses, or
// either ends the conversation.
func (a *App) RiderCallEnd(ctx context.Context, v RiderChatViewer, id int64) (*RiderCall, error) {
	var call *riderCall
	err := a.inTx(ctx, func(tx pgx.Tx) (err error) {
		if call, err = riderCallFor(ctx, tx, v, id, true); err != nil {
			return err
		}
		switch {
		case call.State == "active":
			return riderCallFinish(ctx, tx, call, "ok")
		case call.State == "ringing" && call.Caller == v.side():
			return riderCallFinish(ctx, tx, call, "cancelled")
		case call.State == "ringing":
			return riderCallFinish(ctx, tx, call, "declined")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return a.riderCallView(call, v), nil
}

// RiderCalls is what a signed-in page asks every few seconds and on every
// hint: the call that rings for or is held by the viewer, and how the call
// the page knew about went.
type RiderCalls struct {
	// Enabled: this server can make calls.
	Enabled bool `json:"enabled"`
	// Watch: the viewer has a conversation that is open, so a call may come:
	// the page asks more often.
	Watch bool       `json:"watch"`
	Call  *RiderCall `json:"call"`
	Last  *RiderCall `json:"last,omitempty"`
}

// RiderCallCurrent answers that question; asking is also the sign that the
// viewer's page is still there.
func (a *App) RiderCallCurrent(ctx context.Context, v RiderChatViewer, known int64) (*RiderCalls, error) {
	out := &RiderCalls{Enabled: a.liveKit() != nil}
	side := v.side()
	col, id := "c.rider_id", v.RiderID
	if side == "customer" {
		col, id = "c.customer_id", v.CustomerID
	} else if side != "rider" {
		return out, nil
	}
	if !out.Enabled && known == 0 {
		return out, nil
	}
	// most of the time there is nothing: no transaction, no locks
	var live bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rider_calls c WHERE c.state <> 'ended' AND `+col+`=$1),
			EXISTS (SELECT 1 FROM rider_threads c WHERE `+col+`=$1 AND (c.ended_at IS NULL OR c.ended_at > now() - make_interval(secs => $2)))`,
		id, a.riderChatWindow().Seconds()).Scan(&live, &out.Watch); err != nil {
		return nil, err
	}
	if live {
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			if _, err := riderCallsSweep(ctx, tx, col+`=$1`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE rider_calls c SET
					caller_seen_at = CASE WHEN c.caller=$2 THEN now() ELSE c.caller_seen_at END,
					callee_seen_at = CASE WHEN c.caller<>$2 AND c.state='active' THEN now() ELSE c.callee_seen_at END
				WHERE c.state <> 'ended' AND `+col+`=$1`, id, side); err != nil {
				return err
			}
			c, err := scanRiderCall(tx.QueryRow(ctx, `SELECT `+riderCallCols+riderCallFrom+`WHERE c.state <> 'ended' AND `+col+`=$1 ORDER BY c.id DESC LIMIT 1`, id))
			if err == ErrNotFound {
				return nil
			}
			if err != nil {
				return err
			}
			out.Call = a.riderCallView(c, v)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	if known != 0 && (out.Call == nil || out.Call.ID != known) {
		c, err := riderCallFor(ctx, a.DB, v, known, false)
		if err != nil && err != ErrNotFound {
			return nil, err
		}
		if err == nil && c.State == "ended" {
			out.Last = a.riderCallView(c, v)
		}
	}
	return out, nil
}
