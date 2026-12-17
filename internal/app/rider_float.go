package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The riders' change float (docs/CASH_CHANGE_DESIGN.md §5.4, §14.5; rules
// LQ8–LQ10 in docs/PRICING_CHECK.md §2.2k): the drawer's cash lent to a
// rider to give change with. It leaves the drawer the moment it is given and
// comes back the moment it is handed in (LQ8, like the staff's cash, P7);
// it is not takings and no order, bill or statement reads it. What a rider
// holds is the float out plus the cash taken at the door not handed in yet
// (LQ10), worked out here and shown as it is. A float that comes back short
// keeps its gap in the rider's name until it is handed in after all or the
// owner lets it go (Q16): the system only keeps the record.

// floatMax bounds one float (a typing slip of a few zeros).
const floatMax = 100_000_000_00

// FloatPiece is one line of how a float is made up: so many notes or coins
// of a value, in cents. A hint for whoever counts it; only the amount counts.
type FloatPiece struct {
	V int64 `json:"v"`
	N int   `json:"n"`
}

// FloatSettings is the store's float: what a rider is given unless the desk
// types another amount (the store's own, else the country's suggestion once
// the platform checked the cash table; 0 gives none), how to make it up and
// when it comes back: at the end of the shift (shift) or after every trip
// (trip, Q14).
type FloatSettings struct {
	Default int64        `json:"default"`
	Own     *int64       `json:"own"`
	Suggest int64        `json:"suggest"`
	Mix     []FloatPiece `json:"mix"`
	Return  string       `json:"return"`
}

// FloatSettingsInput sets the three; Default nil goes back to the country's
// suggestion.
type FloatSettingsInput struct {
	Default *int64       `json:"default"`
	Mix     []FloatPiece `json:"mix"`
	Return  string       `json:"return"`
}

func floatSettings(ctx context.Context, q Querier, branchID int64) (*FloatSettings, error) {
	out := &FloatSettings{}
	var mix []byte
	var country, currency string
	var suggest *int64
	err := q.QueryRow(ctx, `SELECT b.rider_float_default, b.rider_float_mix, b.rider_float_return, upper(b.country_code), b.currency,
			r.float_suggest
		FROM branches b LEFT JOIN cash_rules r ON r.country = upper(b.country_code) AND r.verified_at IS NOT NULL
		WHERE b.id = $1`, branchID).Scan(&out.Own, &mix, &out.Return, &country, &currency, &suggest)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(mix, &out.Mix); err != nil {
		return nil, err
	}
	if suggest != nil && CurrencyOf(country) == currency {
		out.Suggest = *suggest
	}
	out.Default = out.Suggest
	if out.Own != nil {
		out.Default = *out.Own
	}
	return out, nil
}

// FloatSettingsOf reads the store's float settings.
func (a *App) FloatSettingsOf(ctx context.Context, branchID int64) (*FloatSettings, error) {
	return floatSettings(ctx, a.DB, branchID)
}

// SetFloatSettings sets the store's float (the owner's, on the dispatch desk).
func (a *App) SetFloatSettings(ctx context.Context, branchID int64, in FloatSettingsInput, actor Actor) (*FloatSettings, error) {
	if err := checkFloatSettings(&in); err != nil {
		return nil, err
	}
	if err := a.inTx(ctx, func(tx pgx.Tx) error { return setFloatTx(ctx, tx, branchID, in, actor) }); err != nil {
		return nil, err
	}
	return floatSettings(ctx, a.DB, branchID)
}

// checkFloatSettings checks the store's float settings before anything is
// written (an empty mix is none).
func checkFloatSettings(in *FloatSettingsInput) error {
	if in.Default != nil && (*in.Default < 0 || *in.Default > floatMax) {
		return ErrValidation("the float is 0 to " + fmt.Sprint(floatMax/100))
	}
	if in.Return != "shift" && in.Return != "trip" {
		return ErrValidation("the float comes back at the end of the shift or after every trip")
	}
	if len(in.Mix) > 20 {
		return ErrValidation("at most 20 lines of notes and coins")
	}
	if in.Mix == nil {
		in.Mix = []FloatPiece{}
	}
	for _, p := range in.Mix {
		if p.V <= 0 || p.V > floatMax || p.N < 1 || p.N > 1000 {
			return ErrValidation("a line is a note or coin and 1 to 1000 of it")
		}
	}
	return nil
}

// setFloatTx writes float settings checked already.
func setFloatTx(ctx context.Context, tx pgx.Tx, branchID int64, in FloatSettingsInput, actor Actor) error {
	mix, _ := json.Marshal(in.Mix)
	tag, err := tx.Exec(ctx, `UPDATE branches SET rider_float_default=$2, rider_float_mix=$3, rider_float_return=$4 WHERE id=$1`,
		branchID, in.Default, mix, in.Return)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return audit(ctx, tx, branchID, 0, actor, "dispatch.float_settings",
		map[string]any{"default": in.Default, "mix": in.Mix, "return": in.Return})
}

// RiderFloat is one float given to a rider. Gap is what of it did not come
// back and is still in the rider's name (a short float not settled).
type RiderFloat struct {
	ID         int64      `json:"id"`
	RiderID    int64      `json:"rider_id"`
	RiderName  string     `json:"rider_name"`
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
}

func queryFloats(ctx context.Context, q Querier, where string, args ...any) ([]*RiderFloat, error) {
	rows, err := q.Query(ctx, `SELECT f.id, f.rider_id, COALESCE(r.display_name, ''), f.currency, f.amount,
			COALESCE(g.display_name, ''), f.given_at, f.status, f.returned, COALESCE(k.display_name, ''), f.returned_at,
			f.settle, f.settle_note, f.settled_at,
			CASE WHEN f.status = 'short' AND f.settle = '' THEN f.amount - f.returned ELSE 0 END
		FROM rider_floats f LEFT JOIN users r ON r.id = f.rider_id LEFT JOIN users g ON g.id = f.given_by
			LEFT JOIN users k ON k.id = f.returned_by
		WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*RiderFloat, error) {
		f := &RiderFloat{}
		return f, r.Scan(&f.ID, &f.RiderID, &f.RiderName, &f.Currency, &f.Amount, &f.GivenBy, &f.GivenAt, &f.Status, &f.Returned,
			&f.ReturnedBy, &f.ReturnedAt, &f.Settle, &f.SettleNote, &f.SettledAt, &f.Gap)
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

func riderOfBranch(ctx context.Context, q Querier, branchID, riderID int64) error {
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_posts p JOIN users u ON u.id = p.user_id
		WHERE p.user_id=$1 AND p.branch_id=$2 AND p.kind='rider' AND u.active)`, riderID, branchID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrValidation("rider not found in this branch")
	}
	return nil
}

// GiveFloat gives a rider a float from the drawer (LQ8): out of it from
// this moment. A rider may be given more while one is out (it adds up).
func (a *App) GiveFloat(ctx context.Context, branchID, riderID int64, idemKey string, amount int64, actor Actor) (*RiderCash, error) {
	if amount <= 0 || amount > floatMax {
		return nil, ErrValidation("the float is more than 0 and at most " + fmt.Sprint(floatMax/100))
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		return idemOnce(ctx, tx, fmt.Sprintf("rider-float:%d:%d", branchID, riderID), idemKey, amount, func() error {
			if err := riderOfBranch(ctx, tx, branchID, riderID); err != nil {
				return err
			}
			var id int64
			if err := tx.QueryRow(ctx, `INSERT INTO rider_floats (branch_id, rider_id, currency, amount, given_by)
				SELECT id, $2, currency, $3, NULLIF($4, 0) FROM branches WHERE id = $1 RETURNING id`,
				branchID, riderID, amount, actor.ID).Scan(&id); err != nil {
				return err
			}
			if err := audit(ctx, tx, branchID, 0, actor, "cash.float_out",
				map[string]any{"rider_id": riderID, "float_id": id, "amount": amount}); err != nil {
				return err
			}
			return notify(ctx, tx, Event{BranchID: branchID, RiderIDs: []int64{riderID}})
		})
	})
	if err != nil {
		return nil, err
	}
	return a.RiderCashHeld(ctx, branchID, riderID)
}

// FloatBack is a float taken back: what was out, what came back, and the
// gap now in the rider's name.
type FloatBack struct {
	Float    int64 `json:"float"`
	Returned int64 `json:"returned"`
	Short    int64 `json:"short"`
	Count    int   `json:"count"`
}

// ReturnFloat writes down what of the rider's float came back (LQ9): into
// the drawer from this moment. All of it closes the floats; less leaves the
// gap in the rider's name (the oldest float is made up first). More than
// was out is not a float: the takings are handed in order by order.
func (a *App) ReturnFloat(ctx context.Context, branchID, riderID int64, idemKey string, returned int64, actor Actor) (*FloatBack, error) {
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
			return Err(http.StatusConflict, "NOTHING_HELD", "the rider holds no change float")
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

// returnFloatTx takes back the rider's floats out with returned: nothing
// when none is out (Count 0).
func returnFloatTx(ctx context.Context, tx pgx.Tx, branchID, riderID, returned int64, actor Actor) (*FloatBack, error) {
	rows, err := tx.Query(ctx, `SELECT id, amount FROM rider_floats WHERE branch_id=$1 AND rider_id=$2 AND status='out'
		ORDER BY id FOR UPDATE`, branchID, riderID)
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
		return nil, ErrD(http.StatusConflict, "FLOAT_OVER", "more came back than the float: hand the takings in on the cash page",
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
				SELECT branch_id, amount_collected AS taken, 1 AS pending, 0 AS float, 0 AS short FROM cash_collections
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
