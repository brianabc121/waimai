package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/brianabc121/waimai/internal/pricing"
	"github.com/jackc/pgx/v5"
)

// The change the store gives a rider (docs/CASH_CHANGE_DESIGN.md §5.4,
// §14.5; rules LQ8–LQ10 in docs/PRICING_CHECK.md §2.2k), since
// docs/RIDER_FINISH_DESIGN.md (Q1, rules PS8, PS9 in §2.2l) for one order at
// a time: each order paid in cash at the door gets its change from the
// drawer when it is given to a rider, what the customer said they will pay
// with less what is to take there, or worked out to a note customers
// usually hold (pricing.ChangeFor). It leaves the drawer the moment it is
// given and comes back the moment it is handed in (LQ8, like the staff's
// cash, P7); it is not takings and no order, bill or statement reads it.
// Taken off the rider before they left with it (the order taken back, given
// to another, cancelled), it comes back by itself (PS9). What a rider holds
// is the change out plus the cash taken at the door not handed in yet
// (LQ10), worked out here and shown as it is. Change that comes back short
// keeps its gap in the rider's name until it is handed in after all or the
// owner lets it go (Q16): the system only keeps the record.

// floatMax bounds the change of one order (a typing slip of a few zeros).
const floatMax = 100_000_000_00

// changeNotes is how many of the biggest note customers usually hold the
// change of an order the customer said nothing of may come to at most
// (₱10,000 in the Philippines, §7).
const changeNotes = 10

// branchBigNotes is the notes customers usually hold in the store's country,
// once the platform checked its cash table and the store takes its money;
// none otherwise (a table counts only once checked, as for rounding: the
// change of an order the customer said nothing of is then not worked out,
// the desk types it).
func branchBigNotes(ctx context.Context, q Querier, branchID int64) ([]int64, error) {
	var country, currency string
	var big []int64
	err := q.QueryRow(ctx, `SELECT upper(b.country_code), b.currency, r.big_notes FROM branches b
		LEFT JOIN cash_rules r ON r.country = upper(b.country_code) AND r.verified_at IS NOT NULL
		WHERE b.id = $1`, branchID).Scan(&country, &currency, &big)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil || CurrencyOf(country) != currency {
		return nil, err
	}
	return big, nil
}

// changeCap is the most change one order may be given: what the customer
// said they will pay with; said nothing, changeNotes of the biggest note
// customers hold; no such notes, floatMax.
func changeCap(tender *int64, big []int64) int64 {
	if tender != nil {
		return *tender
	}
	if len(big) > 0 {
		return changeNotes * slices.Max(big)
	}
	return floatMax
}

// errChangeOver: the change typed is more than the order may be given.
func errChangeOver(max int64) error {
	return ErrD(http.StatusUnprocessableEntity, "CHANGE_OVER", "more change than this order may be given",
		map[string]any{"max": max})
}

// giveChangeTx gives the rider the change of the locked order the moment it
// is given to them (PS8): typed, what the desk showed and typed for an
// order whose amount to take was due (AMOUNT_CHANGED when it is not now);
// nil, worked out. An order with nothing to take in cash (paid, a delivery
// platform's) gets none; a rider who holds this order's change already (it
// came back to them undelivered and goes out with them again) keeps it.
// shown: typed is not typed, it is the change the desk showed as given to
// the rider the order is taken from (the desk cannot type another for it).
func giveChangeTx(ctx context.Context, tx pgx.Tx, o *lockedOrder, riderID int64, typed, due *int64, shown bool, actor Actor) (bool, error) {
	var held bool
	var orderType string
	var tender *int64
	if err := tx.QueryRow(ctx, `SELECT order_type, cash_tender,
			EXISTS (SELECT 1 FROM rider_floats WHERE order_id = $1 AND rider_id = $2 AND status = 'out')
		FROM orders WHERE id = $1`, o.ID, riderID).Scan(&orderType, &tender, &held); err != nil {
		return false, err
	}
	if held {
		return false, nil
	}
	now := int64(0)
	if orderType != TypePlatform {
		var err error
		if now, err = cashDoorDue(ctx, tx, o.ID); err != nil {
			return false, err
		}
	}
	if typed != nil && (due == nil || *due != now) {
		var expected int64
		if due != nil {
			expected = *due
		}
		return false, errAmountChanged(expected, now)
	}
	if now == 0 {
		// change typed for an order with nothing to take is a mistake of
		// the desk's. The change shown as given to the first rider is not:
		// the order was paid since (the customer's balance), the first
		// rider's change is back in the drawer and the next gets none. It
		// was refused too, and with it every order given in the same tap
		// (review 21f1e0c B34+B35-6).
		if typed != nil && *typed > 0 && !shown {
			return false, ErrValidation("an order with nothing to take at the door gets no change")
		}
		return false, nil
	}
	big, err := branchBigNotes(ctx, tx, o.BranchID)
	if err != nil {
		return false, err
	}
	amount, guess := pricing.ChangeFor(now, tender, big)
	// change that goes into the customer's balance is not carried: only
	// the part the rider gives back in cash (LQ15)
	if back, ok, err := changeToCarry(ctx, tx, o.ID, o.BranchID, now, tender); err != nil {
		return false, err
	} else if ok {
		amount, guess = back, false
	}
	if typed != nil {
		if max := changeCap(tender, big); *typed > max {
			return false, errChangeOver(max)
		}
		amount, guess = *typed, false
	}
	if amount == 0 {
		return false, nil
	}
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO rider_floats (branch_id, rider_id, order_id, currency, amount, given_by)
		SELECT branch_id, $2, id, currency, $3, NULLIF($4, 0) FROM orders WHERE id = $1 RETURNING id`,
		o.ID, riderID, amount, actor.ID).Scan(&id); err != nil {
		return false, err
	}
	return true, audit(ctx, tx, o.BranchID, o.ID, actor, "cash.float_out",
		map[string]any{"rider_id": riderID, "float_id": id, "amount": amount, "due": now, "typed": typed != nil, "guess": guess})
}

// changeBackTx writes down as back in the drawer the change of the order
// the rider holds, all of it, when the order is taken off them before they
// left with it (PS9): taken back, given to another rider, cancelled. why
// says which. Nothing when they hold none.
func changeBackTx(ctx context.Context, tx pgx.Tx, orderID, riderID int64, why string, actor Actor) error {
	var id, branchID, amount int64
	err := tx.QueryRow(ctx, `UPDATE rider_floats SET status='returned', returned=amount, returned_by=NULLIF($3, 0),
			returned_at=now()
		WHERE order_id=$1 AND rider_id=$2 AND status='out' RETURNING id, branch_id, amount`,
		orderID, riderID, actor.ID).Scan(&id, &branchID, &amount)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return audit(ctx, tx, branchID, orderID, actor, "cash.float_in",
		map[string]any{"rider_id": riderID, "float_id": id, "float": amount, "returned": amount, "short": 0, "why": why})
}

// BoardChange is the change of one order on the dispatch desk (PS8, PS10).
type BoardChange struct {
	// Change: what the rider was given for it (Given), else what they will
	// be given; Guess: worked out to a note customers usually hold, the
	// customer said nothing (the desk may type another, at most Max).
	Change int64 `json:"change"`
	Given  bool  `json:"given"`
	Guess  bool  `json:"guess"`
	Max    int64 `json:"max"`
	// Back is what the rider brings back for it: the cash to take at the
	// door, the change, and what of the customer's change is to go into
	// their balance (Store, LQ16): the rider keeps that cash too (PS10).
	Back  int64 `json:"back"`
	Store int64 `json:"store,omitempty"`
}

// boardChange is the change of the orders on the desk that have cash to
// take at the door or change given (the platform's have neither).
func boardChange(ctx context.Context, q Querier, branchID int64, orders []*Order) (map[int64]BoardChange, error) {
	big, err := branchBigNotes(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	out := map[int64]BoardChange{}
	for _, o := range orders {
		due := boardDue(o)
		c := BoardChange{Max: changeCap(o.CashTender, big)}
		d := o.Delivery
		// the customer's change that is to go into their balance: none is
		// carried for it, and the rider brings its cash back (LQ15, LQ16)
		tc := o.TenderChange
		stores := tc != nil && !tc.Done && tc.Why == "" && o.CashTender != nil && *o.CashTender > due && due > 0
		if stores {
			c.Store = tc.Store
		}
		switch {
		case d != nil && d.Change > 0 && slices.Contains([]string{"assigned", "picked_up", "arrived"}, d.Status):
			c.Change, c.Given = d.Change, true
		case d != nil && (d.Status == "picked_up" || d.Status == "arrived"):
			// on the road with none written down: they were given none,
			// and none is worked out for them to bring back (PS8, PS10;
			// review 21f1e0c B34+B35-2)
			if due == 0 {
				continue
			}
		case due > 0 && stores:
			c.Change = tc.Back
		case due > 0:
			c.Change, c.Guess = pricing.ChangeFor(due, o.CashTender, big)
		default:
			continue
		}
		c.Back = due + c.Change + c.Store
		out[o.ID] = c
	}
	return out, nil
}

// floatsBackSQL picks the change a rider is to hand in (rider_floats f):
// out, of an order they do not carry now (delivered, brought back, taken
// off them on the way, handed over to another rider on the road); the
// change of the orders they still carry stays with them, and so does that
// of an order they are on the way to take over (given at the store, JJ3 of
// docs/RIDER_SWAP_DESIGN.md).
const floatsBackSQL = `f.status = 'out' AND NOT EXISTS (SELECT 1 FROM delivery_tasks t WHERE t.order_id = f.order_id
	AND t.rider_id = f.rider_id AND t.status IN ('assigned', 'picked_up', 'arrived'))
	AND NOT EXISTS (SELECT 1 FROM rider_swaps s WHERE s.order_id = f.order_id AND s.to_rider_id = f.rider_id
		AND s.status = 'going')`

// RiderFloat is the change given to a rider for an order. Gap is what of
// it did not come back and is still in the rider's name (short, not
// settled).
type RiderFloat struct {
	ID        int64  `json:"id"`
	RiderID   int64  `json:"rider_id"`
	RiderName string `json:"rider_name"`
	// OrderID is the order it was given for; PublicNo and DaySeq (the
	// store's number of the day, #23) name it.
	OrderID    int64      `json:"order_id"`
	PublicNo   string     `json:"public_no"`
	DaySeq     *int       `json:"day_seq,omitempty"`
	Currency   string     `json:"currency"`
	Amount     int64      `json:"amount"`
	GivenBy    string     `json:"given_by"`
	GivenAt    time.Time  `json:"given_at"`
	Status     string     `json:"status"`
	Returned   int64      `json:"returned"`
	ReturnedBy string     `json:"returned_by"`
	ReturnedAt *time.Time `json:"returned_at"`
	Settle     string     `json:"settle"`
	SettleNote string     `json:"settle_note"`
	SettledAt  *time.Time `json:"settled_at"`
	Gap        int64      `json:"gap"`
	// Carried: out with an order the rider still carries, to give change
	// with; not to hand in yet (floatsBackSQL).
	Carried bool `json:"carried"`
}

func queryFloats(ctx context.Context, q Querier, where string, args ...any) ([]*RiderFloat, error) {
	rows, err := q.Query(ctx, `SELECT f.id, f.rider_id, COALESCE(r.display_name, ''), f.order_id, o.public_no,
			o.day_seq, f.currency, f.amount,
			COALESCE(g.display_name, ''), f.given_at, f.status, f.returned, COALESCE(k.display_name, ''), f.returned_at,
			f.settle, f.settle_note, f.settled_at,
			CASE WHEN f.status = 'short' AND f.settle = '' THEN f.amount - f.returned ELSE 0 END,
			f.status = 'out' AND NOT (`+floatsBackSQL+`)
		FROM rider_floats f JOIN orders o ON o.id = f.order_id
			LEFT JOIN users r ON r.id = f.rider_id LEFT JOIN users g ON g.id = f.given_by
			LEFT JOIN users k ON k.id = f.returned_by
		WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*RiderFloat, error) {
		f := &RiderFloat{}
		return f, r.Scan(&f.ID, &f.RiderID, &f.RiderName, &f.OrderID, &f.PublicNo, &f.DaySeq, &f.Currency, &f.Amount, &f.GivenBy, &f.GivenAt, &f.Status, &f.Returned,
			&f.ReturnedBy, &f.ReturnedAt, &f.Settle, &f.SettleNote, &f.SettledAt, &f.Gap, &f.Carried)
	})
}

// ListFloats is the cash page's floats: those out and the gaps not settled
// first, then the last ones closed.
func (a *App) ListFloats(ctx context.Context, branchID int64) ([]*RiderFloat, error) {
	return queryFloats(ctx, a.DB, `f.branch_id = $1
		ORDER BY (f.status = 'out' OR (f.status = 'short' AND f.settle = '')) DESC, COALESCE(f.settled_at, f.returned_at, f.given_at) DESC
		LIMIT 100`, branchID)
}

// FloatBranch is the store a float was given at.
func (a *App) FloatBranch(ctx context.Context, id int64) (int64, error) {
	var b int64
	err := a.DB.QueryRow(ctx, `SELECT branch_id FROM rider_floats WHERE id=$1`, id).Scan(&b)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return b, err
}

// FloatBack is change taken back: what was to come back, what did, and
// the gap now in the rider's name.
type FloatBack struct {
	Float    int64 `json:"float"`
	Returned int64 `json:"returned"`
	Short    int64 `json:"short"`
	Count    int   `json:"count"`
}

// ReturnFloat writes down what of the change the rider is to hand in came
// back (LQ9): into the drawer from this moment. All of it closes it; less
// leaves the gap in the rider's name (the change given first is made up
// first). More than was to come back is not change: the takings are handed
// in order by order. The change of the orders they still carry stays with
// them (floatsBackSQL).
func (a *App) ReturnFloat(ctx context.Context, branchID, riderID int64, idemKey string, returned int64, actor Actor) (*FloatBack, error) {
	return a.ReturnFloatSeen(ctx, branchID, riderID, idemKey, returned, nil, actor)
}

// ReturnFloatSeen is ReturnFloat held to what the cash page showed: seen is
// the change the page said the rider was to hand in. The page asks "short by
// X, in the rider's name?" against its own list, and the server shares
// returned over what is to come back at this moment (LQ9); a delivery
// finished in between made the two differ, and the page's own amount, typed
// as shown, left the new order's change short in the rider's name with
// nobody asked (review 21f1e0c F03-7). Another amount now is FLOAT_CHANGED
// and nothing is written: the page reads again and asks.
func (a *App) ReturnFloatSeen(ctx context.Context, branchID, riderID int64, idemKey string, returned int64, seen *int64, actor Actor) (*FloatBack, error) {
	if returned < 0 {
		return nil, ErrValidation("returned must not be negative")
	}
	out := &FloatBack{}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("float-back:%d:%d", branchID, riderID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(returned), out); err != nil || replayed {
			return err
		}
		b, err := returnFloatTx(ctx, tx, branchID, riderID, returned, actor)
		if err != nil {
			return err
		}
		if b.Count == 0 {
			return Err(http.StatusConflict, "NOTHING_HELD", "the rider holds no change to hand in")
		}
		if seen != nil && *seen != b.Float {
			return ErrD(http.StatusConflict, "FLOAT_CHANGED", "the change to hand in is not what the page showed, look again",
				map[string]any{"float": b.Float, "seen": *seen})
		}
		*out = *b
		if err := notify(ctx, tx, Event{BranchID: branchID, RiderIDs: []int64{riderID}}); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// returnFloatTx takes back the change the rider is to hand in with
// returned: nothing when there is none (Count 0).
func returnFloatTx(ctx context.Context, tx pgx.Tx, branchID, riderID, returned int64, actor Actor) (*FloatBack, error) {
	rows, err := tx.Query(ctx, `SELECT f.id, f.amount FROM rider_floats f WHERE f.branch_id=$1 AND f.rider_id=$2 AND `+
		floatsBackSQL+` ORDER BY f.id FOR UPDATE OF f`, branchID, riderID)
	if err != nil {
		return nil, err
	}
	type out struct{ id, amount int64 }
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (out, error) {
		var o out
		return o, r.Scan(&o.id, &o.amount)
	})
	if err != nil || len(list) == 0 {
		return &FloatBack{}, err
	}
	b := &FloatBack{Returned: returned, Count: len(list)}
	for _, f := range list {
		b.Float += f.amount
	}
	if returned > b.Float {
		return nil, ErrD(http.StatusConflict, "FLOAT_OVER", "more came back than the change: hand the takings in on the cash page",
			map[string]any{"float": b.Float, "returned": returned})
	}
	left := returned
	for _, f := range list {
		took := min(left, f.amount)
		left -= took
		status := "returned"
		if took < f.amount {
			status = "short"
		}
		if _, err := tx.Exec(ctx, `UPDATE rider_floats SET status=$2, returned=$3, returned_by=NULLIF($4, 0), returned_at=now()
			WHERE id=$1`, f.id, status, took, actor.ID); err != nil {
			return nil, err
		}
	}
	b.Short = b.Float - returned
	return b, audit(ctx, tx, branchID, 0, actor, "cash.float_in",
		map[string]any{"rider_id": riderID, "float": b.Float, "returned": returned, "short": b.Short})
}

// SettleFloat closes the gap of a float that came back short (Q16): handed
// in after all (paid: into the drawer from this moment) or let go (waived,
// with why: no cash moves, the drawer counted it short already).
func (a *App) SettleFloat(ctx context.Context, id int64, action, note string, actor Actor) (*RiderFloat, error) {
	if action != "paid" && action != "waived" {
		return nil, ErrValidation("action is paid or waived")
	}
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 200 {
		return nil, ErrValidation("note is too long")
	}
	if action == "waived" && note == "" {
		return nil, ErrValidation("say why the rest is let go")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var branchID, riderID, gap int64
		var status, settle string
		err := tx.QueryRow(ctx, `SELECT branch_id, rider_id, status, settle, amount - returned FROM rider_floats WHERE id=$1 FOR UPDATE`,
			id).Scan(&branchID, &riderID, &status, &settle, &gap)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if status != "short" || settle != "" {
			return ErrInvalidState("this float is not short")
		}
		if _, err := tx.Exec(ctx, `UPDATE rider_floats SET settle=$2, settle_note=$3, settled_by=NULLIF($4, 0), settled_at=now()
			WHERE id=$1`, id, action, note, actor.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, actor, "cash.float_settled",
			map[string]any{"float_id": id, "rider_id": riderID, "action": action, "gap": gap, "note": note}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID, RiderIDs: []int64{riderID}})
	})
	if err != nil {
		return nil, err
	}
	out, err := queryFloats(ctx, a.DB, `f.id = $1`, id)
	if err != nil {
		return nil, err
	}
	return out[0], nil
}

// ReconFloat is a rider's float still out and gaps not settled, now.
type ReconFloat struct {
	RiderID int64  `json:"rider_id"`
	Name    string `json:"name"`
	Out     int64  `json:"out"`
	Gap     int64  `json:"gap"`
}

// floatRecon fills the period's floats (the whole store only, LQ8): given
// out of the drawer on the moment given, back into it on the moment they
// came back and gaps handed in after all on the moment they were; what is
// out now and the gaps not settled, of any day, by rider.
func floatRecon(ctx context.Context, q Querier, branchID int64, w reconWin, c *ReconCash) ([]ReconFloat, error) {
	if err := q.QueryRow(ctx, `SELECT
			COALESCE((SELECT sum(f.amount) FROM rider_floats f WHERE f.branch_id = b.id AND `+w.in("f.given_at")+`), 0),
			COALESCE((SELECT sum(f.returned) FROM rider_floats f WHERE f.branch_id = b.id AND f.returned_at IS NOT NULL
				AND `+w.in("f.returned_at")+`), 0)
			+ COALESCE((SELECT sum(f.amount - f.returned) FROM rider_floats f WHERE f.branch_id = b.id AND f.settle = 'paid'
				AND `+w.in("f.settled_at")+`), 0)
		FROM branches b WHERE b.id = $1`, branchID, w.from, w.to).Scan(&c.FloatOut, &c.FloatIn); err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT f.rider_id, COALESCE(max(u.display_name), ''),
			COALESCE(sum(f.amount) FILTER (WHERE f.status = 'out'), 0)::bigint,
			COALESCE(sum(f.amount - f.returned) FILTER (WHERE f.status = 'short' AND f.settle = ''), 0)::bigint
		FROM rider_floats f LEFT JOIN users u ON u.id = f.rider_id
		WHERE f.branch_id = $1 AND (f.status = 'out' OR (f.status = 'short' AND f.settle = ''))
		GROUP BY f.rider_id ORDER BY f.rider_id`, branchID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ReconFloat, error) {
		var f ReconFloat
		return f, r.Scan(&f.RiderID, &f.Name, &f.Out, &f.Gap)
	})
	if err != nil {
		return nil, err
	}
	for _, f := range list {
		c.FloatOwed += f.Out + f.Gap
	}
	return list, nil
}

// MyCash is the store's cash a rider holds at one store (LQ10): what they
// took at doors and have not handed in, the change float out, the two
// together, and the gap of a float that came back short (not in their
// hands). The rider's app shows it as 我的零钱 · 手里现金.
type MyCash struct {
	BranchID int64  `json:"branch_id"`
	Branch   string `json:"branch"`
	Currency string `json:"currency"`
	Taken    int64  `json:"taken"`
	Pending  int    `json:"pending"`
	Float    int64  `json:"float"`
	Held     int64  `json:"held"`
	Short    int64  `json:"short"`
}

// RiderMyCash is the store's cash the rider holds, store by store: only
// the stores where they hold some or owe a float's gap.
func (a *App) RiderMyCash(ctx context.Context, riderID int64) ([]MyCash, error) {
	rows, err := a.DB.Query(ctx, `SELECT b.id, b.name, b.currency, x.taken, x.pending, x.float, x.short FROM (
			SELECT branch_id, sum(taken)::bigint AS taken, sum(pending)::int AS pending, sum(float)::bigint AS float,
				sum(short)::bigint AS short FROM (
				SELECT branch_id, amount_collected + change_in AS taken, 1 AS pending, 0 AS float, 0 AS short FROM cash_collections
					WHERE rider_id = $1 AND reconcile_status = 'pending'
				UNION ALL
				SELECT branch_id, 0, 0, amount, 0 FROM rider_floats WHERE rider_id = $1 AND status = 'out'
				UNION ALL
				SELECT branch_id, 0, 0, 0, amount - returned FROM rider_floats WHERE rider_id = $1 AND status = 'short' AND settle = ''
			) y GROUP BY branch_id) x JOIN branches b ON b.id = x.branch_id
		ORDER BY b.id`, riderID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (MyCash, error) {
		var c MyCash
		err := r.Scan(&c.BranchID, &c.Branch, &c.Currency, &c.Taken, &c.Pending, &c.Float, &c.Short)
		c.Held = c.Taken + c.Float
		return c, err
	})
}
