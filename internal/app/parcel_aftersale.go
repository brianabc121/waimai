package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// After the warehouse (快递集运第三批, docs/PARCEL_DESIGN.md §4.9, §9, §18):
// a problem parcel waits for its customer to say what becomes of it (sent
// on, sent back to its seller, let go); a parcel goes back to its seller as
// a small shipment of its own (kind return: one fee line, paid before it
// goes); and a clock reminds customers of what waits on them and lets go of
// what nobody decided on in time or what stayed longer than the store
// keeps parcels.

const (
	shipShip   = "ship"
	shipReturn = "return"
	// problemDays a customer has to decide on a problem parcel; on day
	// problemRemindDays they are reminded (§4.9). Then the store's default.
	problemDays       = 7
	problemRemindDays = 5
)

var errReturnOnly = Err(http.StatusConflict, "RETURN_SHIPMENT", "a parcel going back to its seller has no line, no boxes and no steps")

// ReturnTo is where a parcel goes back to: its seller.
type ReturnTo struct {
	Name    string `json:"name"`
	Phone   string `json:"phone"`
	Address string `json:"address"`
}

func (r *ReturnTo) clean() error {
	r.Name, r.Phone, r.Address = strings.TrimSpace(r.Name), strings.TrimSpace(r.Phone), strings.TrimSpace(r.Address)
	if r.Name == "" || r.Phone == "" || r.Address == "" {
		return ErrValidation("write who the parcel goes back to, their phone and address")
	}
	if len([]rune(r.Name)) > 80 || len([]rune(r.Address)) > 300 {
		return ErrValidation("text too long")
	}
	// the seller is in China, where the parcel was bought: a number without its code is Chinese
	p, err := phoneOf(r.Phone, "CN", forContact)
	if err != nil {
		return err
	}
	r.Phone = p
	return nil
}

// ReturnRequest is a customer sending a parcel back to its seller.
type ReturnRequest struct {
	ParcelID int64    `json:"parcel_id"`
	To       ReturnTo `json:"to"`
	Note     string   `json:"note"`
	Lang     string   `json:"lang"`
	// OwnSite: asked for on the store's own page, set by the server (the
	// platform's fee goes by it, FW1).
	OwnSite bool `json:"-"`
}

// ---- the customer decides ----

// DecideProblem is the customer saying what becomes of a problem parcel:
// ship (it is stored again and can be packed; not a banned one) or dispose
// (the warehouse lets it go). Sending it back is RequestReturn.
func (a *App) DecideProblem(ctx context.Context, slug, try, phone string, parcelID int64, decision string) (*ParcelView, error) {
	if decision != "ship" && decision != "dispose" {
		return nil, ErrValidation("ship or dispose")
	}
	var out *ParcelView
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, br, err := a.parcelStore(ctx, tx, slug, try)
		if err != nil {
			return err
		}
		m, err := parcelMember(ctx, tx, b, br, phone)
		if err != nil {
			return err
		}
		if m == nil {
			return Err(http.StatusConflict, "NOT_JOINED", "join the store first")
		}
		var problem string
		err = tx.QueryRow(ctx, `SELECT problem FROM parcels WHERE id=$1 AND branch_id=$2 AND member_id=$3 AND status='problem'
			FOR UPDATE`, parcelID, b.ID, m.ID).Scan(&problem)
		if isNoRows(err) {
			return ErrInvalidState("this parcel is not waiting for you to decide")
		} else if err != nil {
			return err
		}
		actor := Actor{Type: "customer"}
		if err := decideProblem(ctx, tx, b.ID, parcelID, problem, decision, "customer", actor); err != nil {
			return err
		}
		if err := audit(ctx, tx, b.ID, 0, actor, "parcel.decided", map[string]any{"parcel": parcelID, "decision": decision,
			"problem": problem}); err != nil {
			return err
		}
		list, err := queryParcels(ctx, tx, b.ID, `p.id=$1`, parcelID)
		if err != nil {
			return err
		}
		out = list[0].forCustomer()
		return notify(ctx, tx, Event{BranchID: b.ID})
	})
	return out, err
}

// decideProblem carries out what was decided on a problem parcel: ship (it
// is stored again; the problem stays in its steps) or dispose. by is who
// decided: the customer, or auto (the store's default when nobody did).
func decideProblem(ctx context.Context, tx pgx.Tx, branchID, parcelID int64, problem, decision, by string, actor Actor) error {
	switch decision {
	case "ship":
		if problem == "banned" {
			return Err(http.StatusUnprocessableEntity, "BANNED_PARCEL", "a banned parcel cannot be sent: send it back or let it go")
		}
		if _, err := tx.Exec(ctx, `UPDATE parcels SET status='stored', problem='', problem_note='', problem_at=NULL,
			problem_reminded=false, updated_at=now() WHERE id=$1`, parcelID); err != nil {
			return err
		}
		return parcelEvent(ctx, tx, branchID, "parcel", parcelID, "decided", by+":ship:"+problem, actor)
	case "dispose":
		if _, err := tx.Exec(ctx, `UPDATE parcels SET status='disposed', problem_at=NULL, ended_at=now(), ended_by=$2,
			updated_at=now() WHERE id=$1`, parcelID, by); err != nil {
			return err
		}
		return parcelEvent(ctx, tx, branchID, "parcel", parcelID, "disposed", by, actor)
	}
	return ErrValidation("ship or dispose")
}

// ---- sending a parcel back to its seller ----

// RequestReturn is the customer sending a stored (or problem) parcel back
// to its seller (§4.9): a shipment of its own (kind return) with the
// store's fee for it and the storage past the free days (JY6, JY7), no
// promotion and no coupon, paid before it goes. A retry with the same key
// answers the same shipment.
func (a *App) RequestReturn(ctx context.Context, slug, try, phone, idemKey string, in ReturnRequest) (*ParcelPlaced, error) {
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	if err := in.To.clean(); err != nil {
		return nil, err
	}
	if in.Note = strings.TrimSpace(in.Note); len([]rune(in.Note)) > 200 {
		return nil, ErrValidation("note too long")
	}
	var out *ParcelPlaced
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, br, err := a.parcelStore(ctx, tx, slug, try)
		if err != nil {
			return err
		}
		scope := fmt.Sprintf("parcel_return:%d:%s", b.ID, phone)
		var rec parcelPlacedRecord
		if done, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), &rec); err != nil {
			return err
		} else if done {
			out, err = a.placedOut(ctx, tx, rec.OrderID)
			return err
		}
		m, err := parcelMember(ctx, tx, b, br, phone)
		if err != nil {
			return err
		}
		if m == nil {
			return Err(http.StatusConflict, "NOT_JOINED", "join the store first")
		}
		id, err := a.requestReturn(ctx, tx, b, br, m, phone, in, Actor{Type: "customer"})
		if err != nil {
			return err
		}
		if err := idemSave(ctx, tx, scope, idemKey, parcelPlacedRecord{OrderID: id}); err != nil {
			return err
		}
		out, err = a.placedOut(ctx, tx, id)
		return err
	})
	return out, err
}

func (a *App) requestReturn(ctx context.Context, tx pgx.Tx, b *Branch, br *Brand, m *Member, phone string, in ReturnRequest,
	actor Actor) (int64, error) {
	// no new order while the merchant can only look for its fees (FW13);
	// the customer is not told why
	if b.FeeLocked {
		return 0, errStoreClosed
	}
	set, err := parcelSettings(ctx, tx, b.ID)
	if err != nil {
		return 0, err
	}
	var wh *int64
	var value int64
	var problem string
	err = tx.QueryRow(ctx, `SELECT warehouse_id, value_cny, problem FROM parcels
		WHERE id=$1 AND branch_id=$2 AND member_id=$3 AND status IN ('stored', 'problem') FOR UPDATE`, in.ParcelID, b.ID, m.ID).
		Scan(&wh, &value, &problem)
	if isNoRows(err) {
		return 0, Err(http.StatusConflict, "PARCEL_NOT_STORED", "a parcel is not at the warehouse, or is packed already")
	} else if err != nil {
		return 0, err
	}
	tz := "Asia/Shanghai"
	if wh != nil {
		w, err := warehouseOf(ctx, tx, b.ID, *wh)
		if err != nil {
			return 0, err
		}
		tz = w.Timezone
	}
	seq, err := counter(ctx, tx, b.ID, "parcel", "2000-01-01")
	if err != nil {
		return 0, err
	}
	publicNo := fmt.Sprintf("P-%d", seq)
	nonce := randomBytes(16)
	tax := b.taxConfig()
	var orderID int64
	if err := tx.QueryRow(ctx, `INSERT INTO orders (merchant_id, branch_id, public_no, access_token_hash, token_nonce,
		channel, service_type, kind, customer_name, customer_phone, note, currency, subtotal, packaging_fee, delivery_fee,
		service_charge, tax_amount, tax_inclusive, tax_rate_bp, total, payment_method, acceptance_status, accepted_at,
		accept_deadline, service_charge_bp, brand_id, customer_lang, member_id, order_source, placed_by, staff_note)
		VALUES ($1,$2,$3,$4,$5,'web','pickup','parcel',$6,$7,$8,$9,0,0,0,0,0,$10,$11,0,'pay_at_pickup','accepted',now(),now(),0,
			$12,$13,$14,'',NULL,'') RETURNING id`,
		b.MerchantID, b.ID, publicNo, hashToken(a.orderToken(nonce)), nonce, m.Name, phone, in.Note, b.Currency,
		tax.TaxInclusive, tax.TaxRateBP, br.ID, langOrEmpty(in.Lang), m.ID).Scan(&orderID); err != nil {
		return 0, wrap("insert return order", err)
	}
	if err := stampOrder(ctx, tx, orderID, orderNo{Type: TypeWeb, BizDate: time.Now().In(b.location()).Format("2006-01-02")}, ""); err != nil {
		return 0, err
	}
	// asked for in the mall or on the store's page (FW1)
	if err := snapOrderFee(ctx, tx, orderID, feeSource(in.OwnSite)); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE orders o SET customer_id = c.id FROM customers c WHERE o.id=$1 AND c.phone=$2`, orderID, phone); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO order_batches (order_id, seq, source) VALUES ($1, 1, 'web')`, orderID); err != nil {
		return 0, err
	}
	back, _ := json.Marshal(in.To)
	today := warehouseDay(tz, time.Now())
	if _, err := tx.Exec(ctx, `INSERT INTO parcel_shipments (order_id, branch_id, member_id, kind, line_id, extras, declared_cny, note,
		storage_to, return_to, status, quoted_at, quote_until)
		VALUES ($1,$2,$3,'return',NULL,'[]',$4,$5,$6,$7,'quoted',now(),now() + make_interval(days => $8))`,
		orderID, b.ID, m.ID, value, in.Note, today, back, set.QuoteDays); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE parcels SET status='returning', shipment_id=$2, problem_at=NULL, updated_at=now() WHERE id=$1`,
		in.ParcelID, orderID); err != nil {
		return 0, err
	}
	// the fee for sending it back (JY6) and its storage to today (JY7)
	lines := []feeLine{}
	if set.ReturnFee > 0 {
		lines = append(lines, feeLine{Kind: "return", Name: "退回卖家", NameEn: "Return to seller", Unit: set.ReturnFee, Qty: 1,
			Calc: map[string]any{"fee": set.ReturnFee, "parcels": 1}})
	}
	parcels, err := shipmentParcels(ctx, tx, orderID)
	if err != nil {
		return 0, err
	}
	if l := storageLine(set, tz, parcels, today); l != nil {
		lines = append(lines, *l)
	}
	if err := moneyEvent(ctx, tx, "parcel_return", 0, actor); err != nil {
		return 0, err
	}
	if err := writeFeeLines(ctx, tx, b.ID, orderID, []string{"return", "storage"}, lines); err != nil {
		return 0, err
	}
	totals, err := repriceParcel(ctx, tx, b, orderID, promoPolicy{at: time.Now()}, true)
	if err != nil {
		return 0, err
	}
	if err := parcelEvent(ctx, tx, b.ID, "order", orderID, "requested", "return", actor); err != nil {
		return 0, err
	}
	if err := parcelEvent(ctx, tx, b.ID, "parcel", in.ParcelID, "decided", "customer:return:"+problem, actor); err != nil {
		return 0, err
	}
	// nothing to pay: it waits to go at once
	if totals.Total == 0 {
		if _, err := tx.Exec(ctx, `UPDATE parcel_shipments SET committed_at=now() WHERE order_id=$1`, orderID); err != nil {
			return 0, err
		}
		if err := paidFromBalance(ctx, tx, &shipRow{OrderID: orderID, BranchID: b.ID}, actor); err != nil {
			return 0, err
		}
	}
	if err := audit(ctx, tx, b.ID, orderID, actor, "parcel.return_requested", map[string]any{"parcel": in.ParcelID,
		"to": in.To, "total": totals.Total}); err != nil {
		return 0, err
	}
	return orderID, notify(ctx, tx, Event{BranchID: b.ID, OrderID: orderID})
}

// ReturnSent is how the store sent a parcel back: the courier and its number.
type ReturnSent struct {
	Courier  string `json:"courier"`
	Tracking string `json:"tracking"`
}

// MarkReturned is the store having sent a paid parcel back to its seller:
// the shipment and its parcel end, the customer is told.
func (a *App) MarkReturned(ctx context.Context, branchID, orderID int64, in ReturnSent, actor Actor) (*Order, error) {
	in.Courier, in.Tracking = strings.TrimSpace(in.Courier), strings.TrimSpace(in.Tracking)
	if in.Courier == "" || in.Tracking == "" || len([]rune(in.Courier)) > 30 || len(in.Tracking) > 40 {
		return nil, ErrValidation("enter the courier and its tracking number")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		o, s, err := lockShipment(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if s.BranchID != branchID {
			return ErrNotFound
		}
		if s.Kind != shipReturn || o.Acceptance != "accepted" || s.Status != "ready" || o.Payment != "paid" {
			return ErrInvalidState("only a paid parcel waiting to go back to its seller")
		}
		if _, err := tx.Exec(ctx, `UPDATE parcel_shipments SET status='returned', return_courier=$2, return_tracking=$3
			WHERE order_id=$1`, orderID, in.Courier, in.Tracking); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `UPDATE parcels SET status='returned', ended_at=now(), ended_by='customer', updated_at=now()
			WHERE shipment_id=$1 RETURNING id`, orderID)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := parcelEvent(ctx, tx, branchID, "parcel", id, "returned", in.Courier+" "+in.Tracking, actor); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET fulfillment_status='picked_up', handed_off_at=now(), completed_at=now(),
			version=version+1, updated_at=now() WHERE id=$1`, orderID); err != nil {
			return err
		}
		if err := parcelEvent(ctx, tx, branchID, "order", orderID, "returned", in.Courier+" "+in.Tracking, actor); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, orderID, actor, "parcel.returned", in); err != nil {
			return err
		}
		if err := a.notifyCustomer(ctx, tx, orderID, "parcel_returned"); err != nil {
			return err
		}
		// completed: the platform's coupon goes into the merchant's balance
		// (W70) and the platform's fee is booked (FW6), last
		if err := booksOnCompletion(ctx, tx, orderID); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID})
	})
}

// ---- the clock ----

// ParcelClock is the parcels' periodic work (§4.9, §9): unpaid returns
// whose quote ran out are cancelled (the parcel is what it was before);
// customers are reminded of a problem parcel on day problemRemindDays and
// of a parcel 7 and 2 days before the store stops keeping it; a problem
// nobody decided on in problemDays gets the store's default (a banned
// parcel is always let go); a parcel kept longer than the store keeps
// parcels is let go (one nobody owns too, unless someone asked for it).
// Each parcel is its own transaction, so one stuck row stops nothing else.
func (a *App) ParcelClock(ctx context.Context) error {
	// returns not paid in time
	rows, err := a.DB.Query(ctx, `SELECT s.order_id FROM parcel_shipments s JOIN orders o ON o.id = s.order_id
		WHERE s.kind='return' AND s.status='quoted' AND s.committed_at IS NULL AND s.quote_until < now()
			AND o.acceptance_status='accepted' ORDER BY s.order_id LIMIT 200`)
	if err != nil {
		return err
	}
	expired, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	// one that fails is said and the others go on: a row stuck every run
	// does not stop every row after it (review 5b80f72 B15a-5)
	var errs []error
	for _, id := range expired {
		var e *Error
		if _, err := a.CancelShipment(ctx, id, "quote_expired", Actor{Type: "system"}); err != nil && !errors.As(err, &e) {
			errs = append(errs, fmt.Errorf("return %d: %w", id, err))
		}
	}
	type due struct {
		ID, BranchID int64
		Member       *int64
		Tracking     string
		Problem      string
		Default      string
		Days         int
		Stored       *time.Time
		Reminded     int
	}
	const cols = `SELECT p.id, p.branch_id, p.member_id, p.tracking, p.problem,
		COALESCE(b.parcel_settings->>'problem_default', 'dispose'), COALESCE((b.parcel_settings->>'max_days')::int, 90),
		p.stored_at, p.expiry_reminded
		FROM parcels p JOIN branches b ON b.id = p.branch_id WHERE `
	scan := func(r pgx.Row) (due, error) {
		var d due
		return d, r.Scan(&d.ID, &d.BranchID, &d.Member, &d.Tracking, &d.Problem, &d.Default, &d.Days, &d.Stored, &d.Reminded)
	}
	const maxDays = `make_interval(days => COALESCE((b.parcel_settings->>'max_days')::int, 90))`
	system := Actor{Type: "system"}
	steps := []struct {
		where string
		do    func(tx pgx.Tx, b *Branch, d due) error
	}{
		// a problem: reminded on day problemRemindDays
		{`p.status='problem' AND p.member_id IS NOT NULL AND NOT p.problem_reminded
			AND p.problem_at < now() - make_interval(days => ` + strconv.Itoa(problemRemindDays) + `)
			AND p.problem_at >= now() - make_interval(days => ` + strconv.Itoa(problemDays) + `)`,
			func(tx pgx.Tx, b *Branch, d due) error {
				if _, err := tx.Exec(ctx, `UPDATE parcels SET problem_reminded=true WHERE id=$1`, d.ID); err != nil {
					return err
				}
				if err := parcelEvent(ctx, tx, b.ID, "parcel", d.ID, "reminded", "problem", system); err != nil {
					return err
				}
				return a.tellParcel(ctx, tx, b, *d.Member, "parcel_problem_remind", d.Tracking,
					"days", strconv.Itoa(problemDays-problemRemindDays))
			}},
		// a problem nobody decided on: the store's default
		{`p.status='problem' AND p.member_id IS NOT NULL
			AND p.problem_at < now() - make_interval(days => ` + strconv.Itoa(problemDays) + `)`,
			func(tx pgx.Tx, b *Branch, d due) error {
				decision, event := "dispose", "parcel_disposed"
				if d.Default == "ship" && d.Problem != "banned" {
					decision, event = "ship", "parcel_auto_stored"
				}
				if err := decideProblem(ctx, tx, b.ID, d.ID, d.Problem, decision, "auto", system); err != nil {
					return err
				}
				if err := audit(ctx, tx, b.ID, 0, system, "parcel.decided", map[string]any{"parcel": d.ID,
					"decision": decision, "problem": d.Problem, "auto": true}); err != nil {
					return err
				}
				return a.tellParcel(ctx, tx, b, *d.Member, event, d.Tracking)
			}},
		// kept nearly as long as the store keeps parcels: 7 days before, then
		// 2; a parcel past it already (the store keeps parcels less long than
		// it did) is told it has 2 days (review 5b80f72 B15a-9)
		{`p.status IN ('stored', 'problem') AND p.member_id IS NOT NULL AND p.stored_at IS NOT NULL
			AND ((p.expiry_reminded = 0 AND p.stored_at < now() - ` + maxDays + ` + interval '7 days')
				OR (p.expiry_reminded <> 2 AND p.stored_at < now() - ` + maxDays + ` + interval '2 days'))`,
			func(tx pgx.Tx, b *Branch, d due) error {
				left := int(time.Until(d.Stored.AddDate(0, 0, d.Days)).Hours()/24) + 1
				mark := 7
				if left <= 2 {
					mark, left = 2, 2 // let go 2 days after this at the soonest
				}
				if _, err := tx.Exec(ctx, `UPDATE parcels SET expiry_reminded=$2, expiry_reminded_at=now() WHERE id=$1`, d.ID, mark); err != nil {
					return err
				}
				if err := parcelEvent(ctx, tx, b.ID, "parcel", d.ID, "reminded", "expiry:"+strconv.Itoa(mark), system); err != nil {
					return err
				}
				return a.tellParcel(ctx, tx, b, *d.Member, "parcel_expiry", d.Tracking, "days", strconv.Itoa(left))
			}},
		// kept as long as the store keeps parcels: let go (not while someone
		// asks for a parcel nobody owns), an owner told 2 days before
		{`p.status IN ('stored', 'problem') AND p.stored_at IS NOT NULL AND p.claim_member_id IS NULL
			AND p.stored_at < now() - ` + maxDays + `
			AND (p.member_id IS NULL OR (p.expiry_reminded = 2 AND p.expiry_reminded_at <= now() - interval '2 days'))`,
			func(tx pgx.Tx, b *Branch, d due) error {
				if err := decideProblem(ctx, tx, b.ID, d.ID, d.Problem, "dispose", "auto", system); err != nil {
					return err
				}
				if err := parcelEvent(ctx, tx, b.ID, "parcel", d.ID, "note", "expired", system); err != nil {
					return err
				}
				if err := audit(ctx, tx, b.ID, 0, system, "parcel.expired", map[string]any{"parcel": d.ID, "max_days": d.Days}); err != nil {
					return err
				}
				if d.Member == nil {
					return nil
				}
				return a.tellParcel(ctx, tx, b, *d.Member, "parcel_disposed", d.Tracking)
			}},
	}
	for _, st := range steps {
		rows, err := a.DB.Query(ctx, `SELECT p.id FROM parcels p JOIN branches b ON b.id = p.branch_id WHERE `+st.where+`
			ORDER BY p.id LIMIT 500`)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, id := range ids {
			err := a.inTx(ctx, func(tx pgx.Tx) error {
				// again under the parcel's lock: a customer or another step
				// may have changed it since it was listed
				d, err := scan(tx.QueryRow(ctx, cols+`p.id=$1 AND `+st.where+` FOR UPDATE OF p`, id))
				if isNoRows(err) {
					return nil
				} else if err != nil {
					return err
				}
				b, err := readBranch(ctx, tx, d.BranchID)
				if err != nil {
					return err
				}
				if err := st.do(tx, b, d); err != nil {
					return err
				}
				return notify(ctx, tx, Event{BranchID: d.BranchID})
			})
			if err != nil {
				errs = append(errs, fmt.Errorf("parcel %d: %w", id, err))
			}
		}
	}
	return errors.Join(errs...)
}
