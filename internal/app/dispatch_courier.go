package app

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The dispatch desk, second batch, second half (docs/DISPATCH_DESIGN.md §13,
// §20; rules PS5–PS7 in docs/PRICING_CHECK.md §2.2l): an order handed to an
// outside courier when the store's riders are not enough, the orders on the
// same way, and how busy the store is.

// CourierJob is an order sent with a courier app (Q13): booked in that app
// by the staff and written down here (§23): Service is the platform's name
// as typed (any, no list: the platforms differ by country), Rider who comes
// for the bag (name, phone, plate, as typed), TrackURL the courier's link.
// Fee is what the courier charges, 0 when not typed, for reference only: no
// part of the order, the takings, the bills or the drawer (PS5); FeeBy who
// pays it (docs/COURIER_PICKUP_DESIGN.md §14.1, CourierFeeBy).
// Status is booked (written down while the courier is on its way to the
// store, docs/COURIER_PICKUP_DESIGN.md §3: the order stays at the counter,
// nothing is paid, the customer is not told; BookedBy wrote it down),
// active (it was handed the bag at HandedAt: the order is on the road),
// done, cancelled (the courier did not come for it, "没来取") or failed (it
// came back undelivered, "送失败带回", docs/DELIVERY_FAIL_DESIGN.md §4.5):
// FailCode then says why (CourierFailCodes), Note in words.
// PaidIn: the courier handed the store what was to collect at the door as it
// left with the order, Cash of it in cash (§26, brian 2026-12-21): the order
// was paid then; called off, the courier has it back.
// FeeCash is what the store paid the courier in cash at the counter as it
// handed over the bag (docs/COURIER_PICKUP_DESIGN.md §14.2, Q10 A): its fee
// from the drawer, or what it kept of the money for the door; the order is
// paid in full all the same. FeeBack is what of it the courier gave back when
// it came back with the order or was called off (§14.3, Q11 A); FeeMore what
// the store paid it in cash then besides, the fee it asked for the trip being
// more than what it was paid as it left (brian 2027-01-01).
type CourierJob struct {
	ID        int64      `json:"id"`
	OrderID   int64      `json:"order_id"`
	Service   string     `json:"service"`
	Rider     string     `json:"rider"`
	TrackURL  string     `json:"track_url"`
	Fee       int64      `json:"fee"`
	FeeBy     string     `json:"fee_by"`
	PaidIn    bool       `json:"paid_in"`
	Cash      int64      `json:"cash"`
	FeeCash   int64      `json:"fee_cash"`
	FeeBack   int64      `json:"fee_back"`
	FeeMore   int64      `json:"fee_more"`
	Currency  string     `json:"currency"`
	Status    string     `json:"status"`
	FailCode  string     `json:"fail_code,omitempty"`
	Note      string     `json:"note"`
	CreatedAt time.Time  `json:"created_at"`
	BookedBy  string     `json:"booked_by"`
	HandedAt  *time.Time `json:"handed_at"`
	EndedAt   *time.Time `json:"ended_at"`
}

// CourierFeeBy is who pays an outside courier (docs/COURIER_PICKUP_DESIGN.md
// §14.1, Q9): the store in cash at the counter when the courier comes for
// the bag, the store in the courier's app already, or the customer at the
// door. The packer sees it with the fee, to know whether to pay.
var CourierFeeBy = []string{"store_cash", "store_app", "customer"}

// CourierInput is what the staff typed when they booked the courier: the
// platform's name (required), who comes for it and the tracking link (may be
// left out), the fee (may be left out: 0) and who pays it (store_cash when
// not said). Hand: the courier is at the counter already and goes with the
// order at once (docs/COURIER_PICKUP_DESIGN.md §3.4, Q5); without it the
// courier is only written down on the order.
type CourierInput struct {
	Service  string `json:"service"`
	Rider    string `json:"rider"`
	TrackURL string `json:"track_url"`
	Fee      *int64 `json:"fee"`
	FeeBy    string `json:"fee_by"`
	Hand     bool   `json:"hand"`
	// Due, when sent, is what the desk showed the courier hands over (in
	// cash, LQ4) as it goes: another amount now answers 409 AMOUNT_CHANGED
	// and nothing is recorded (as a rider's delivery, LQ3).
	Due *int64 `json:"due"`
	// FeeCash, with Hand: what the store pays the courier in cash at the
	// counter (CourierHandInput.FeeCash).
	FeeCash *int64 `json:"fee_cash"`
}

const courierFeeMax = 10_000_000

// feeCashOK: what the store pays a courier at the counter is 0 or more.
func feeCashOK(v *int64) error {
	if v != nil && (*v < 0 || *v > courierFeeMax) {
		return ErrValidation("what the store pays the courier is 0 or more")
	}
	return nil
}

func (in *CourierInput) check() error {
	in.Service, in.Rider, in.TrackURL = strings.TrimSpace(in.Service), strings.TrimSpace(in.Rider), strings.TrimSpace(in.TrackURL)
	if in.FeeBy == "" {
		in.FeeBy = "store_cash"
	}
	switch {
	case in.Service == "" || utf8.RuneCountInString(in.Service) > 40:
		return ErrValidation("type the courier platform's name: 1 to 40 characters")
	case utf8.RuneCountInString(in.Rider) > 100:
		return ErrValidation("who comes for it is at most 100 characters")
	case len(in.TrackURL) > 500:
		return ErrValidation("the tracking link is at most 500 characters")
	case in.TrackURL != "" && !strings.HasPrefix(in.TrackURL, "https://") && !strings.HasPrefix(in.TrackURL, "http://"):
		return ErrValidation("the tracking link starts with https://")
	case in.Fee != nil && (*in.Fee < 0 || *in.Fee > courierFeeMax):
		return ErrValidation("the courier's fee is 0 or more")
	case !slices.Contains(CourierFeeBy, in.FeeBy):
		return ErrValidation("fee_by is one of store_cash, store_app, customer")
	}
	if err := feeCashOK(in.FeeCash); err != nil {
		return err
	}
	if in.Fee == nil {
		// not typed: nothing to put in the reconciliation's reference line
		zero := int64(0)
		in.Fee = &zero
	}
	return nil
}

const courierCols = `id, order_id, service, rider, track_url, fee, fee_by, paid_in, cash, fee_cash, fee_back, fee_more, currency, status, fail_code, note, created_at,
	COALESCE((SELECT u.display_name FROM users u WHERE u.id = courier_jobs.created_by), ''), handed_at, ended_at`

func scanCourier(row pgx.Row) (*CourierJob, error) {
	var j CourierJob
	err := row.Scan(&j.ID, &j.OrderID, &j.Service, &j.Rider, &j.TrackURL, &j.Fee, &j.FeeBy, &j.PaidIn, &j.Cash, &j.FeeCash, &j.FeeBack, &j.FeeMore, &j.Currency, &j.Status,
		&j.FailCode, &j.Note, &j.CreatedAt, &j.BookedBy, &j.HandedAt, &j.EndedAt)
	return &j, err
}

// liveCourier is the order's courier booked for it or on the way with it,
// nil when none: one at a time (courier_jobs_one_active).
func liveCourier(ctx context.Context, q Querier, orderID int64) (*CourierJob, error) {
	j, err := scanCourier(q.QueryRow(ctx, `SELECT `+courierCols+` FROM courier_jobs WHERE order_id=$1 AND status IN ('booked','active')`, orderID))
	if isNoRows(err) {
		return nil, nil
	}
	return j, err
}

// lastCourier is the courier written down last for the order, whatever became
// of it; nil when it never had one.
func lastCourier(ctx context.Context, q Querier, orderID int64) (*CourierJob, error) {
	j, err := scanCourier(q.QueryRow(ctx, `SELECT `+courierCols+` FROM courier_jobs WHERE order_id=$1 ORDER BY id DESC LIMIT 1`, orderID))
	if isNoRows(err) {
		return nil, nil
	}
	return j, err
}

// errCourierEnded: the courier the tap was about does not have the order any
// more. Another desk said what came of it, and may have booked the next one.
func errCourierEnded(j *CourierJob) error {
	return ErrD(http.StatusConflict, "COURIER_ENDED", "that courier does not have the order any more",
		map[string]any{"service": j.Service, "status": j.Status})
}

// errCourierNotHanded: the courier is booked and has not come for the bag:
// nothing of the road to say of it (docs/COURIER_PICKUP_DESIGN.md §3.3).
var errCourierNotHanded = Err(http.StatusConflict, "COURIER_NOT_HANDED", "the courier has not taken the order yet")

// courierBookedTx stops a rider of the store being given an order an outside
// courier is booked for (docs/COURIER_PICKUP_DESIGN.md §4): the desk says
// the courier did not come ("没来取") first.
func courierBookedTx(ctx context.Context, tx pgx.Tx, orderID int64) error {
	var booked bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM courier_jobs WHERE order_id=$1 AND status='booked')`, orderID).
		Scan(&booked); err != nil {
		return err
	}
	if booked {
		return Err(http.StatusConflict, "HAS_COURIER", "an outside courier is booked for this order: say it did not come first")
	}
	return nil
}

// courierSaid is the courier a tap is about: the one booked for the order or
// with it now (nil: none), which must be the one the page showed when the
// tap says which (said, 0: it does not). A sheet left open while another
// desk wrote the first courier down as failed and booked a second one ended
// the second one's delivery, still on the road, and gave its money back out
// of the drawer (review bea0966 F14-5). again: the courier said ended that
// very way (as) already and no other has the order.
func courierSaid(ctx context.Context, tx pgx.Tx, orderID, said int64, as string) (j *CourierJob, again bool, err error) {
	j, err = liveCourier(ctx, tx, orderID)
	if err != nil || said == 0 || (j != nil && j.ID == said) {
		return j, false, err
	}
	was, err := scanCourier(tx.QueryRow(ctx, `SELECT `+courierCols+` FROM courier_jobs WHERE order_id=$1 AND id=$2`, orderID, said))
	if isNoRows(err) {
		return nil, false, ErrValidation("job_id is not a courier of this order")
	}
	if err != nil {
		return nil, false, err
	}
	if j != nil || was.Status != as {
		return nil, false, errCourierEnded(was)
	}
	return was, true, nil
}

// courierOffTx calls off the courier booked for an order that closes, or on
// the way with it: its fee stays as typed (PS5, review 4985cb9 C-5). The order
// is written closed before, so that its platform hears that alone (migration
// 00568). It says whether there was one.
func courierOffTx(ctx context.Context, tx pgx.Tx, orderID int64, by *int64) (bool, error) {
	tag, err := tx.Exec(ctx, `UPDATE courier_jobs SET status='cancelled', ended_at=now(), ended_by=$2
		WHERE order_id=$1 AND status IN ('booked','active')`, orderID, by)
	return err == nil && tag.RowsAffected() > 0, err
}

// saidJob is the courier's job a command was given: at most one.
func saidJob(job []int64) int64 {
	if len(job) == 0 {
		return 0
	}
	return job[0]
}

// courierOrderTx checks the locked order can have an outside courier: a
// delivery of the store's own (a platform's order the store delivers itself,
// platform_pickup = store, is one; the others a platform's rider or the
// customer collects), accepted and not out of the store yet, with none of
// its riders on it. It returns the order's currency.
func courierOrderTx(ctx context.Context, tx pgx.Tx, o *lockedOrder) (string, error) {
	var orderType, pickup, currency string
	if err := tx.QueryRow(ctx, `SELECT order_type, COALESCE(platform_pickup, ''), currency FROM orders WHERE id=$1`, o.ID).
		Scan(&orderType, &pickup, &currency); err != nil {
		return "", err
	}
	if o.Acceptance != "accepted" || o.ServiceType != "delivery" || (orderType == TypePlatform && pickup != PickupStore) {
		return "", ErrInvalidState("only the store's own deliveries go with a courier")
	}
	switch {
	case o.Fulfillment == "none" && o.Kind == KindParcel:
		// a parcel goes out once its boxes are at the store (docs/PARCEL_DESIGN.md §5.6)
		return "", ErrInvalidState("the boxes are not at the store yet")
	case o.Fulfillment != "none" && o.Fulfillment != "awaiting_handoff" && o.Fulfillment != "delivery_failed":
		return "", ErrInvalidState("the order has left the store")
	}
	var rider bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM delivery_tasks WHERE order_id=$1
		AND status IN ('assigned','picked_up','arrived'))`, o.ID).Scan(&rider); err != nil {
		return "", err
	}
	if rider {
		return "", Err(http.StatusConflict, "HAS_RIDER", "a rider of the store has this order: take it back from them first")
	}
	return currency, nil
}

// BookCourier writes down an outside courier booked for an order
// (docs/COURIER_PICKUP_DESIGN.md §3, Q1): the courier is on its way to the
// store, and the packer sees who comes for the bag on the dispatch desk, the
// orders page, the order and the kitchen's pass. Any delivery of the store's
// own with none of its riders on it, from the moment it is accepted, still in
// the kitchen too (Q2): a courier takes a while to come. Nothing is paid, the
// order stays as it is and the customer is not told (§7); the store's riders
// cannot be given it until the courier is said not to have come (§4). With
// Hand, the courier is at the counter already and goes with the packed order
// at once (Q5): HandToCourier.
//
// The same courier written down again, as it is on the order already, does
// nothing more (the same tap again). What differs from it is never dropped
// quietly: two desks booking "Lalamove" each, the second one's fee, who pays
// it and link were answered "booked" and lost (review 1184f67 F14-5). What the
// call left out is not compared.
func (a *App) BookCourier(ctx context.Context, orderID int64, in CourierInput, actor Actor) (*Order, error) {
	said := in
	if err := in.check(); err != nil {
		return nil, err
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if err := notDineIn(o); err != nil {
			return err
		}
		j, err := liveCourier(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if j != nil {
			if !j.bookedAs(said) {
				return errCourierAlready(j)
			}
			switch {
			case j.Status == "active" && in.Hand:
				// the same hand-over again, or another one
				return j.handedAs(in.Due, in.FeeCash)
			case j.Status == "active" || !in.Hand:
				// the same tap again: what it did the first time
				return nil
			}
			// booked before, at the counter now: it goes as booked
			return a.handTx(ctx, tx, o, j, in.Due, in.FeeCash, actor)
		}
		currency, err := courierOrderTx(ctx, tx, o)
		if err != nil {
			return err
		}
		if in.Hand && o.Fulfillment != "awaiting_handoff" && o.Fulfillment != "delivery_failed" {
			return errItemsNotReady
		}
		j, err = scanCourier(tx.QueryRow(ctx, `INSERT INTO courier_jobs (branch_id, order_id, service, rider, track_url, fee, fee_by,
			currency, status, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'booked',$9) RETURNING `+courierCols,
			o.BranchID, o.ID, in.Service, in.Rider, in.TrackURL, *in.Fee, in.FeeBy, currency, actor.ID))
		if err != nil {
			return err
		}
		if in.Hand {
			return a.handTx(ctx, tx, o, j, in.Due, in.FeeCash, actor)
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET version=version+1, updated_at=now() WHERE id=$1`, o.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "courier.booked", map[string]any{"service": in.Service, "rider": in.Rider,
			"track_url": in.TrackURL, "fee": *in.Fee, "fee_by": in.FeeBy}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
}

// bookedAs says whether what the call says of a courier is what is written
// down of j. Platform and driver always; the link, the fee and who pays it
// when the call says them (a page sends them all, the open API may not). A
// fee the store paid in cash as it left is what was paid then (handTx): with
// fee_cash that is what is compared (handedAs).
func (j *CourierJob) bookedAs(in CourierInput) bool {
	link := strings.TrimSpace(in.TrackURL)
	paid := j.Status == "active" && j.FeeBy == "store_cash" && in.FeeCash != nil
	return j.Service == strings.TrimSpace(in.Service) && j.Rider == strings.TrimSpace(in.Rider) &&
		(link == "" || link == j.TrackURL) && (in.FeeBy == "" || in.FeeBy == j.FeeBy) && (in.Fee == nil || *in.Fee == j.Fee || paid)
}

// handedAs is the answer to handing over again a courier that has the order
// already (active): nothing more when the call says the amounts written down
// (or none: the same tap again), COURIER_HANDED with them when it says others.
// Those were dropped and the page said "handed over": the courier brought the
// whole 300.00 in the end, the 90.00 it was to keep stayed written down as
// paid from the drawer (review 1184f67 F17-5).
func (j *CourierJob) handedAs(due, feeCash *int64) error {
	if (due == nil || *due == j.Cash) && (feeCash == nil || *feeCash == j.FeeCash) {
		return nil
	}
	return ErrD(http.StatusConflict, "COURIER_HANDED", "the courier has the order already, with other amounts written down",
		map[string]any{"service": j.Service, "cash": j.Cash, "fee_cash": j.FeeCash, "hand_over": max(0, j.Cash-j.FeeCash)})
}

// errCourierAlready: the order has a courier booked or on the way already,
// named with what is written down of it, for the staff to change that instead
// ("改跑腿") or to say it did not come ("没来取").
func errCourierAlready(j *CourierJob) error {
	return ErrD(http.StatusConflict, "COURIER_ALREADY", "a courier has this order already",
		map[string]any{"service": j.Service, "rider": j.Rider, "fee": j.Fee, "fee_by": j.FeeBy, "track_url": j.TrackURL,
			"status": j.Status, "by": j.BookedBy})
}

// errCourierChanged: the courier's fee, or who pays it, is not what the
// hand-over sheet showed: another desk changed it meanwhile. Nothing is
// recorded, the staff look at the amounts again.
func errCourierChanged(j *CourierJob) error {
	return ErrD(http.StatusConflict, "COURIER_CHANGED", "the courier's fee or who pays it was changed, look again",
		map[string]any{"fee": j.Fee, "fee_by": j.FeeBy})
}

// errCourierFeePaid: the store paid the courier at the counter as it left
// with the order (PS13); what it keeps of that is said when it comes back.
var errCourierFeePaid = Err(http.StatusConflict, "COURIER_FEE_PAID", "the store paid this courier at the counter already")

// errItemsNotReady: only a packed order goes with a courier.
var errItemsNotReady = Err(http.StatusConflict, "ITEMS_NOT_READY", "only a packed order waiting for a rider goes with a courier")

// HandToCourier books an outside courier that is at the counter already and
// hands it the packed order at once (BookCourier with Hand; the courier's
// sheet "跑腿已经到了，直接交出", docs/COURIER_PICKUP_DESIGN.md Q5): what
// handing over a booked courier does (handTx).
func (a *App) HandToCourier(ctx context.Context, orderID int64, in CourierInput, actor Actor) (*Order, error) {
	in.Hand = true
	return a.BookCourier(ctx, orderID, in, actor)
}

// CourierHandInput: the courier booked for an order came for the bag
// (docs/COURIER_PICKUP_DESIGN.md §3.4): JobID is the courier the desk had on
// screen (0: whoever is booked), Due what it showed the courier hands over
// (AMOUNT_CHANGED when that is not what is due now). FeeCash is what the
// store pays the courier in cash at the counter (docs/COURIER_PICKUP_DESIGN.md
// §14.2, Q10 A): its fee when the store pays it in cash, or what the courier
// keeps of the money for the door (Due less what it hands over); nil or 0:
// nothing, the courier hands over Due. Fee and FeeBy, when sent, are the fee
// and who pays it as the desk showed them: FeeCash was worked out of them, and
// other ones now answer 409 COURIER_CHANGED and nothing is recorded (another
// desk changed "the store in cash" to "in the app" with the sheet open: the
// fee was paid twice, review 1184f67 F14-2).
type CourierHandInput struct {
	JobID   int64  `json:"job_id"`
	Due     *int64 `json:"due"`
	FeeCash *int64 `json:"fee_cash"`
	Fee     *int64 `json:"fee"`
	FeeBy   string `json:"fee_by"`
}

// HandCourier hands the packed order to the courier booked for it, come to
// the counter (docs/COURIER_PICKUP_DESIGN.md §3.4, Q4): handTx. The same tap
// again does nothing more; with other amounts it is refused (handedAs).
func (a *App) HandCourier(ctx context.Context, orderID int64, in CourierHandInput, actor Actor) (*Order, error) {
	if err := feeCashOK(in.FeeCash); err != nil {
		return nil, err
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if err := notDineIn(o); err != nil {
			return err
		}
		if o.Acceptance != "accepted" {
			return ErrInvalidState("the order is closed")
		}
		j, _, err := courierSaid(ctx, tx, o.ID, in.JobID, "active")
		if err != nil {
			return err
		}
		if j == nil {
			return Err(http.StatusConflict, "NO_COURIER", "no courier is booked for this order")
		}
		if j.Status == "active" {
			return j.handedAs(in.Due, in.FeeCash)
		}
		if (in.Fee != nil && *in.Fee != j.Fee) || (in.FeeBy != "" && in.FeeBy != j.FeeBy) {
			return errCourierChanged(j)
		}
		return a.handTx(ctx, tx, o, j, in.Due, in.FeeCash, actor)
	})
}

// handTx sends the locked, packed order with the outside courier booked for
// it (j, PS5): whether or not there is money to collect at the door (brian
// 2026-12-21: the courier hands the store that money as it leaves, and the
// order is paid then, PS5; docs/COURIER_PICKUP_DESIGN.md PS13: then, not
// when it was booked). It is on the road at once, in the courier's group,
// and the customer is told. A delivery that failed and is back at the store
// goes too (SB2, docs/DELIVERY_FAIL_DESIGN.md §4.3, Q12): the rider who
// failed is off it, the change they had for it still theirs to hand in (PS9).
//
// The ticket's 3 digits are not asked, even where the store checks them
// before its riders leave (brian 2026-12-31, docs/HANDOFF_CHECK_DESIGN.md
// §16): the courier the store called knows nothing of them, and the staff
// give it the bag of the order they booked it for.
//
// feeCash is what the store pays the courier in cash at the counter
// (docs/COURIER_PICKUP_DESIGN.md §14.2, PS13, Q10 A): its fee from the
// drawer, or what it keeps of the money for the door, the staff's to say.
// The order is paid in full all the same (the customer pays the courier all
// of it at the door); what the store paid goes out of the drawer on its own
// line (ReconCash.CourierFee). When the store pays the fee in cash, the fee
// is what it paid.
func (a *App) handTx(ctx context.Context, tx pgx.Tx, o *lockedOrder, j *CourierJob, due, feeCash *int64, actor Actor) error {
	if o.Acceptance != "accepted" {
		return ErrInvalidState("the order is closed")
	}
	if o.Fulfillment != "awaiting_handoff" && o.Fulfillment != "delivery_failed" {
		return errItemsNotReady
	}
	// the bags of a run to one place leave together, whoever carries them (SJ27)
	if err := runReadyTx(ctx, tx, o.ID); err != nil {
		return err
	}
	var rider bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM delivery_tasks WHERE order_id=$1
		AND status IN ('assigned','picked_up','arrived'))`, o.ID).Scan(&rider); err != nil {
		return err
	}
	if rider {
		return Err(http.StatusConflict, "HAS_RIDER", "a rider of the store has this order: take it back from them first")
	}
	failedRider, err := a.offFailedRider(ctx, tx, o)
	if err != nil {
		return err
	}
	// a friend's transfer is looked at before the courier pays for it
	if err := payAskLeaves(ctx, tx, o.ID); err != nil {
		return err
	}
	if err := a.endPendingAddons(ctx, tx, o.ID, "expired"); err != nil {
		return err
	}
	if due != nil {
		now, err := cashDoorDue(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		if now != *due {
			return errAmountChanged(*due, now)
		}
	}
	// the courier hands over what is to collect at the door as it
	// leaves with the order (brian 2026-12-21): the order is paid now
	paidIn, cash := false, int64(0)
	if o.Payment == "unpaid" {
		var owed, prepaid int64
		if err := tx.QueryRow(ctx, `SELECT GREATEST(0, total - credit_paid - pack_paid - COALESCE(amount_received, 0)),
			COALESCE(amount_received, 0) FROM orders WHERE id=$1`, o.ID).Scan(&owed, &prepaid); err != nil {
			return err
		}
		if owed > 0 {
			var err error
			if cash, err = courierPays(ctx, tx, o.ID, owed, prepaid, actor); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE orders SET payment_status='paid' WHERE id=$1`, o.ID); err != nil {
				return err
			}
			paidIn = true
		}
	}
	var by *int64
	if actor.ID != 0 {
		by = &actor.ID
	}
	paid, fee := int64(0), j.Fee
	if feeCash != nil {
		paid = *feeCash
		if j.FeeBy == "store_cash" {
			fee = paid
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE courier_jobs SET status='active', handed_at=now(), handed_by=$2, paid_in=$3, cash=$4,
		fee_cash=$5, fee=$6 WHERE id=$1`, j.ID, by, paidIn, cash, paid, fee); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET fulfillment_status='out_for_delivery', handed_off_at=now(),
		version=version+1, updated_at=now() WHERE id=$1`, o.ID); err != nil {
		return err
	}
	detail := map[string]any{"service": j.Service, "rider": j.Rider, "fee": fee, "fee_by": j.FeeBy}
	if paidIn {
		detail["paid_in"] = cash
	}
	if paid > 0 {
		detail["fee_cash"] = paid
	}
	if fee != j.Fee {
		detail["fee_was"] = j.Fee
	}
	if o.Fulfillment == "delivery_failed" {
		detail["failed_before"] = true
		if failedRider != 0 {
			detail["failed_rider_id"] = failedRider
		}
	}
	// the customer chose to have their change stored: an outside
	// courier gives it back in cash, nothing is stored; they are told
	// (docs/CHANGE_TO_BALANCE_DESIGN.md §14.1 point 9, §14.2)
	dropped, err := a.tellChangeCourier(ctx, tx, o.ID, cash)
	if err != nil {
		return err
	}
	if dropped != "" {
		detail["change_dropped"] = dropped
	}
	if err := audit(ctx, tx, o.BranchID, o.ID, actor, "courier.handed", detail); err != nil {
		return err
	}
	if err := a.notifyCustomer(ctx, tx, o.ID, "out_for_delivery"); err != nil {
		return err
	}
	ev := Event{BranchID: o.BranchID, OrderID: o.ID}
	if failedRider != 0 {
		ev.RiderIDs = []int64{failedRider}
	}
	return notify(ctx, tx, ev)
}

// CourierEditInput changes what was written down of the courier booked for
// an order or on the way with it (docs/COURIER_PICKUP_DESIGN.md §3.3, "改跑腿"):
// the platform changed the driver, the driver is known now, the link came
// later. JobID is the courier the sheet was opened for (0: whoever has it).
// Only what is sent is written: what is left out stays as it is. A call that
// left out who pays wrote "the store in cash" over "in the app", and the store
// paid twice (review 1184f67 B34…-8); a sheet left open sent its five fields
// over what another desk had just typed (F14-4).
type CourierEditInput struct {
	JobID    int64   `json:"job_id"`
	Service  *string `json:"service"`
	Rider    *string `json:"rider"`
	TrackURL *string `json:"track_url"`
	Fee      *int64  `json:"fee"`
	FeeBy    *string `json:"fee_by"`
}

// over is the courier j with what the call changes of it.
func (in *CourierEditInput) over(j *CourierJob) CourierInput {
	c := CourierInput{Service: j.Service, Rider: j.Rider, TrackURL: j.TrackURL, Fee: &j.Fee, FeeBy: j.FeeBy}
	for _, f := range []struct{ said, to *string }{{in.Service, &c.Service}, {in.Rider, &c.Rider}, {in.TrackURL, &c.TrackURL},
		{in.FeeBy, &c.FeeBy}} {
		if f.said != nil {
			*f.to = *f.said
		}
	}
	if in.Fee != nil {
		c.Fee = in.Fee
	}
	return c
}

// EditCourier writes down the courier's details again (§3.3): nothing of the
// order's money or state moves (the fee is for reference, PS5). Each change
// is in the order's record (courier.edited, with what it was).
func (a *App) EditCourier(ctx context.Context, orderID int64, in CourierEditInput, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if o.Acceptance != "accepted" {
			return ErrInvalidState("the order is closed")
		}
		j, _, err := courierSaid(ctx, tx, o.ID, in.JobID, "")
		if err != nil {
			return err
		}
		if j == nil {
			return Err(http.StatusConflict, "NO_COURIER", "no courier has this order")
		}
		c := in.over(j)
		if err := c.check(); err != nil {
			return err
		}
		if j.Service == c.Service && j.Rider == c.Rider && j.TrackURL == c.TrackURL && j.Fee == *c.Fee && j.FeeBy == c.FeeBy {
			return nil
		}
		// paid at the counter as it left (PS13): what it was paid stays; less
		// of it is said when it comes back (CourierFail, CourierCancel)
		if j.FeeCash > 0 && (j.Fee != *c.Fee || j.FeeBy != c.FeeBy) {
			return errCourierFeePaid
		}
		if _, err := tx.Exec(ctx, `UPDATE courier_jobs SET service=$2, rider=$3, track_url=$4, fee=$5, fee_by=$6 WHERE id=$1`,
			j.ID, c.Service, c.Rider, c.TrackURL, *c.Fee, c.FeeBy); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET version=version+1, updated_at=now() WHERE id=$1`, o.ID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "courier.edited", map[string]any{
			"service": c.Service, "rider": c.Rider, "track_url": c.TrackURL, "fee": *c.Fee, "fee_by": c.FeeBy,
			"was":    map[string]any{"service": j.Service, "rider": j.Rider, "track_url": j.TrackURL, "fee": j.Fee, "fee_by": j.FeeBy},
			"handed": j.Status == "active"}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
}

// offFailedRider takes the rider who failed off a delivery that failed and
// now goes another way (with a courier, SB2): their task goes, as when taken
// off before they collected it (UnassignRider), and their phone is told; the
// change they had for it stays theirs to hand in with what they hold (PS9:
// it is no longer in their hands). The customer's "bring it again" is
// answered. It returns the rider, 0 when the order had none (it came back
// with a courier).
func (a *App) offFailedRider(ctx context.Context, tx pgx.Tx, o *lockedOrder) (int64, error) {
	if o.Fulfillment != "delivery_failed" {
		return 0, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET redeliver_asked_at=NULL WHERE id=$1`, o.ID); err != nil {
		return 0, err
	}
	var riderID int64
	err := tx.QueryRow(ctx, `DELETE FROM delivery_tasks WHERE order_id=$1 AND status='failed' RETURNING rider_id`, o.ID).Scan(&riderID)
	if isNoRows(err) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `WITH t AS (UPDATE rider_threads SET ended_at=now() WHERE order_id=$1 AND ended_at IS NULL RETURNING order_id)
		INSERT INTO rider_messages (order_id, sender, kind, body) SELECT order_id, 'system', 'event', 'ended' FROM t`, o.ID); err != nil {
		return 0, err
	}
	return riderID, a.pushRider(ctx, tx, riderID, o.ID, "reassigned")
}

// CourierDone records the order delivered by its courier (PS6): what a
// rider's delivery does (deliverTx), with no drop-off spot. The courier
// handed the store the money when it left with it: nothing is taken now.
// job is the courier the page showed (courierSaid).
func (a *App) CourierDone(ctx context.Context, orderID int64, actor Actor, job ...int64) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if o.Acceptance != "accepted" {
			// a closed order is no courier's to deliver (review 4985cb9 C-5)
			return ErrInvalidState("the order is closed")
		}
		j, again, err := courierSaid(ctx, tx, o.ID, saidJob(job), "done")
		if err != nil || again {
			return err
		}
		if j == nil {
			if o.Fulfillment == "delivered" {
				return nil
			}
			return Err(http.StatusConflict, "NO_COURIER", "no courier has this order")
		}
		if j.Status == "booked" {
			return errCourierNotHanded
		}
		if o.Fulfillment != "out_for_delivery" && o.Fulfillment != "arrived" {
			return ErrInvalidState("the order is not on the road")
		}
		if err := a.deliverTx(ctx, tx, o, 0, 0, 0, nil, nil, actor); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE courier_jobs SET status='done', ended_at=now(), ended_by=$2 WHERE id=$1`,
			j.ID, actor.ID); err != nil {
			return err
		}
		// what it handed over beyond what the order came to is to go back
		// to it now (PS12)
		over, err := courierOverOf(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		return audit(ctx, tx, o.BranchID, o.ID, actor, "courier.done", map[string]any{"service": j.Service, "rider": j.Rider,
			"over": over})
	})
}

// CourierCancel: the courier did not come for it or called it off ("没来取",
// PS6; one that came back undelivered is CourierFail). The courier's fee is
// what was typed now (0 when they charge nothing), or stays as it was. A
// courier only booked (docs/COURIER_PICKUP_DESIGN.md §3.3, PS13) is taken off
// the order and that is all: nothing was paid, the order stays where it is,
// the customer never knew; the desk books another or gives it to a rider.
// One on the way (the desk no longer offers it: §3.3, it is CourierFail now;
// the open API still can) leaves the order waiting at the counter again with
// no rider, and what it handed over as it left goes back to it: the order is
// unpaid again. The customer, told it was on the way, is told another is
// found (docs/DELIVERY_FAIL_DESIGN.md §4.5). job is the courier the page
// showed (courierSaid).
func (a *App) CourierCancel(ctx context.Context, orderID int64, fee *int64, note string, actor Actor, job ...int64) (*Order, error) {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > 200 {
		return nil, ErrValidation("the note is at most 200 characters")
	}
	if fee != nil && (*fee < 0 || *fee > courierFeeMax) {
		return nil, ErrValidation("the courier's fee is 0 or more")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if o.Acceptance != "accepted" {
			// a closed order never waits at the counter again (C-5)
			return ErrInvalidState("the order is closed")
		}
		j, again, err := courierSaid(ctx, tx, o.ID, saidJob(job), "cancelled")
		if err != nil {
			return err
		}
		if again {
			// the same tap again; another fee would be lost
			if j.Note == note && (fee == nil || *fee == j.Fee) {
				return nil
			}
			return errCourierEnded(j)
		}
		if j == nil {
			// the same tap again, not saying which courier: the last one was
			// called off, and nobody has the order, wherever it is (in the
			// kitchen, back at the store: review 1184f67 B34…-11)
			was, err := lastCourier(ctx, tx, o.ID)
			if err != nil {
				return err
			}
			if o.Fulfillment == "awaiting_handoff" || (was != nil && was.Status == "cancelled" && o.Fulfillment != "out_for_delivery" &&
				o.Fulfillment != "arrived") {
				return nil
			}
			return Err(http.StatusConflict, "NO_COURIER", "no courier has this order")
		}
		newFee := j.Fee
		if fee != nil {
			newFee = *fee
		}
		if j.Status == "booked" {
			if _, err := tx.Exec(ctx, `UPDATE courier_jobs SET status='cancelled', fee=$2, note=$3, ended_at=now(), ended_by=$4
				WHERE id=$1`, j.ID, newFee, note, actor.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE orders SET version=version+1, updated_at=now() WHERE id=$1`, o.ID); err != nil {
				return err
			}
			if err := audit(ctx, tx, o.BranchID, o.ID, actor, "courier.cancelled", map[string]any{"service": j.Service,
				"rider": j.Rider, "fee": newFee, "fee_was": j.Fee, "note": note, "booked": true}); err != nil {
				return err
			}
			return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
		}
		if o.Fulfillment != "out_for_delivery" && o.Fulfillment != "arrived" {
			return ErrInvalidState("the order is not on the road")
		}
		if j.PaidIn {
			if err := courierPaysBack(ctx, tx, o.ID, actor); err != nil {
				return err
			}
		}
		back, more := feeSettled(j, fee)
		if _, err := tx.Exec(ctx, `UPDATE courier_jobs SET status='cancelled', fee=$2, note=$3, fee_back=$5, fee_more=$6, ended_at=now(),
			ended_by=$4 WHERE id=$1`, j.ID, newFee, note, actor.ID, back, more); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET fulfillment_status='awaiting_handoff', handed_off_at=NULL,
			version=version+1, updated_at=now() WHERE id=$1`, o.ID); err != nil {
			return err
		}
		detail := map[string]any{"service": j.Service, "rider": j.Rider, "fee": newFee, "fee_was": j.Fee, "note": note}
		if j.PaidIn {
			detail["paid_back"] = j.Cash
		}
		if back > 0 {
			detail["fee_back"] = back
		}
		if more > 0 {
			detail["fee_more"] = more
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "courier.cancelled", detail); err != nil {
			return err
		}
		if err := a.notifyCustomer(ctx, tx, o.ID, "courier_off"); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
}

// feeSettled is what changes hands of the courier's fee as it comes back with
// the order, or is called off once it had it (docs/COURIER_PICKUP_DESIGN.md
// §14.3, PS13), when the store pays the fee in cash and the staff say what it
// is now (said; nil: as it was, nothing more changes hands). It keeps its fee
// (it made the trip, Q11 A). Said less than what it was paid at the counter
// (FeeCash), the courier gives the difference back, into the drawer that day;
// said more than the fee as it left (it asks for the way back too, or was
// paid nothing then), the store pays the difference, out of the drawer that
// day (brian 2027-01-01, review 1184f67 F17-8: the fee went up and the 60.00
// paid besides was on no line of the drawer). The fee as it left is what was
// paid then, handed over on the pages; the open API may hand over not saying
// what was paid (FeeCash 0, the fee written down all the same): the same fee
// said again when it comes back is then no money now. Only a fee the store
// pays in cash: one paid in the courier's app is not the drawer's.
func feeSettled(j *CourierJob, said *int64) (back, more int64) {
	if j.FeeBy != "store_cash" || said == nil {
		return 0, 0
	}
	return max(0, j.FeeCash-*said), max(0, *said-max(j.Fee, j.FeeCash))
}

// CourierFailCodes are why an outside courier brought an order back: the
// customer could not be reached, refused it, the address was not found,
// other (in words). The courier's own trouble on the way is no failure of
// the delivery: the store calls the courier off ("没来取") and books another.
var CourierFailCodes = []string{"unreachable", "refused", "address", "other"}

// CourierFailInput is what the staff say of a courier that came back with
// the order: why, in words besides (needed for "other"), and what the
// courier charged (nil: as typed when it left). JobID is the courier the
// sheet was opened for (courierSaid; 0: whoever has the order).
type CourierFailInput struct {
	JobID  int64  `json:"job_id"`
	Code   string `json:"code"`
	Reason string `json:"reason"`
	Fee    *int64 `json:"fee"`
}

func (in *CourierFailInput) check() error {
	in.Code, in.Reason = strings.TrimSpace(in.Code), strings.TrimSpace(in.Reason)
	switch {
	case !slices.Contains(CourierFailCodes, in.Code):
		return ErrValidation("code is one of unreachable, refused, address, other")
	case in.Code == "other" && in.Reason == "":
		return ErrValidation("say why in words")
	case utf8.RuneCountInString(in.Reason) > 200:
		return ErrValidation("the reason must be at most 200 characters")
	case in.Fee != nil && (*in.Fee < 0 || *in.Fee > courierFeeMax):
		return ErrValidation("the courier's fee is 0 or more")
	}
	return nil
}

// CourierFail records an outside courier that could not deliver and brought
// the order back ("送失败带回", docs/DELIVERY_FAIL_DESIGN.md §4.5, Q11, SB1):
// what it handed the store as it left goes back to it, as when it is called
// off (PS6, courierPaysBack: the order is unpaid again); its fee is what was
// typed now or stays; and the order is a failed delivery as a rider's
// (failTx): whose fault it is taken to be, the customer told, the store
// reminded, to send again, hand to a courier or close (SB2, SB3).
func (a *App) CourierFail(ctx context.Context, orderID int64, in CourierFailInput, actor Actor) (*Order, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		if o.Acceptance != "accepted" {
			return ErrInvalidState("the order is closed")
		}
		j, again, err := courierSaid(ctx, tx, o.ID, in.JobID, "failed")
		if err != nil {
			return err
		}
		if again {
			// the same tap again; anything else said of it would be lost
			if j.FailCode == in.Code && j.Note == in.Reason && (in.Fee == nil || *in.Fee == j.Fee) {
				return nil
			}
			return errCourierEnded(j)
		}
		if j == nil {
			// the same tap again: it is back already
			if o.Fulfillment == "delivery_failed" {
				return nil
			}
			return Err(http.StatusConflict, "NO_COURIER", "no courier has this order")
		}
		if j.Status == "booked" {
			return errCourierNotHanded
		}
		if o.Fulfillment != "out_for_delivery" && o.Fulfillment != "arrived" {
			return ErrInvalidState("the order is not on the road")
		}
		fee := j.Fee
		if in.Fee != nil {
			fee = *in.Fee
		}
		if j.PaidIn {
			if err := courierPaysBack(ctx, tx, o.ID, actor); err != nil {
				return err
			}
		}
		back, more := feeSettled(j, in.Fee)
		if _, err := tx.Exec(ctx, `UPDATE courier_jobs SET status='failed', fail_code=$2, note=$3, fee=$4, fee_back=$6, fee_more=$7,
			ended_at=now(), ended_by=$5 WHERE id=$1`, j.ID, in.Code, in.Reason, fee, actor.ID, back, more); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET fulfillment_status='delivery_failed', fail_fault=$2, version=version+1,
			updated_at=now() WHERE id=$1`, o.ID, failFault(in.Code)); err != nil {
			return err
		}
		if err := recordFail(ctx, tx, o.BranchID, o.ID, nil, &j.ID, in.Code, in.Reason, actor); err != nil {
			return err
		}
		detail := map[string]any{"service": j.Service, "rider": j.Rider, "code": in.Code, "reason": in.Reason, "fee": fee, "fee_was": j.Fee}
		if j.PaidIn {
			detail["paid_back"] = j.Cash
		}
		if back > 0 {
			detail["fee_back"] = back
		}
		if more > 0 {
			detail["fee_more"] = more
		}
		if err := audit(ctx, tx, o.BranchID, o.ID, actor, "courier.failed", detail); err != nil {
			return err
		}
		if err := a.notifyCustomerWith(ctx, tx, o.ID, "delivery_failed", &orderNews{Args: []string{"code", in.Code}}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: o.ID})
	})
}

// courierPays records what an outside courier hands the store for the order
// as it leaves with it (PS5, §26, brian 2026-12-21): what was due at the
// door, in cash rounded to the smallest unit now it is taken (LQ5), as at
// the counter: no rider holds it, no cash_collections, the drawer's on the
// day it is paid. prepaid is what came in for the order before (paid in
// advance and dishes added after; or what this courier handed over as it
// left, when more came to be due on the way). What came in is written down
// with every order (amount_received), cash on delivery too: more to pay
// later (an address typed at a fee on the way, GZ9) makes the order unpaid
// again for the difference only (prepaidDue), and the courier hands that
// over when it is delivered (PS6; review 21f1e0c B34+B35-7: an order with
// nothing written down stayed paid and the difference was never taken).
// The cash of an order paid another way in advance adds up in topup_cash
// (P1): the difference at the hand-over and the one on the way. It returns
// the cash; the caller marks the order paid. Paid another way after all
// (the courier sent it by GCash), the order page corrects it
// (SetOrderPayment).
func courierPays(ctx context.Context, tx pgx.Tx, orderID, due, prepaid int64, actor Actor) (int64, error) {
	if _, err := tx.Exec(ctx, `UPDATE orders SET pay_type='cash' WHERE id=$1 AND pay_type=''`, orderID); err != nil {
		return 0, err
	}
	// what of prepaid was paid in advance another way: not what this
	// courier handed over before
	handed, err := courierHanded(ctx, tx, orderID)
	if err != nil {
		return 0, err
	}
	cash, err := takeCash(ctx, tx, orderID, due, actor)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET topup_cash = topup_cash + CASE WHEN $3 OR pay_type <> 'cash' THEN $2::bigint ELSE 0 END,
		amount_received = total - credit_paid WHERE id=$1`, orderID, cash, prepaid-handed > 0); err != nil {
		return 0, err
	}
	// on the way already (the difference at the door): the courier's job
	// says all it handed over
	if _, err := tx.Exec(ctx, `UPDATE courier_jobs SET cash = cash + $2, paid_in = true WHERE order_id=$1 AND status='active'`,
		orderID, cash); err != nil {
		return 0, err
	}
	return cash, nil
}

// courierHanded is the cash the courier on the way with the order handed
// the store as it left (courier_jobs.cash); 0 none, or no courier.
func courierHanded(ctx context.Context, tx pgx.Tx, orderID int64) (int64, error) {
	var cash int64
	err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT cash FROM courier_jobs WHERE order_id=$1 AND status='active' AND paid_in), 0)`,
		orderID).Scan(&cash)
	return cash, err
}

// courierPaysBack gives the courier back what it handed over (courierPays):
// the courier is called off and the order waits at the counter again, unpaid,
// what it came to before its cash was rounded (undoCash); an order paid in
// advance keeps what came in advance and the way it was paid, the
// difference in cash gone; any other order has no way of paying again and
// nothing received. Called while the courier's job is still active: what
// came in advance is what was received less what the courier handed over.
func courierPaysBack(ctx context.Context, tx pgx.Tx, orderID int64, actor Actor) error {
	handed, err := courierHanded(ctx, tx, orderID)
	if err != nil {
		return err
	}
	var prepaid *int64
	if err := tx.QueryRow(ctx, `SELECT NULLIF(GREATEST(0, amount_received - $2), 0) FROM orders WHERE id=$1`, orderID, handed).
		Scan(&prepaid); err != nil {
		return err
	}
	if err := undoCash(ctx, tx, orderID, actor); err != nil {
		return err
	}
	if prepaid != nil {
		_, err := tx.Exec(ctx, `UPDATE orders SET payment_status='unpaid', amount_received=$2, topup_cash=0,
			version=version+1, updated_at=now() WHERE id=$1`, orderID, *prepaid)
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE orders SET payment_status='unpaid', pay_type='', pay_channel_id=NULL, pay_method='',
		amount_received=NULL, topup_cash=0, version=version+1, updated_at=now() WHERE id=$1`, orderID)
	return err
}

// loadCouriers sets Courier on the orders an outside courier is booked for
// or on the way with. Only the store's accepted deliveries not delivered yet
// can have one (courierOrderTx; closed, it is called off): no reading for
// the others, a customer's new order or a table's (docs/PERFORMANCE_DESIGN.md
// P17).
func loadCouriers(ctx context.Context, q Querier, byID map[int64]*Order, ids []int64) error {
	want := make([]int64, 0, len(ids))
	for _, id := range ids {
		if o := byID[id]; o != nil && o.AcceptanceStatus == "accepted" && o.ServiceType == "delivery" && o.FulfillmentStatus != "delivered" {
			want = append(want, id)
		}
	}
	if len(want) == 0 {
		return nil
	}
	rows, err := q.Query(ctx, `SELECT `+courierCols+` FROM courier_jobs WHERE order_id = ANY($1) AND status IN ('booked','active')`, want)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		j, err := scanCourier(rows)
		if err != nil {
			return err
		}
		byID[j.OrderID].Courier = j
	}
	return rows.Err()
}

// courierNames are the courier platforms a store typed before, the last
// used first, at most 6 (§23).
func courierNames(ctx context.Context, q Querier, branchID int64) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT service FROM courier_jobs WHERE branch_id=$1
		GROUP BY service ORDER BY max(id) DESC LIMIT 6`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ---- the orders on the same way (Q7) ----

// nearMetres: two orders waiting for a rider are on the same way when they
// go to the same delivery area or their pins are this close.
const nearMetres = 1500

// NearOrder is another order waiting for a rider on the same way: the same
// area (Zone), or Metres apart as the crow flies (0 when either has no pin).
type NearOrder struct {
	With   int64  `json:"with"`
	No     string `json:"no"`
	Zone   bool   `json:"zone"`
	Metres int    `json:"m"`
}

// nearOrders marks, for each packed order nobody was given yet, the nearest
// other such order on the same way (Q7). The desk adds it to a trip itself:
// nothing is picked for it.
func nearOrders(ctx context.Context, q Querier, branchID int64) (map[int64]NearOrder, error) {
	rows, err := q.Query(ctx, `SELECT o.id, o.public_no, COALESCE(o.zone_id, 0), o.dest_lat, o.dest_lng FROM orders o
		WHERE o.branch_id=$1 AND o.acceptance_status = 'accepted' AND o.service_type = 'delivery'
			AND o.fulfillment_status = 'awaiting_handoff'
			AND NOT EXISTS (SELECT 1 FROM delivery_tasks k WHERE k.order_id = o.id AND k.status IN ('assigned','picked_up','arrived'))
			AND NOT EXISTS (SELECT 1 FROM courier_jobs c WHERE c.order_id = o.id AND c.status = 'booked')
		ORDER BY o.id`, branchID)
	if err != nil {
		return nil, err
	}
	type spot struct {
		id   int64
		no   string
		zone int64
		at   *LatLng
	}
	var list []spot
	for rows.Next() {
		var s spot
		var lat, lng *float64
		if err := rows.Scan(&s.id, &s.no, &s.zone, &lat, &lng); err != nil {
			rows.Close()
			return nil, err
		}
		if lat != nil && lng != nil {
			s.at = &LatLng{*lat, *lng}
		}
		list = append(list, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := map[int64]NearOrder{}
	for _, s := range list {
		best, bestD := NearOrder{}, -1.0
		for _, o := range list {
			if o.id == s.id {
				continue
			}
			d := -1.0
			if s.at != nil && o.at != nil {
				d = metresBetween(*s.at, *o.at)
			}
			same := s.zone != 0 && s.zone == o.zone
			if !same && (d < 0 || d > nearMetres) {
				continue
			}
			// the closest one; an order with no pin only by its area, after those with one
			rank := d
			if rank < 0 {
				rank = 1e12
			}
			if bestD >= 0 && rank >= bestD {
				continue
			}
			bestD = rank
			best = NearOrder{With: o.id, No: o.no, Zone: same}
			if d >= 0 {
				best.Metres = int(d + 0.5)
			}
		}
		if bestD >= 0 {
			out[s.id] = best
		}
	}
	return out, nil
}

// ---- how busy the store is (Q14, PS7) ----

// BusyLevels: quiet, normal, busy, very busy.
var BusyLevels = []string{"quiet", "normal", "busy", "very_busy"}

// DispatchBusy is how busy the store says it is now and the minutes each
// level adds to the time a delivery is promised and customers are told.
type DispatchBusy struct {
	Level   int        `json:"level"`
	Minutes []int      `json:"minutes"`
	Since   *time.Time `json:"since"`
}

func readBusy(ctx context.Context, q Querier, branchID int64) (DispatchBusy, error) {
	var b DispatchBusy
	var mins []int32
	err := q.QueryRow(ctx, `SELECT br.busy_level, br.busy_minutes,
			(SELECT l.at FROM branch_busy_log l WHERE l.branch_id = br.id ORDER BY l.at DESC, l.id DESC LIMIT 1)
		FROM branches br WHERE br.id=$1`, branchID).Scan(&b.Level, &mins, &b.Since)
	if isNoRows(err) {
		return b, ErrNotFound
	}
	for _, m := range mins {
		b.Minutes = append(b.Minutes, int(m))
	}
	return b, err
}

// logBusy writes down the minutes from now on, for the orders accepted from now.
func logBusy(ctx context.Context, tx pgx.Tx, branchID int64, actor Actor) error {
	_, err := tx.Exec(ctx, `INSERT INTO branch_busy_log (branch_id, level, minutes, by_user)
		SELECT id, busy_level, busy_minutes[busy_level + 1], $2 FROM branches WHERE id=$1`, branchID, actor.ID)
	return err
}

// SetBusy says how busy the store is now (Q14): the desk's colours and the
// time customers are told change from now on; no money does (PS7).
func (a *App) SetBusy(ctx context.Context, branchID int64, level int, actor Actor) (*DispatchBusy, error) {
	if level < 0 || level >= len(BusyLevels) {
		return nil, ErrValidation("level is 0 (quiet) to 3 (very busy)")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var was int
		if err := tx.QueryRow(ctx, `SELECT busy_level FROM branches WHERE id=$1 FOR UPDATE`, branchID).Scan(&was); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		if was == level {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE branches SET busy_level=$2 WHERE id=$1`, branchID, level); err != nil {
			return err
		}
		if err := logBusy(ctx, tx, branchID, actor); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, actor, "dispatch.busy", map[string]any{"level": BusyLevels[level], "was": BusyLevels[was]}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID})
	})
	if err != nil {
		return nil, err
	}
	b, err := readBusy(ctx, a.DB, branchID)
	return &b, err
}

// SetBusyMinutes sets what each level adds (the owner's, Q14): −60 to 120
// minutes, each level no fewer than the one before.
func (a *App) SetBusyMinutes(ctx context.Context, branchID int64, minutes []int, actor Actor) error {
	if err := checkBusyMinutes(minutes); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error { return setBusyMinutesTx(ctx, tx, branchID, minutes, actor) })
}

func checkBusyMinutes(minutes []int) error {
	if len(minutes) != len(BusyLevels) {
		return ErrValidation("four levels: quiet, normal, busy, very busy")
	}
	for i, m := range minutes {
		if m < -60 || m > 120 {
			return ErrValidation("a level adds −60 to 120 minutes")
		}
		if i > 0 && m < minutes[i-1] {
			return ErrValidation("a busier level adds no fewer minutes")
		}
	}
	return nil
}

func setBusyMinutesTx(ctx context.Context, tx pgx.Tx, branchID int64, minutes []int, actor Actor) error {
	var was []int32
	if err := tx.QueryRow(ctx, `SELECT busy_minutes FROM branches WHERE id=$1 FOR UPDATE`, branchID).Scan(&was); err != nil {
		if isNoRows(err) {
			return ErrNotFound
		}
		return err
	}
	same := len(was) == len(minutes)
	for i := range was {
		same = same && int(was[i]) == minutes[i]
	}
	if same {
		return nil
	}
	if _, err := tx.Exec(ctx, `UPDATE branches SET busy_minutes=$2 WHERE id=$1`, branchID, minutes); err != nil {
		return err
	}
	if err := logBusy(ctx, tx, branchID, actor); err != nil {
		return err
	}
	if err := audit(ctx, tx, branchID, 0, actor, "dispatch.busy_minutes", map[string]any{"minutes": minutes}); err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: branchID})
}

// busyAtSQL is the minutes how busy the store was when the order was
// accepted adds to its promise (the log; 0 before any).
const busyAtSQL = `COALESCE((SELECT l.minutes FROM branch_busy_log l WHERE l.branch_id = o.branch_id
	AND l.at <= COALESCE(o.accepted_at, o.created_at) ORDER BY l.at DESC, l.id DESC LIMIT 1), 0)`
