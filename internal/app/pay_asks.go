package app

// 让 TA 帮忙付款 (docs/PAY_FOR_ME_DESIGN.md, DF1–DF15; brian 2027-01-02): the
// one who placed an order asks a friend to pay it. The friend pays all of it
// at once, from their own balance at the store or by a transfer to the
// store's code, which the store says came or not as it does for a 商家拼单
// paid first (group_runs_pay.go). Whatever the order gives back from then on
// is the friend's (orders.payer_customer_id, DF12).
//
// An asking is "first" (the order waits for it, unseen by the store, and is
// cancelled when nobody pays in time: DF3) or "later" (an order to be paid at
// the door goes its way, and is paid when somebody does: DF4).
//
// The money is the engine's as for any order: a balance is spent and given
// back as always (useCredit, giveCreditBack), a transfer that came is money
// paid in advance (P6). Nothing here writes to the ledger.
//
// The locks: the order, then its asking, then the customers by their number,
// then the accounts.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	payAskNoteMax = 50
	// payAskHold: whoever began to pay has the order to themselves so long (DF5)
	payAskHold = 10 * time.Minute
	// an order waits for a friend so long (DF3, §8): one for now; one for
	// later until payAskBefore before the store starts on it. Less than
	// payAskLeast left, it cannot be asked first
	payAskFor      = 30 * time.Minute
	payAskForLater = 24 * time.Hour
	payAskBefore   = time.Hour
	payAskLeast    = 10 * time.Minute
	// payAskSoon before its time is up, the one who asked is told (§8)
	payAskSoon = 5 * time.Minute
	// payAskLate: one who began to pay may still say their transfer came
	// so long after the asking was over (DF-S6)
	payAskLate = 24 * time.Hour
)

// payAskExpiredWhy is why an order nobody paid in time is cancelled.
const payAskExpiredWhy = "pay_ask_expired"

// PayAskRules are how often one may ask (DF14, DF15).
type PayAskRules struct {
	// Open askings at a time; a Day; NewDay for a new account (younger than
	// NewDays days with no finished order)
	Open    int `json:"open"`
	Day     int `json:"day"`
	NewDay  int `json:"new_day"`
	NewDays int `json:"new_days"`
	// Expired: so many in a row nobody paid, and the rest of the day the
	// order does not wait for a friend any more
	Expired int `json:"expired"`
	// ToOne: so many a day to the same friend
	ToOne int `json:"to_one"`
}

func defaultPayAskRules() PayAskRules {
	return PayAskRules{Open: 3, Day: 5, NewDay: 2, NewDays: 7, Expired: 3, ToOne: 3}
}

var (
	errPayAskOff     = Err(http.StatusConflict, "PAY_ASK_OFF", "this store does not take payments by a friend")
	errPayAskNot     = Err(http.StatusConflict, "PAY_ASK_NOT", "a friend cannot pay this order")
	errPayAskNoTime  = Err(http.StatusConflict, "PAY_ASK_NO_TIME", "there is not enough time left for a friend to pay first")
	errPayAskOwn     = Err(http.StatusConflict, "PAY_ASK_OWN", "this is your own request: a friend pays it")
	errPayAskOver    = Err(http.StatusConflict, "PAY_ASK_OVER", "there is nothing to pay any more")
	errPayTaken      = Err(http.StatusConflict, "PAY_TAKEN", "somebody else is paying it")
	errPayAskWaits   = Err(http.StatusConflict, "PAY_ASK_WAITS", "the order waits for a friend of the customer to pay it")
	errPayAskUnseen  = Err(http.StatusConflict, "PAY_ASK_UNSEEN", "a friend of the customer sent a transfer: say whether it came first")
	errPaidByFriend  = Err(http.StatusConflict, "PAID_BY_FRIEND", "a friend paid this order: it cannot come to more, place another order for the rest")
	errPayAskBusy    = Err(http.StatusConflict, "PAY_ASK_BUSY", "a friend is paying this order right now")
	errPayAskNotHeld = Err(http.StatusConflict, "PAY_ASK_NOT_YOURS", "say first that you pay it")
)

// PayAskIn is what goes with asking a friend to pay.
type PayAskIn struct {
	Note string `json:"note"`
}

func (in *PayAskIn) clean() error {
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > payAskNoteMax {
		return ErrValidation("the note is at most 50 characters")
	}
	return nil
}

// PayAsk is an asking as whoever pays it, or asked, is told of it.
type PayAsk struct {
	Code   string `json:"code"`
	Timing string `json:"timing"` // first, later
	// Status: open, paying (somebody began), checking (the store looks at a
	// transfer), paid, expired, ended
	Status string `json:"status"`
	// EndReason of one ended: self (they pay it themselves), withdrawn,
	// closed (the order was), handed (it left the store)
	EndReason string `json:"end_reason,omitempty"`
	Note      string `json:"note"`
	// Amount is what is to pay, all of the order (DF6); what was paid once paid
	Amount    int64      `json:"amount"`
	Currency  string     `json:"currency"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	// HoldUntil while somebody is paying; Mine: it is who reads this
	HoldUntil *time.Time `json:"hold_until,omitempty"`
	Mine      bool       `json:"mine,omitempty"`
	// PaidHow: credit or transfer
	PaidHow string     `json:"paid_how,omitempty"`
	PaidAt  *time.Time `json:"paid_at,omitempty"`
}

// payAsk is a row of pay_asks.
type payAsk struct {
	id, orderID, branchID, customerID int64
	timing, note, code, status, why   string
	expiresAt, holdUntil, paidAt      *time.Time
	holder, holdAmount                int64
	paidBy, paidAmount                int64
	paidHow                           string
	// by the database's clock: somebody is paying, its time is up, its end
	// was not long ago
	held, late, recent bool
}

const payAskCols = `p.id, p.order_id, p.branch_id, p.customer_id, p.timing, p.note, p.code, p.status, p.end_reason, p.expires_at, p.hold_until, p.paid_at,
	COALESCE(p.holder_id, 0), COALESCE(p.hold_amount, 0), COALESCE(p.paid_by, 0), COALESCE(p.paid_amount, 0), COALESCE(p.paid_how, ''),
	COALESCE(p.hold_until > clock_timestamp(), false), COALESCE(p.expires_at <= clock_timestamp(), false),
	COALESCE(p.ended_at > clock_timestamp() - interval '24 hours', false)`

// readPayAsk reads the asking where picks; nil when there is none.
func readPayAsk(ctx context.Context, q Querier, where string, args ...any) (*payAsk, error) {
	var p payAsk
	err := q.QueryRow(ctx, `SELECT `+payAskCols+` FROM pay_asks p WHERE `+where, args...).Scan(&p.id, &p.orderID, &p.branchID, &p.customerID,
		&p.timing, &p.note, &p.code, &p.status, &p.why, &p.expiresAt, &p.holdUntil, &p.paidAt, &p.holder, &p.holdAmount, &p.paidBy, &p.paidAmount, &p.paidHow,
		&p.held, &p.late, &p.recent)
	if isNoRows(err) {
		return nil, nil
	}
	return &p, err
}

// openPayAsk is the open asking of an order (locked), locked; nil when none.
func openPayAsk(ctx context.Context, tx pgx.Tx, orderID int64) (*payAsk, error) {
	return readPayAsk(ctx, tx, `p.order_id=$1 AND p.status='open' FOR UPDATE`, orderID)
}

// payAskOrder is what the rules read of an order, besides lockOrder's.
type payAskOrder struct {
	customer, payer, brand, due, credit int64
	// left is what is still to be paid of it, by whoever pays
	left     int64
	currency string
	waiting  bool // awaiting_payer
	asked    bool // somebody is or was asked to pay it, and it says so still
	claim    bool // a transfer waits for the store
	// can says a friend may pay an order like this at all (DF1)
	can bool
}

// payAskTellsSQL says asking p is one the order's page tells of: open, over
// with nobody paying, or paid.
const payAskTellsSQL = `(p.status IN ('open', 'expired') OR p.paid_by IS NOT NULL)`

func readPayAskOrder(ctx context.Context, q Querier, orderID int64) (*payAskOrder, error) {
	var o payAskOrder
	err := q.QueryRow(ctx, `SELECT COALESCE(o.customer_id, 0), COALESCE(o.payer_customer_id, 0), o.brand_id, o.total, o.credit_paid,
			CASE WHEN o.payment_status = 'paid' THEN 0 ELSE GREATEST(0, o.total - o.credit_paid - o.pack_paid - COALESCE(o.amount_received, 0)) END,
			o.currency, o.awaiting_payer, `+runPayWaitsSQL+`,
			EXISTS (SELECT 1 FROM pay_asks p WHERE p.order_id = o.id AND `+payAskTellsSQL+`),
			o.kind = 'goods' AND o.service_type IN ('delivery', 'pickup') AND o.order_type IN ('mall', 'web') AND o.customer_id IS NOT NULL
				AND o.group_run_id IS NULL AND o.amount_received IS NULL AND o.pack_paid = 0
				AND o.payer_customer_id IS NULL AND NOT EXISTS (SELECT 1 FROM order_refunds r WHERE r.order_id = o.id)
		FROM orders o WHERE o.id=$1`, orderID).Scan(&o.customer, &o.payer, &o.brand, &o.due, &o.credit, &o.left, &o.currency, &o.waiting, &o.claim, &o.asked, &o.can)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return &o, err
}

// atStore says the order has not left the store: a friend may still pay it
// (DF4, §8).
func (o *lockedOrder) atStore() bool {
	open, _ := addonOpen(o)
	return open
}

// payAskReady says whether the store's orders can be paid by a friend: it
// has it on (F50), its country too, and a code to transfer to (DF1).
func payAskReady(ctx context.Context, q Querier, branchID int64) error {
	// one statement: every quote and every open order asks. The ways are
	// runPayWays', those the store takes and put a code up for
	var on bool
	if err := q.QueryRow(ctx, `SELECT feature_on(b.id, 'pay_ask') AND NOT EXISTS (SELECT 1 FROM pay_ask_settings s WHERE b.country_code = ANY(s.countries_off))
			AND EXISTS (SELECT 1 FROM store_pay_codes k JOIN pay_channels c ON c.id = k.channel_id WHERE k.branch_id = b.id
				AND c.active AND c.country = upper(b.country_code) AND NOT COALESCE(b.pay_settings->'off' @> to_jsonb(c.id), false))
		FROM branches b WHERE b.id=$1`, branchID).Scan(&on); err != nil {
		return err
	}
	if !on {
		return errPayAskOff
	}
	return nil
}

// payAskMay holds to how often one asks (DF14, DF15), at a store's day. The
// customer is locked: two askings at once are counted one after the other.
func payAskMay(ctx context.Context, tx pgx.Tx, b *Branch, customerID int64, first bool) error {
	if err := lockCustomer(ctx, tx, customerID); err != nil {
		return err
	}
	set, err := readPayAskSettings(ctx, tx)
	if err != nil {
		return err
	}
	r := set.Rules
	var open, today int
	var joined time.Time
	var hasOrder bool
	var muted *time.Time
	if err := tx.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM pay_asks p WHERE p.customer_id = c.id AND p.status = 'open')::int,
			(SELECT count(*) FROM pay_asks p WHERE p.customer_id = c.id
				AND (p.created_at AT TIME ZONE $2)::date = (now() AT TIME ZONE $2)::date)::int,
			c.created_at, EXISTS (SELECT 1 FROM orders o WHERE o.customer_id = c.id AND `+levelDoneSQL+`),
			(SELECT m.muted_until FROM community_profiles m WHERE m.customer_id = c.id AND m.muted_until > now())
		FROM customers c WHERE c.id=$1`, customerID, b.location().String()).Scan(&open, &today, &joined, &hasOrder, &muted); err != nil {
		return err
	}
	// one the platform silenced asks nobody for money either
	if muted != nil {
		return errMuted(*muted)
	}
	day := r.Day
	if !hasOrder && time.Since(joined) < time.Duration(r.NewDays)*24*time.Hour {
		day = min(day, r.NewDay)
	}
	limit := func(why string, n int) error {
		return ErrD(http.StatusConflict, "PAY_ASK_LIMIT", "too many requests to pay", map[string]any{"why": why, "max": n})
	}
	switch {
	case open >= r.Open:
		return limit("open", r.Open)
	case today >= day:
		return limit("day", day)
	}
	if !first {
		return nil
	}
	// the last ones of today that waited, all of them in vain (DF15)
	var vain int
	if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE x.status = 'expired')::int FROM (SELECT p.status FROM pay_asks p
			WHERE p.customer_id=$1 AND p.timing='first' AND (p.created_at AT TIME ZONE $2)::date = (now() AT TIME ZONE $2)::date
			ORDER BY p.id DESC LIMIT $3) x`, customerID, b.location().String(), r.Expired).Scan(&vain); err != nil {
		return err
	}
	if vain >= r.Expired {
		return limit("expired", r.Expired)
	}
	return nil
}

// nextClose is when the store closes next, nil when it never does.
func (b *Branch) nextClose(now time.Time) *time.Time {
	at := clockMinutes(b.CloseTime)
	if b.OpenTime == b.CloseTime || at < 0 {
		return nil
	}
	l := now.In(b.location())
	t := time.Date(l.Year(), l.Month(), l.Day(), at/60, at%60, 0, 0, l.Location())
	if !t.After(now) {
		t = time.Date(l.Year(), l.Month(), l.Day()+1, at/60, at%60, 0, 0, l.Location())
	}
	return &t
}

// payAskUntil is how long an order waits for a friend to pay it (DF3, §8):
// half an hour, not past closing; one for later a day at most, until an
// hour before the store starts on it.
func payAskUntil(b *Branch, now time.Time, scheduled *time.Time) (time.Time, error) {
	until := now.Add(payAskFor)
	if scheduled != nil {
		until = now.Add(payAskForLater)
		if last := scheduled.Add(-time.Duration(b.PrepMinutes)*time.Minute - payAskBefore); last.Before(until) {
			until = last
		}
	} else if c := b.nextClose(now); c != nil && c.Before(until) {
		until = *c
	}
	if until.Before(now.Add(payAskLeast)) {
		return until, errPayAskNoTime
	}
	return until, nil
}

// newPayAskCode is a payment link's code, /pay/<code>: 16 letters and digits
// that are not mistaken for one another, not to be guessed.
func newPayAskCode() string {
	b := randomBytes(16)
	for i := range b {
		b[i] = groupCodeLetters[int(b[i])%len(groupCodeLetters)]
	}
	return string(b)
}

func payAskCode(code string) string { return strings.ToLower(strings.TrimSpace(code)) }

// writePayAsk writes down an asking for an order (locked).
func writePayAsk(ctx context.Context, tx pgx.Tx, orderID, branchID, customerID int64, in PayAskIn, until *time.Time) (string, error) {
	timing := "later"
	if until != nil {
		timing = "first"
	}
	code := newPayAskCode()
	if _, err := tx.Exec(ctx, `INSERT INTO pay_asks (order_id, branch_id, customer_id, timing, note, code, expires_at) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		orderID, branchID, customerID, timing, in.Note, code, until); err != nil {
		return "", err
	}
	return code, audit(ctx, tx, branchID, orderID, Actor{Type: "customer", ID: customerID}, "pay_ask.asked", map[string]any{"timing": timing})
}

// placePayAsk is what PlaceOrder asks before it writes an order to be paid
// by a friend first: that the store takes it, that the customer may ask, and
// until when it waits.
func placePayAsk(ctx context.Context, tx pgx.Tx, b *Branch, phone string, in *PlaceOrderInput, cur *Quote) (customerID int64, until time.Time, err error) {
	if err = in.PayAsk.clean(); err != nil {
		return 0, until, err
	}
	if cur.Input.GroupRun != 0 || cur.Totals.Total <= 0 {
		return 0, until, errPayAskNot
	}
	if err = payAskReady(ctx, tx, b.ID); err != nil {
		return 0, until, err
	}
	if until, err = payAskUntil(b, time.Now(), cur.ScheduledFor); err != nil {
		return 0, until, err
	}
	if err = tx.QueryRow(ctx, `SELECT id FROM customers WHERE phone=$1`, phone).Scan(&customerID); isNoRows(err) {
		return 0, until, errPayAskNot
	} else if err != nil {
		return 0, until, err
	}
	// the friend pays all of it: nothing from the customer's own balance,
	// nothing at the door (DF6, DF13)
	in.UseCredit, in.CreditExpected, in.CashTender, in.ChangeTo = false, nil, nil, ""
	return customerID, until, payAskMay(ctx, tx, b, customerID, true)
}

// placedPayCode is the link of an order just placed for a friend to pay, for
// a page whose answer was lost; "" when it is none.
func placedPayCode(ctx context.Context, q Querier, orderID int64) (string, error) {
	var code string
	err := q.QueryRow(ctx, `SELECT code FROM pay_asks WHERE order_id=$1 AND timing='first' ORDER BY id LIMIT 1`, orderID).Scan(&code)
	if isNoRows(err) {
		return "", nil
	}
	return code, err
}

// tokenOrder is the order behind a customer's link when it is theirs.
func tokenOrder(ctx context.Context, q Querier, token string, customerID int64) (int64, error) {
	var id int64
	var owner *int64
	err := q.QueryRow(ctx, `SELECT id, customer_id FROM orders WHERE access_token_hash=$1`, hashToken(token)).Scan(&id, &owner)
	if isNoRows(err) {
		return 0, ErrNotFound
	} else if err != nil {
		return 0, err
	}
	if owner == nil || *owner != customerID {
		return 0, Err(http.StatusForbidden, "NOT_YOURS", "sign in with the number the order is for")
	}
	return id, nil
}

// AskPay asks a friend to pay an order placed to be paid at the door (DF4).
// One that is open already is the one: it goes to others as it is (DF2).
func (a *App) AskPay(ctx context.Context, token string, customerID int64, in PayAskIn) (*PayAsk, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	if err := a.payAskNoteOK(ctx, in.Note); err != nil {
		return nil, err
	}
	orderID, err := tokenOrder(ctx, a.DB, token, customerID)
	if err != nil {
		return nil, err
	}
	var code string
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		p, err := openPayAsk(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if p != nil {
			code = p.code
			return nil
		}
		b, err := readBranch(ctx, tx, o.BranchID)
		if err != nil {
			return err
		}
		if err := payAskReady(ctx, tx, b.ID); err != nil {
			return err
		}
		po, err := readPayAskOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if !po.can || !o.atStore() || po.left <= 0 || po.claim {
			return errPayAskNot
		}
		if err := payAskMay(ctx, tx, b, customerID, false); err != nil {
			return err
		}
		if code, err = writePayAsk(ctx, tx, orderID, b.ID, customerID, in, nil); err != nil {
			return err
		}
		if err := bump(ctx, tx, orderID); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: b.ID, OrderID: orderID})
	})
	if err != nil {
		return nil, err
	}
	return a.PayAskOf(ctx, code, customerID)
}

// PayAskOf is an asking as the customer (0: nobody signed in) reads it.
func (a *App) PayAskOf(ctx context.Context, code string, customerID int64) (*PayAsk, error) {
	p, err := readPayAsk(ctx, a.DB, `p.code=$1`, payAskCode(code))
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, ErrNotFound
	}
	o, err := readPayAskOrder(ctx, a.DB, p.orderID)
	if err != nil {
		return nil, err
	}
	v := &PayAsk{Code: p.code, Timing: p.timing, Status: p.status, EndReason: p.why, Note: p.note, Amount: o.due, Currency: o.currency,
		ExpiresAt: p.expiresAt, PaidHow: p.paidHow, PaidAt: p.paidAt}
	switch {
	case p.paidBy != 0:
		v.Amount, v.Mine = p.paidAmount, p.paidBy == customerID
	case p.status == "open" && o.claim:
		v.Status, v.Mine = "checking", p.holder != 0 && p.holder == customerID
	case p.status == "open" && p.held:
		v.Status, v.HoldUntil, v.Mine = "paying", p.holdUntil, p.holder == customerID
	}
	return v, nil
}

// payAskTx runs fn on the asking behind code: its order locked, then
// itself. It must be another customer's than who asks to pay.
func (a *App) payAskTx(ctx context.Context, code string, customerID int64,
	fn func(tx pgx.Tx, p *payAsk, o *lockedOrder, po *payAskOrder) error) error {
	var orderID int64
	err := a.DB.QueryRow(ctx, `SELECT order_id FROM pay_asks WHERE code=$1`, payAskCode(code)).Scan(&orderID)
	if isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		p, err := readPayAsk(ctx, tx, `p.code=$1 FOR UPDATE`, payAskCode(code))
		if err != nil {
			return err
		}
		if p == nil { // its link was changed meanwhile
			return ErrNotFound
		}
		if p.customerID == customerID {
			return errPayAskOwn
		}
		po, err := readPayAskOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		return fn(tx, p, o, po)
	})
}

// mayPay says whether the customer may begin to pay an asking, or go on
// (DF5): it is open, its time is not up (one who began before has their ten
// minutes), nobody else is paying, no transfer waits for the store.
func (p *payAsk) mayPay(customerID int64, o *lockedOrder, po *payAskOrder) error {
	mine := p.held && p.holder == customerID
	switch {
	case p.status != "open" || !po.can || !o.atStore() || po.left <= 0:
		return errPayAskOver
	case po.claim:
		if p.holder == customerID {
			return errRunPayWait
		}
		return errPayTaken
	case p.held && !mine:
		return ErrD(http.StatusConflict, errPayTaken.Code, errPayTaken.Message, map[string]any{"until": p.holdUntil})
	case p.late && !mine:
		return errPayAskOver
	}
	return nil
}

// TakePayAsk is a friend saying they pay it: the order is theirs to pay for
// ten minutes (DF5).
func (a *App) TakePayAsk(ctx context.Context, code string, customerID int64) (*PayAsk, error) {
	err := a.payAskTx(ctx, code, customerID, func(tx pgx.Tx, p *payAsk, o *lockedOrder, po *payAskOrder) error {
		if err := p.mayPay(customerID, o, po); err != nil {
			return err
		}
		// their time is up with the order's once it began again and again
		if p.late {
			return nil
		}
		if err := p.hold(ctx, tx, customerID, po.due); err != nil {
			return err
		}
		if err := bump(ctx, tx, p.orderID); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: p.branchID, OrderID: p.orderID})
	})
	if err != nil {
		return nil, err
	}
	return a.PayAskOf(ctx, code, customerID)
}

// hold gives the customer the asking to pay for the next ten minutes, at
// what it comes to.
func (p *payAsk) hold(ctx context.Context, tx pgx.Tx, customerID, amount int64) error {
	if _, err := tx.Exec(ctx, `UPDATE pay_asks SET holder_id=$2, hold_until=clock_timestamp() + make_interval(secs => $3), hold_amount=$4 WHERE id=$1`,
		p.id, customerID, int(payAskHold.Seconds()), amount); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO pay_ask_holds (ask_id, customer_id, amount)
		SELECT $1, $2, $3 WHERE NOT EXISTS (SELECT 1 FROM pay_ask_holds h WHERE h.ask_id=$1 AND h.customer_id=$2 AND h.amount=$3)`, p.id, customerID, amount); err != nil {
		return err
	}
	if err := p.wouldAfterAll(ctx, tx, customerID); err != nil {
		return err
	}
	return payAskMoved(ctx, tx, p.id)
}

// wouldAfterAll takes back the 这次不了 of a friend who pays it after all.
func (p *payAsk) wouldAfterAll(ctx context.Context, tx pgx.Tx, customerID int64) error {
	_, err := tx.Exec(ctx, `UPDATE pay_ask_looks SET declined_at=NULL WHERE ask_id=$1 AND customer_id=$2 AND declined_at IS NOT NULL`, p.id, customerID)
	return err
}

// release lets others pay the asking again.
func (p *payAsk) release(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `UPDATE pay_asks SET holder_id=NULL, hold_until=NULL, hold_amount=NULL WHERE id=$1`, p.id); err != nil {
		return err
	}
	return payAskMoved(ctx, tx, p.id)
}

// LeavePayAsk is a friend who began to pay letting others do it.
func (a *App) LeavePayAsk(ctx context.Context, code string, customerID int64) (*PayAsk, error) {
	err := a.payAskTx(ctx, code, customerID, func(tx pgx.Tx, p *payAsk, _ *lockedOrder, po *payAskOrder) error {
		if p.status != "open" || p.holder != customerID {
			return nil
		}
		if po.claim {
			return errRunPayWait
		}
		if err := p.release(ctx, tx); err != nil {
			return err
		}
		if err := bump(ctx, tx, p.orderID); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: p.branchID, OrderID: p.orderID})
	})
	if err != nil {
		return nil, err
	}
	return a.PayAskOf(ctx, code, customerID)
}

func errPayAskChanged(due int64) error {
	return ErrD(http.StatusConflict, "PAY_CHANGED", "what is to pay changed, please look again", map[string]any{"due": due})
}

// PayAskPayIn is a friend paying from their balance: Amount is what their
// page showed (DF6).
type PayAskPayIn struct {
	Amount int64 `json:"amount"`
}

// PayFromBalance pays an asking from the friend's own balance at the store,
// all of the order at once (DF7). What the one who placed the order paid of
// it from theirs goes back to them in the same moment (DF9).
func (a *App) PayFromBalance(ctx context.Context, code string, customerID int64, idemKey string, in PayAskPayIn) (*PayAsk, error) {
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	actor := Actor{Type: "customer", ID: customerID}
	err := a.payAskTx(ctx, code, customerID, func(tx pgx.Tx, p *payAsk, o *lockedOrder, po *payAskOrder) error {
		return idemOnce(ctx, tx, fmt.Sprintf("pay-ask:%d:%d", p.id, customerID), idemKey, in, func() error {
			if err := p.mayPay(customerID, o, po); err != nil {
				return err
			}
			if in.Amount != po.due {
				return errPayAskChanged(po.due)
			}
			if err := lockPayers(ctx, tx, customerID, po.customer); err != nil {
				return err
			}
			if err := giveCreditBack(ctx, tx, p.orderID, po.credit, Actor{Type: "system"}, "a friend paid the order"); err != nil {
				return err
			}
			used, err := useCredit(ctx, tx, p.orderID, customerID, po.due, actor)
			if err != nil {
				return err
			}
			if used != po.due {
				return ErrD(http.StatusConflict, "CREDIT_SHORT", "the store balance does not hold that much", map[string]any{"have": used, "due": po.due})
			}
			if err := a.payAskPaid(ctx, tx, o, p, customerID, "credit", po.due, 0, actor); err != nil {
				return err
			}
			return notify(ctx, tx, Event{BranchID: p.branchID, OrderID: p.orderID})
		})
	})
	if err != nil {
		return nil, err
	}
	return a.PayAskOf(ctx, code, customerID)
}

// lockPayers locks two customers by their number, before any account of
// either: what one pays and the other has back in one transaction, and two
// friends who pay for each other, never wait for one another.
func lockPayers(ctx context.Context, tx pgx.Tx, a, b int64) error {
	for _, id := range []int64{min(a, b), max(a, b)} {
		if id == 0 {
			continue
		}
		if err := lockCustomer(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// payAskPaid writes down who paid the order (locked) and how, its money
// moved already: the asking is over, nothing is paid at the door (DF13), the
// store sees it from now on (DF3). An order that was closed when the
// transfer came stays closed, and all of it is the payer's to have back.
func (a *App) payAskPaid(ctx context.Context, tx pgx.Tx, o *lockedOrder, p *payAsk, payer int64, how string, amount, claim int64, actor Actor) error {
	if _, err := tx.Exec(ctx, `UPDATE pay_asks SET status = CASE WHEN status = 'open' THEN 'paid' ELSE status END, paid_by=$2, paid_how=$3,
			paid_amount=$4, paid_at=now(), claim_id=NULLIF($5::bigint, 0), ended_at=COALESCE(ended_at, now()),
			holder_id=NULL, hold_until=NULL, hold_amount=NULL WHERE id=$1`, p.id, payer, how, amount, claim); err != nil {
		return err
	}
	if err := p.wouldAfterAll(ctx, tx, payer); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET payer_customer_id=$2, cash_tender=NULL, change_to=NULL WHERE id=$1`, o.ID, payer); err != nil {
		return err
	}
	if err := payAskSeen(ctx, tx, o.ID); err != nil {
		return err
	}
	// goods asked to be added that the store did not take yet would make it
	// more than was paid (DF10)
	if _, err := tx.Exec(ctx, `UPDATE order_batches SET status='cancelled', decided_at=now() WHERE order_id=$1 AND status='pending'`, o.ID); err != nil {
		return err
	}
	// the change a rider was given for it goes back in the drawer
	var rider int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT rider_id FROM delivery_tasks WHERE order_id=$1 AND status='assigned'), 0)`, o.ID).Scan(&rider); err != nil {
		return err
	}
	if rider != 0 {
		if err := changeBackTx(ctx, tx, o.ID, rider, "paid", actor); err != nil {
			return err
		}
	}
	if err := audit(ctx, tx, o.BranchID, o.ID, actor, "pay_ask.paid", map[string]any{"by": payer, "how": how, "amount": amount, "late": p.status != "open"}); err != nil {
		return err
	}
	return a.payAskPaidTold(ctx, tx, o, p, payer, how, amount)
}

// payAskPaidTold tells everyone: the one who asked, in their messages and
// where they asked; the friend, when the store had to say their transfer
// came. On an order closed meanwhile only the friend, who has it back.
func (a *App) payAskPaidTold(ctx context.Context, tx pgx.Tx, o *lockedOrder, p *payAsk, payer int64, how string, amount int64) error {
	if err := payAskMoved(ctx, tx, p.id); err != nil {
		return err
	}
	if o.Acceptance == "rejected" || o.Acceptance == "cancelled" {
		return a.payAskTell(ctx, tx, p, payer, p.customerID, "pay_ask_came_late", amount)
	}
	if err := a.payAskTell(ctx, tx, p, p.customerID, payer, "pay_ask_paid", amount); err != nil {
		return err
	}
	if how == "transfer" {
		if err := a.payAskTell(ctx, tx, p, payer, p.customerID, "pay_ask_received", amount); err != nil {
			return err
		}
	}
	var currency string
	if err := tx.QueryRow(ctx, `SELECT currency FROM orders WHERE id=$1`, o.ID).Scan(&currency); err != nil {
		return err
	}
	return a.payAskSaid(ctx, tx, p, payer, amount, currency)
}

// payAskSeen shows the store an order that waited for a friend: its time to
// accept it runs from now (DF3).
func payAskSeen(ctx context.Context, tx pgx.Tx, orderID int64) error {
	_, err := tx.Exec(ctx, `UPDATE orders SET awaiting_payer=false, version=version+1, updated_at=now(),
			accept_deadline=now() + make_interval(mins => (SELECT b.accept_timeout_minutes FROM branches b WHERE b.id = orders.branch_id))
		WHERE id=$1 AND awaiting_payer`, orderID)
	return err
}

// ---- a transfer (DF8) ----

// lateAmount is what a friend began to pay of an asking, once the order was
// closed or the one who placed it pays it themselves (§8, DF-S6): within a
// day of it, when no money is on the order that way yet. 0: no such thing.
func (p *payAsk) lateAmount(ctx context.Context, q Querier, customerID int64, o *lockedOrder, po *payAskOrder) (int64, error) {
	if p.status != "expired" && p.status != "ended" || !p.recent || p.paidBy != 0 || po.claim {
		return 0, nil
	}
	closed := o.Acceptance == "cancelled" || o.Acceptance == "rejected"
	again := (p.why == "self" || p.why == "withdrawn") && po.can && o.atStore() && po.left > 0
	if !closed && !again {
		return 0, nil
	}
	var amount int64
	err := q.QueryRow(ctx, `SELECT COALESCE((SELECT h.amount FROM pay_ask_holds h WHERE h.ask_id = p.id AND h.customer_id=$2 ORDER BY h.id DESC LIMIT 1), 0)
		FROM pay_asks p JOIN orders o ON o.id = p.order_id WHERE p.id=$1 AND o.amount_received IS NULL AND o.payer_customer_id IS NULL
			AND NOT EXISTS (SELECT 1 FROM pay_asks x WHERE x.order_id = p.order_id AND x.status = 'open')`, p.id, customerID).Scan(&amount)
	if isNoRows(err) {
		return 0, nil
	} else if err != nil || again && amount < po.due {
		return 0, err
	}
	return amount, nil
}

// payAskClaimer says whether the customer may send a transfer for the
// asking, and of how much: what it comes to, or what it came to when they
// began (it may have got smaller since: what is too much goes back, P6).
func (p *payAsk) payAskClaimer(ctx context.Context, q Querier, customerID int64, o *lockedOrder, po *payAskOrder) (due, began int64, late bool, err error) {
	if p.status == "open" {
		if p.held && p.holder != customerID || po.claim {
			return 0, 0, false, p.mayPay(customerID, o, po)
		}
		if !po.can || !o.atStore() || po.left <= 0 {
			return 0, 0, false, errPayAskOver
		}
		err := q.QueryRow(ctx, `SELECT amount FROM pay_ask_holds WHERE ask_id=$1 AND customer_id=$2 ORDER BY id DESC LIMIT 1`, p.id, customerID).Scan(&began)
		if isNoRows(err) {
			return 0, 0, false, errPayAskNotHeld
		}
		return po.due, began, false, err
	}
	amount, err := p.lateAmount(ctx, q, customerID, o, po)
	if err != nil {
		return 0, 0, false, err
	}
	if amount == 0 {
		return 0, 0, false, errPayAskOver
	}
	return amount, amount, true, nil
}

// PayAskCodePic is the picture of the store's code for one of its ways, to a
// friend who may transfer.
func (a *App) PayAskCodePic(ctx context.Context, code string, customerID, channelID int64) (File, error) {
	var branchID int64
	err := a.payAskTx(ctx, code, customerID, func(tx pgx.Tx, p *payAsk, o *lockedOrder, po *payAskOrder) error {
		branchID = p.branchID
		_, _, _, err := p.payAskClaimer(ctx, tx, customerID, o, po)
		return err
	})
	if err != nil {
		return File{}, err
	}
	return a.payCodeFile(ctx, branchID, channelID)
}

// AddPayAskProof keeps the screenshot of a friend's transfer.
func (a *App) AddPayAskProof(ctx context.Context, code string, customerID int64, up Upload) (int64, error) {
	var branchID int64
	err := a.payAskTx(ctx, code, customerID, func(tx pgx.Tx, p *payAsk, o *lockedOrder, po *payAskOrder) error {
		branchID = p.branchID
		_, _, _, err := p.payAskClaimer(ctx, tx, customerID, o, po)
		return err
	})
	if err != nil {
		return 0, err
	}
	return a.AddStorePayFile(ctx, branchID, 0, customerID, up)
}

// ClaimPayAsk is a friend saying they transferred what the order comes to
// (DF8). The store sees an order that waited for it from now on, and looks
// whether the money came before it accepts it (DF3).
func (a *App) ClaimPayAsk(ctx context.Context, code string, customerID int64, in RunPayIn) (*PayAsk, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	actor := Actor{Type: "customer", ID: customerID}
	err := a.payAskTx(ctx, code, customerID, func(tx pgx.Tx, p *payAsk, o *lockedOrder, po *payAskOrder) error {
		due, began, late, err := p.payAskClaimer(ctx, tx, customerID, o, po)
		if err != nil {
			return err
		}
		amount := due
		if in.Amount != nil && *in.Amount != due {
			if *in.Amount != began || began < due {
				return errPayAskChanged(due)
			}
			amount = began
		}
		ways, err := customerPayWays(ctx, tx, p.branchID)
		if err != nil {
			return err
		}
		claim, err := sendClaim(ctx, tx, p.orderID, p.branchID, customerID, amount, ways, in)
		if err != nil {
			return err
		}
		closed := o.Acceptance == "cancelled" || o.Acceptance == "rejected"
		if late && !closed {
			// they pay it after all: it is being paid by a friend again
			if _, err := tx.Exec(ctx, `UPDATE pay_asks SET status='open', timing='later', end_reason='', expires_at=NULL, ended_at=NULL WHERE id=$1`, p.id); err != nil {
				return err
			}
		}
		if !closed {
			if err := p.hold(ctx, tx, customerID, amount); err != nil {
				return err
			}
			if err := payAskSeen(ctx, tx, p.orderID); err != nil {
				return err
			}
		}
		if err := bump(ctx, tx, p.orderID); err != nil {
			return err
		}
		if err := audit(ctx, tx, p.branchID, p.orderID, actor, "pay_ask.claimed", map[string]any{"claim": claim, "channel_id": in.ChannelID,
			"amount": amount, "ref": in.Ref, "late": late}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: p.branchID, OrderID: p.orderID})
	})
	if err != nil {
		return nil, err
	}
	return a.PayAskOf(ctx, code, customerID)
}

// DecidePayAsk is the store saying a friend's transfer came or did not. One
// that came pays the order (DF8): what the customer paid from their own
// balance goes back to them (DF9), and an order that waited for it is
// accepted at once ("已收款，接单"). One that did not: the friend has ten
// minutes to send it again, the customer may ask others. On an order closed
// meanwhile the money is the friend's to have back, all of it (P6, DF-S6).
func (a *App) DecidePayAsk(ctx context.Context, branchID, orderID int64, in RunPayDecision, u *User) (*Order, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	came := *in.OK
	actor := staffActor(u)
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if o.BranchID != branchID {
			return ErrNotFound
		}
		// the one the transfer is for: the open one, or of a closed order
		// the one its sender began to pay
		p, err := readPayAsk(ctx, tx, `p.order_id=$1 AND p.paid_by IS NULL AND (p.status = 'open' OR EXISTS (SELECT 1 FROM order_pay_claims c
				JOIN pay_ask_holds h ON h.customer_id = c.customer_id WHERE c.order_id=$1 AND c.status='submitted' AND h.ask_id = p.id))
			ORDER BY p.status = 'open' DESC, p.id DESC LIMIT 1 FOR UPDATE`, orderID)
		if err != nil {
			return err
		}
		if p == nil {
			return ErrInvalidState("there is no transfer to look at")
		}
		po, err := readPayAskOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if groupMayUse(u, branchID, po.brand) != nil {
			return ErrNotFound
		}
		c, err := waitingClaim(ctx, tx, orderID, in.Claim)
		if err != nil {
			return err
		}
		var payer int64
		if err := tx.QueryRow(ctx, `SELECT customer_id FROM order_pay_claims WHERE id=$1`, c.ID).Scan(&payer); err != nil {
			return err
		}
		closed := o.Acceptance == "rejected" || o.Acceptance == "cancelled"
		// it cannot come to more while the transfer is looked at (DF10)
		if came && !closed && (po.due > c.Amount || !po.can) {
			return ErrD(http.StatusConflict, "PAY_CHANGED", "the order changed after the transfer: say it did not come and ask for the rest",
				map[string]any{"due": po.due, "claim": c.Amount})
		}
		if came && !closed {
			if err := giveCreditBack(ctx, tx, orderID, po.credit, Actor{Type: "system"}, "a friend paid the order"); err != nil {
				return err
			}
		}
		if err := answerClaim(ctx, tx, orderID, c, came, actor.ID); err != nil {
			return err
		}
		if err := bump(ctx, tx, orderID); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, orderID, actor, "pay_ask.checked", map[string]any{"ok": came, "claim": c.ID, "amount": c.Amount,
			"closed": closed}); err != nil {
			return err
		}
		if came {
			if err := a.payAskPaid(ctx, tx, o, p, payer, "transfer", c.Amount, c.ID, actor); err != nil {
				return err
			}
			if p.timing == "first" && o.Acceptance == "pending" {
				return a.acceptTx(ctx, tx, o, actor)
			}
		} else if !closed {
			// their ten minutes again, and the order's with them
			if err := p.hold(ctx, tx, payer, po.due); err != nil {
				return err
			}
			if p.timing == "first" {
				if _, err := tx.Exec(ctx, `UPDATE pay_asks SET expires_at=GREATEST(expires_at, hold_until) WHERE id=$1`, p.id); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE orders SET awaiting_payer=true WHERE id=$1`, orderID); err != nil {
					return err
				}
			}
			if err := a.payAskTell(ctx, tx, p, payer, p.customerID, "pay_ask_not_received", c.Amount); err != nil {
				return err
			}
			if err := a.payAskTell(ctx, tx, p, p.customerID, payer, "pay_ask_refused", c.Amount); err != nil {
				return err
			}
		}
		return notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID})
	})
}

// ---- the one who asked ----

// EndPayAsk is the one who asked not waiting any longer (§4.3): self, they
// pay it themselves, at the door (an order that waited is the store's from
// now on); withdrawn, nobody is asked any more and the order goes its way.
// An order that waited is taken back by cancelling it (CustomerCancel).
// Neither while a friend is paying (they may have sent the money).
func (a *App) EndPayAsk(ctx context.Context, token string, customerID int64, how string) (*Order, error) {
	if how != "self" && how != "withdrawn" {
		return nil, ErrValidation("how is self or withdrawn")
	}
	orderID, err := tokenOrder(ctx, a.DB, token, customerID)
	if err != nil {
		return nil, err
	}
	_, err = a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		p, err := openPayAsk(ctx, tx, orderID)
		if err != nil || p == nil {
			return err // over already
		}
		if err := payAskIdle(ctx, tx, p); err != nil {
			return err
		}
		if p.timing == "first" {
			if how == "withdrawn" {
				return ErrInvalidState("cancel the order, or pay it yourself")
			}
			// as placing it now would be refused
			b, err := readBranch(ctx, tx, o.BranchID)
			if err != nil {
				return err
			}
			var scheduled bool
			if err := tx.QueryRow(ctx, `SELECT scheduled_for IS NOT NULL FROM orders WHERE id=$1`, orderID).Scan(&scheduled); err != nil {
				return err
			}
			if !b.takesOrders() || !scheduled && !b.isOpen(time.Now()) {
				return errStoreClosed
			}
		}
		if err := endPayAsk(ctx, tx, p.id, "ended", how); err != nil {
			return err
		}
		if err := payAskSeen(ctx, tx, orderID); err != nil {
			return err
		}
		if err := bump(ctx, tx, orderID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, orderID, Actor{Type: "customer", ID: customerID}, "pay_ask.ended", map[string]any{"why": how}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: orderID})
	})
	if err != nil {
		return nil, err
	}
	return a.OrderByToken(ctx, token)
}

// payAskIdle refuses while a friend is paying the asking, or the store looks
// at their transfer.
func payAskIdle(ctx context.Context, q Querier, p *payAsk) error {
	var claim bool
	if err := q.QueryRow(ctx, `SELECT `+runPayWaitsSQL+` FROM orders o WHERE o.id=$1`, p.orderID).Scan(&claim); err != nil {
		return err
	}
	switch {
	case claim:
		return ErrD(http.StatusConflict, errPayAskBusy.Code, errPayAskBusy.Message, map[string]any{"checking": true})
	case p.held:
		return ErrD(http.StatusConflict, errPayAskBusy.Code, errPayAskBusy.Message, map[string]any{"until": p.holdUntil})
	}
	return nil
}

func endPayAsk(ctx context.Context, tx pgx.Tx, id int64, status, why string) error {
	if _, err := tx.Exec(ctx, `UPDATE pay_asks SET status=$2, end_reason=$3, ended_at=now(), holder_id=NULL, hold_until=NULL, hold_amount=NULL
		WHERE id=$1 AND status='open'`, id, status, why); err != nil {
		return err
	}
	return payAskMoved(ctx, tx, id)
}

// ---- what the rest of an order's life asks ----

// unseenSQL is an order o the store does not see yet: of a 商家拼单 that
// still takes orders (SJ23), or waiting for a friend to pay it (DF3).
const unseenSQL = `(o.awaiting_payer OR ` + runWaitingSQL + `)`

// payAskMayCancel refuses the customer cancelling their order while a friend
// is paying it (§4.3).
func payAskMayCancel(ctx context.Context, tx pgx.Tx, orderID int64) error {
	p, err := openPayAsk(ctx, tx, orderID)
	if err != nil || p == nil {
		return err
	}
	return payAskIdle(ctx, tx, p)
}

// payAskMayAccept refuses accepting by hand an order that waits for a friend
// to pay it, or whose friend's transfer nobody looked at (DF3). An order
// paid at the door unless somebody does is accepted as any (DF4).
func payAskMayAccept(ctx context.Context, tx pgx.Tx, orderID int64) error {
	p, err := openPayAsk(ctx, tx, orderID)
	if err != nil || p == nil || p.timing != "first" {
		return err
	}
	var waiting bool
	if err := tx.QueryRow(ctx, `SELECT awaiting_payer FROM orders WHERE id=$1`, orderID).Scan(&waiting); err != nil {
		return err
	}
	if waiting {
		return errPayAskWaits
	}
	return payAskUnseen(ctx, tx, orderID)
}

// payAskUnseen says whose transfer of how much is looked at first.
func payAskUnseen(ctx context.Context, q Querier, orderID int64) error {
	var name, phone, currency string
	var amount int64
	err := q.QueryRow(ctx, `SELECT COALESCE(w.nickname, ''), COALESCE(w.phone, ''), c.amount, o.currency FROM order_pay_claims c
		JOIN orders o ON o.id = c.order_id LEFT JOIN customers w ON w.id = c.customer_id
		WHERE c.order_id=$1 AND c.status='submitted' ORDER BY c.id DESC LIMIT 1`, orderID).Scan(&name, &phone, &amount, &currency)
	if isNoRows(err) {
		return errPayAskUnseen
	} else if err != nil {
		return err
	}
	return ErrD(http.StatusConflict, errPayAskUnseen.Code, errPayAskUnseen.Message, map[string]any{"payer": payerName(name, phone), "amount": amount, "currency": currency})
}

// payAskLeaves is the order (locked) leaving the store or the counter: a
// transfer nobody looked at is looked at first (§7), else the customer and
// their friend both pay; with none, nobody is asked any more (§8).
func payAskLeaves(ctx context.Context, tx pgx.Tx, orderID int64) error {
	p, err := openPayAsk(ctx, tx, orderID)
	if err != nil || p == nil {
		return err
	}
	var claim bool
	if err := tx.QueryRow(ctx, `SELECT `+runPayWaitsSQL+` FROM orders o WHERE o.id=$1`, orderID).Scan(&claim); err != nil {
		return err
	}
	if claim {
		return payAskUnseen(ctx, tx, orderID)
	}
	return endPayAsk(ctx, tx, p.id, "ended", "handed")
}

// payAskClosed ends the asking of an order being closed (closeOrder).
func payAskClosed(ctx context.Context, tx pgx.Tx, orderID int64, why string) error {
	p, err := openPayAsk(ctx, tx, orderID)
	if err != nil || p == nil {
		return err
	}
	if why == payAskExpiredWhy {
		return endPayAsk(ctx, tx, p.id, "expired", "")
	}
	return endPayAsk(ctx, tx, p.id, "ended", "closed")
}

// payAskKeeps refuses an order (locked) coming to more once a friend paid it
// (DF10), or while one is paying it: what they pay is what it came to.
func payAskKeeps(ctx context.Context, tx pgx.Tx, orderID, total int64) error {
	var was, payer int64
	var asked bool
	if err := tx.QueryRow(ctx, `SELECT o.total, COALESCE(o.payer_customer_id, 0), EXISTS (SELECT 1 FROM pay_asks p WHERE p.order_id = o.id AND p.status = 'open')
		FROM orders o WHERE o.id=$1`, orderID).Scan(&was, &payer, &asked); err != nil {
		return err
	}
	if total <= was {
		if asked && total < was {
			// every card sent says the new amount
			return payAsksOfMoved(ctx, tx, orderID)
		}
		return nil
	}
	if payer != 0 {
		return errPaidByFriend
	}
	if !asked {
		return nil
	}
	return payAskMayCancel(ctx, tx, orderID)
}

// payAsksOfMoved is payAskMoved of an order's open asking.
func payAsksOfMoved(ctx context.Context, tx pgx.Tx, orderID int64) error {
	p, err := openPayAsk(ctx, tx, orderID)
	if err != nil || p == nil {
		return err
	}
	return payAskMoved(ctx, tx, p.id)
}

// payAddonWhy is why an order of a friend's takes no more goods: paid by one,
// or waiting for one to pay it.
func payAddonWhy(paid bool) string {
	if paid {
		return "paid_by_friend"
	}
	return "awaiting_payer"
}

// orderPayer is who paid the order for the one who placed it, 0 for nobody:
// what it gives back is theirs (DF12).
func orderPayer(ctx context.Context, q Querier, orderID int64) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT COALESCE(payer_customer_id, 0) FROM orders WHERE id=$1`, orderID).Scan(&id)
	return id, err
}

// RunPayAskClock cancels the orders no friend paid in time (DF3): nobody is
// paying them and no transfer waits for the store. What they held goes back
// as with any order that closes. It returns how many it cancelled.
func (a *App) RunPayAskClock(ctx context.Context) (int, error) {
	if err := a.warnPayAsks(ctx); err != nil {
		return 0, err
	}
	n := 0
	failed := []int64{}
	var errs []error
	for {
		var id int64
		done, closed := false, false
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			id, done, closed = 0, false, false
			err := tx.QueryRow(ctx, `SELECT o.id FROM pay_asks p JOIN orders o ON o.id = p.order_id
				WHERE p.status = 'open' AND p.timing = 'first' AND p.expires_at <= clock_timestamp()
					AND (p.hold_until IS NULL OR p.hold_until <= clock_timestamp()) AND NOT `+runPayWaitsSQL+` AND NOT (o.id = ANY($1))
				ORDER BY p.expires_at LIMIT 1 FOR UPDATE OF o SKIP LOCKED`, failed).Scan(&id)
			if isNoRows(err) {
				done = true
				return nil
			} else if err != nil {
				return err
			}
			o, err := lockOrder(ctx, tx, id)
			if err != nil {
				return err
			}
			// read before the lock, somebody may have begun to pay it
			p, err := openPayAsk(ctx, tx, id)
			if err != nil || p == nil || o.Acceptance != "pending" {
				return err
			}
			if p.held || !p.late {
				return nil
			}
			closed = true
			return a.closeOrder(ctx, tx, o, "cancelled", payAskExpiredWhy, Actor{Type: "system"})
		})
		if err != nil {
			if id == 0 {
				return n, errors.Join(append(errs, err)...)
			}
			failed = append(failed, id)
			errs = append(errs, fmt.Errorf("order %d: %w", id, err))
			continue
		}
		if closed {
			n++
		} else if !done {
			failed = append(failed, id) // somebody is on it: the next tick looks again
		}
		if done {
			return n, errors.Join(errs...)
		}
	}
}

// warnPayAsks tells those whose order nobody paid yet, once, that it is
// cancelled in five minutes (§8): not one somebody is paying.
func (a *App) warnPayAsks(ctx context.Context) error {
	for range 200 {
		done := false
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			p, err := readPayAsk(ctx, tx, `p.status = 'open' AND p.timing = 'first' AND p.warned_at IS NULL
				AND p.expires_at > clock_timestamp() AND p.expires_at <= clock_timestamp() + make_interval(secs => $1)
				AND (p.hold_until IS NULL OR p.hold_until <= clock_timestamp())
				AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.id = p.order_id AND `+runPayWaitsSQL+`)
				ORDER BY p.expires_at LIMIT 1 FOR UPDATE SKIP LOCKED`, payAskSoon.Seconds())
			if err != nil || p == nil {
				done = err == nil
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE pay_asks SET warned_at=now() WHERE id=$1`, p.id); err != nil {
				return err
			}
			var due int64
			if err := tx.QueryRow(ctx, `SELECT total FROM orders WHERE id=$1`, p.orderID).Scan(&due); err != nil {
				return err
			}
			return a.payAskTell(ctx, tx, p, p.customerID, p.customerID, "pay_ask_soon", due)
		})
		if err != nil || done {
			return err
		}
	}
	return nil
}
