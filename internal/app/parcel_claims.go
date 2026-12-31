package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// Claims (理赔, docs/PARCEL_DESIGN.md §5.7, JY12, BALANCE_CHECK.md W26–W27):
// a shipment lost on the way, or boxes that came broken or short. The
// customer asks (lost: while it is on its way; broken or short: within the
// store's claim days after getting it), the store is offered an amount
// (insured: what the parcels were declared at; not insured: the freight
// times the line's multiple, never more than what they were declared at)
// and pays it into the customer's balance at the store (journal
// claim_credit) or outside the system (only recorded), or refuses. A claim
// never changes the order's money; a lost shipment's own money goes back by
// a refund, as any order's. A payment into the balance the customer has not
// spent may be turned into cash later (claim_revoke).

// acctClaim is the store's side of what it paid into balances for claims
// (门店的赔付支出, ≤ 0).
const acctClaim = "store_claim"

const claimPhotosMax = 6

// ParcelClaim is a claim as the customer or the store sees it.
type ParcelClaim struct {
	ID        int64   `json:"id"`
	OrderID   int64   `json:"order_id,omitempty"` // the store's only (docs/ORDER_NO_DESIGN.md §5.2)
	PublicNo  string  `json:"public_no"`
	Kind      string  `json:"kind"`
	ParcelIDs []int64 `json:"parcel_ids"`
	Note      string  `json:"note"`
	Asked     int64   `json:"asked"`
	// Suggested and how it was worked out (JY12): insured, declared_cny,
	// cny_rate, declared, freight, times.
	Suggested   int64          `json:"suggested"`
	SuggestCalc map[string]any `json:"suggest_calc"`
	Currency    string         `json:"currency"`
	// Status is open, paid, refused or withdrawn; Method balance or
	// offline (OfflineWay cash, transfer or other); Revoked what of a
	// payment into the balance was turned into cash after.
	Status     string           `json:"status"`
	Amount     int64            `json:"amount"`
	Method     string           `json:"method"`
	OfflineWay string           `json:"offline_way"`
	Reason     string           `json:"reason"`
	Revoked    int64            `json:"revoked"`
	CreatedAt  time.Time        `json:"created_at"`
	DecidedAt  *time.Time       `json:"decided_at"`
	Photos     []ParcelPhotoRef `json:"photos"`
	// for the store
	BranchID      int64  `json:"-"`
	CustomerID    int64  `json:"-"`
	CustomerName  string `json:"customer_name,omitempty"`
	CustomerPhone string `json:"customer_phone,omitempty"`
	Mark          string `json:"mark,omitempty"`
	// CanBalance: the customer has an account the store can pay into.
	CanBalance bool `json:"can_balance"`
	memberID   int64
}

const claimCols = `c.id, c.order_id, o.public_no, c.kind, c.parcel_ids, c.note, c.asked, c.suggested, c.suggest_calc, c.currency,
	c.status, c.amount, c.method, c.offline_way, c.reason, c.revoked, c.created_at, c.decided_at, c.branch_id,
	COALESCE(c.customer_id, 0), o.customer_name, o.customer_phone, s.member_id`

const claimFrom = ` FROM parcel_claims c JOIN orders o ON o.id = c.order_id JOIN parcel_shipments s ON s.order_id = c.order_id`

func queryClaims(ctx context.Context, q Querier, where string, args ...any) ([]*ParcelClaim, error) {
	rows, err := q.Query(ctx, `SELECT `+claimCols+claimFrom+` WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	out := []*ParcelClaim{}
	byID := map[int64]*ParcelClaim{}
	var ids, members []int64
	for rows.Next() {
		c := &ParcelClaim{Photos: []ParcelPhotoRef{}}
		var calc []byte
		if err := rows.Scan(&c.ID, &c.OrderID, &c.PublicNo, &c.Kind, &c.ParcelIDs, &c.Note, &c.Asked, &c.Suggested, &calc, &c.Currency,
			&c.Status, &c.Amount, &c.Method, &c.OfflineWay, &c.Reason, &c.Revoked, &c.CreatedAt, &c.DecidedAt, &c.BranchID,
			&c.CustomerID, &c.CustomerName, &c.CustomerPhone, &c.memberID); err != nil {
			rows.Close()
			return nil, err
		}
		_ = json.Unmarshal(calc, &c.SuggestCalc)
		c.CanBalance = c.CustomerID != 0
		out = append(out, c)
		byID[c.ID] = c
		ids = append(ids, c.ID)
		members = append(members, c.memberID)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(out) == 0 {
		return out, err
	}
	marks, err := marksOf(ctx, q, members)
	if err != nil {
		return nil, err
	}
	for _, c := range out {
		c.Mark = marks[c.memberID]
	}
	prow, err := q.Query(ctx, `SELECT id, claim_id, kind FROM parcel_photos WHERE claim_id = ANY($1) ORDER BY id`, ids)
	if err != nil {
		return nil, err
	}
	defer prow.Close()
	for prow.Next() {
		var ph ParcelPhotoRef
		var cid int64
		if err := prow.Scan(&ph.ID, &cid, &ph.Kind); err != nil {
			return nil, err
		}
		byID[cid].Photos = append(byID[cid].Photos, ph)
	}
	return out, prow.Err()
}

// forCustomer leaves out what only the store sees.
func (c *ParcelClaim) forCustomer() {
	c.CustomerName, c.CustomerPhone, c.Mark, c.OrderID = "", "", "", 0
}

// loadClaims puts each shipment's claim on its order: the one being
// handled or paid, else the latest; and whether one may be asked for now.
func loadClaims(ctx context.Context, q Querier, byID map[int64]*Order, byShip map[int64]*ParcelInfo) error {
	ids := make([]int64, 0, len(byShip))
	for id := range byShip {
		ids = append(ids, id)
	}
	list, err := queryClaims(ctx, q, `c.order_id = ANY($1) ORDER BY c.status IN ('open', 'paid'), c.id`, ids)
	if err != nil {
		return err
	}
	for _, c := range list {
		byShip[c.OrderID].Claim = c // the last one wins: open or paid, else the latest
	}
	for id, p := range byShip {
		o := byID[id]
		kind, _, err := claimKinds(ctx, q, o, p)
		if err != nil {
			return err
		}
		p.ClaimOpen = len(kind) > 0 && (p.Claim == nil || (p.Claim.Status != "open" && p.Claim.Status != "paid"))
	}
	return nil
}

// claimKinds is what may be claimed for a shipment now: lost while it is on
// its way, broken or short within the store's claim days after it was
// taken; and until when (nil: no end).
func claimKinds(ctx context.Context, q Querier, o *Order, p *ParcelInfo) ([]string, *time.Time, error) {
	if p.Kind != shipShip || o.AcceptanceStatus != "accepted" {
		return nil, nil, nil
	}
	done := o.FulfillmentStatus == "picked_up" || o.FulfillmentStatus == "delivered"
	switch {
	case done && o.CompletedAt != nil:
		set, err := parcelSettings(ctx, q, o.BranchID)
		if err != nil {
			return nil, nil, err
		}
		until := o.CompletedAt.AddDate(0, 0, set.ClaimDays)
		if time.Now().After(until) {
			return nil, nil, nil
		}
		return []string{"damaged", "missing"}, &until, nil
	case !done && (p.Status == "departed" || p.Status == "arrived"):
		return []string{"lost"}, nil, nil
	}
	return nil, nil, nil
}

// claimSuggest is what the store is offered for parcels of a shipment
// (JY12), and how it was worked out.
func claimSuggest(ctx context.Context, q Querier, orderID int64, parcelIDs []int64) (int64, map[string]any, error) {
	var insured bool
	var times int
	var freight, insRate, rate, declaredCny int64
	if err := q.QueryRow(ctx, `SELECT s.insure, COALESCE((s.line_snap->>'lost_times')::int, 0),
		COALESCE((SELECT sum(i.line_total) FROM order_items i WHERE i.order_id = s.order_id AND i.fee_kind = 'freight'), 0),
		COALESCE((SELECT (i.fee_calc->>'cny_rate')::bigint FROM order_items i WHERE i.order_id = s.order_id
			AND i.fee_kind = 'insurance' ORDER BY i.id LIMIT 1), 0),
		COALESCE((b.parcel_settings->>'cny_rate')::bigint, 0),
		(SELECT COALESCE(sum(p.value_cny), 0) FROM parcels p WHERE p.shipment_id = s.order_id AND p.id = ANY($2))
		FROM parcel_shipments s JOIN branches b ON b.id = s.branch_id WHERE s.order_id=$1`, orderID, parcelIDs).
		Scan(&insured, &times, &freight, &insRate, &rate, &declaredCny); err != nil {
		return 0, nil, err
	}
	// insured at the rate the insurance was priced at; otherwise today's
	if insured && insRate > 0 {
		rate = insRate
	}
	var declared int64
	if rate > 0 {
		d, err := pricing.Convert(declaredCny, rate)
		if err != nil {
			return 0, nil, err
		}
		declared = d
	}
	s, err := pricing.ClaimSuggest(insured, declared, freight, times)
	if err != nil {
		return 0, nil, err
	}
	return s, map[string]any{"insured": insured, "declared_cny": declaredCny, "cny_rate": rate, "declared": declared,
		"freight": freight, "times": times}, nil
}

// ClaimInput is a claim asked for.
type ClaimInput struct {
	// Kind is lost (the whole shipment), damaged or missing (the parcels
	// named).
	Kind      string  `json:"kind"`
	ParcelIDs []int64 `json:"parcel_ids"`
	Note      string  `json:"note"`
	// Asked is what the customer would like, 0 for none said.
	Asked int64 `json:"asked"`
}

// FileClaim is the customer asking for a claim on their shipment.
func (a *App) FileClaim(ctx context.Context, token, phone string, in ClaimInput) (*ParcelClaim, error) {
	orderID, err := parcelByToken(ctx, a.DB, token, phone)
	if err != nil {
		return nil, err
	}
	var customerID int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM customers WHERE phone=$1`, phone).Scan(&customerID); err != nil {
		return nil, wrap("customer", err)
	}
	c, err := a.fileClaim(ctx, 0, orderID, in, Actor{Type: "customer", ID: customerID})
	if c != nil {
		c.forCustomer()
	}
	return c, err
}

// StaffFileClaim is the store writing a claim down for its customer (one
// it found lost, say).
func (a *App) StaffFileClaim(ctx context.Context, branchID, orderID int64, in ClaimInput, actor Actor) (*ParcelClaim, error) {
	return a.fileClaim(ctx, branchID, orderID, in, actor)
}

func (a *App) fileClaim(ctx context.Context, branchID, orderID int64, in ClaimInput, actor Actor) (*ParcelClaim, error) {
	in.Note = strings.TrimSpace(in.Note)
	if len([]rune(in.Note)) > 500 || in.Asked < 0 || in.Asked > 100_000_000_00 {
		return nil, ErrValidation("invalid claim")
	}
	if in.Kind != "lost" && in.Kind != "damaged" && in.Kind != "missing" {
		return nil, ErrValidation("lost, damaged or missing")
	}
	var claimID int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		o, s, err := lockShipment(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if branchID != 0 && s.BranchID != branchID {
			return ErrNotFound
		}
		orders, err := queryOrders(ctx, tx, `o.id=$1`, orderID)
		if err != nil {
			return err
		}
		ord := orders[0]
		kinds, _, err := claimKinds(ctx, tx, ord, ord.Parcel)
		if err != nil {
			return err
		}
		// the store writes down a broken or short one after its days too
		if actor.Type != "customer" && ord.Parcel.Kind == shipShip && o.Acceptance == "accepted" &&
			(o.Fulfillment == "picked_up" || o.Fulfillment == "delivered") {
			kinds = []string{"damaged", "missing"}
		}
		if !slices.Contains(kinds, in.Kind) {
			return Err(http.StatusConflict, "CLAIM_NOT_OPEN", "this can not be claimed for this shipment now")
		}
		all := make([]int64, 0, len(ord.Parcel.Parcels))
		for _, p := range ord.Parcel.Parcels {
			all = append(all, p.ID)
		}
		ids := slices.Compact(slices.Sorted(slices.Values(in.ParcelIDs)))
		if in.Kind == "lost" || len(ids) == 0 {
			ids = all // a lost shipment is lost whole
		}
		for _, id := range ids {
			if !slices.Contains(all, id) {
				return ErrValidation("choose parcels of this shipment")
			}
		}
		sug, calc, err := claimSuggest(ctx, tx, orderID, ids)
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(calc)
		var cust *int64
		if err := tx.QueryRow(ctx, `SELECT customer_id FROM orders WHERE id=$1`, orderID).Scan(&cust); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO parcel_claims (branch_id, order_id, customer_id, kind, parcel_ids, note, asked, suggested,
			suggest_calc, currency) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`, s.BranchID, orderID, cust, in.Kind, ids,
			in.Note, in.Asked, sug, raw, ord.Currency).Scan(&claimID)
		if isUnique(err, "parcel_claims_order") {
			return Err(http.StatusConflict, "CLAIM_EXISTS", "this shipment has a claim already")
		} else if err != nil {
			return err
		}
		if err := parcelEvent(ctx, tx, s.BranchID, "order", orderID, "claim", "asked:"+in.Kind, actor); err != nil {
			return err
		}
		if err := audit(ctx, tx, s.BranchID, orderID, actor, "parcel.claim_asked", map[string]any{"claim": claimID, "kind": in.Kind,
			"parcels": ids, "asked": in.Asked, "suggested": sug}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: orderID})
	})
	if err != nil {
		return nil, err
	}
	return a.claimOf(ctx, a.DB, claimID)
}

func (a *App) claimOf(ctx context.Context, q Querier, id int64) (*ParcelClaim, error) {
	list, err := queryClaims(ctx, q, `c.id=$1`, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return list[0], nil
}

// customerClaim is the customer's own claim, by their order's link.
func customerClaim(ctx context.Context, q Querier, token, phone string, claimID int64) (int64, error) {
	orderID, err := parcelByToken(ctx, q, token, phone)
	if err != nil {
		return 0, err
	}
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM parcel_claims WHERE id=$1 AND order_id=$2)`, claimID, orderID).Scan(&ok); err != nil {
		return 0, err
	}
	if !ok {
		return 0, ErrNotFound
	}
	return orderID, nil
}

// WithdrawClaim is the customer taking back a claim not decided yet.
func (a *App) WithdrawClaim(ctx context.Context, token, phone string, claimID int64) error {
	orderID, err := customerClaim(ctx, a.DB, token, phone, claimID)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var branchID int64
		err := tx.QueryRow(ctx, `UPDATE parcel_claims SET status='withdrawn', decided_at=now() WHERE id=$1 AND status='open'
			RETURNING branch_id`, claimID).Scan(&branchID)
		if isNoRows(err) {
			return ErrInvalidState("only a claim not decided yet")
		} else if err != nil {
			return err
		}
		if err := parcelEvent(ctx, tx, branchID, "order", orderID, "claim", "withdrawn", Actor{Type: "customer"}); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, orderID, Actor{Type: "customer"}, "parcel.claim_withdrawn", map[string]any{"claim": claimID}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID})
	})
}

// AddClaimPhoto keeps a photo of what came broken or short (the customer,
// while the claim is open) or of a payment made outside the system (the
// store, kind payout).
func (a *App) AddClaimPhoto(ctx context.Context, branchID, claimID int64, kind string, up Upload) error {
	if up.Token == "" && !isJPEG(up.Data, ProofMaxBytes) {
		return ErrValidation("the photo must be a JPEG of at most 600 KB")
	}
	var status, method string
	var n int
	err := a.DB.QueryRow(ctx, `SELECT c.branch_id, c.status, c.method, (SELECT count(*) FROM parcel_photos f WHERE f.claim_id = c.id)
		FROM parcel_claims c WHERE c.id=$1 AND ($2 = 0 OR c.branch_id = $2)`, claimID, branchID).Scan(&branchID, &status, &method, &n)
	if isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	switch {
	case kind == "damage" && status != "open":
		return ErrInvalidState("photos are added while the claim is open")
	case kind == "payout" && method != "offline":
		return ErrInvalidState("a receipt is for a claim paid outside the system")
	case kind != "damage" && kind != "payout":
		return ErrValidation("damage or payout")
	case n >= claimPhotosMax:
		return Err(http.StatusConflict, "TOO_MANY_PHOTOS", "a claim keeps at most 6 photos")
	}
	f, err := a.placePhoto(ctx, "parcel_photo", branchID, up)
	if err != nil {
		return err
	}
	// counted again under the claim's lock: photos sent at once do not all
	// get in under the cap (review 5b80f72 B15a-15)
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM parcel_photos f WHERE f.claim_id = c.id)
			FROM parcel_claims c WHERE c.id=$1 FOR UPDATE`, claimID).Scan(&n); err != nil {
			return err
		}
		if n >= claimPhotosMax {
			return Err(http.StatusConflict, "TOO_MANY_PHOTOS", "a claim keeps at most 6 photos")
		}
		_, err := tx.Exec(ctx, `INSERT INTO parcel_photos (branch_id, claim_id, kind, image, object, small, small_object) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			branchID, claimID, kind, f.Data, f.Object, f.Small, f.SmallObject)
		return err
	})
}

// CustomerClaimPhoto is AddClaimPhoto for the customer, by their order's link.
func (a *App) CustomerClaimPhoto(ctx context.Context, token, phone string, claimID int64, up Upload) error {
	if _, err := customerClaim(ctx, a.DB, token, phone, claimID); err != nil {
		return err
	}
	return a.AddClaimPhoto(ctx, 0, claimID, "damage", up)
}

// ParcelClaims lists the store's claims: open (the oldest first), paid,
// refused, or all.
func (a *App) ParcelClaims(ctx context.Context, branchID int64, status string) ([]*ParcelClaim, error) {
	switch status {
	case "open":
		return queryClaims(ctx, a.DB, `c.branch_id=$1 AND c.status='open' ORDER BY c.created_at`, branchID)
	case "paid", "refused", "withdrawn":
		return queryClaims(ctx, a.DB, `c.branch_id=$1 AND c.status=$2 ORDER BY c.decided_at DESC LIMIT 200`, branchID, status)
	case "", "all":
		return queryClaims(ctx, a.DB, `c.branch_id=$1 ORDER BY c.created_at DESC LIMIT 200`, branchID)
	}
	return nil, ErrValidation("invalid view")
}

// ClaimDecision is the store paying (how much and how) or refusing a claim.
type ClaimDecision struct {
	Pay        bool   `json:"pay"`
	Amount     int64  `json:"amount"`
	Method     string `json:"method"`
	OfflineWay string `json:"offline_way"`
	// Reason is required to refuse, or to pay other than suggested.
	Reason  string `json:"reason"`
	IdemKey string `json:"-"`
}

type claimRecord struct {
	ClaimID int64 `json:"claim_id"`
}

// DecideClaim is the store paying or refusing a claim. Paid into the
// balance, it is the journal claim_credit (the customer's balance +x, the
// store's claims −x); paid outside the system, it is only written down.
// Paying for a shipment lost before it was paid for ends its order: the
// boxes will not come, nothing is collected.
func (a *App) DecideClaim(ctx context.Context, branchID, claimID int64, in ClaimDecision, actor Actor) (*ParcelClaim, error) {
	in.Reason = strings.TrimSpace(in.Reason)
	if len([]rune(in.Reason)) > 300 {
		return nil, ErrValidation("reason too long")
	}
	if in.Pay {
		if in.Amount <= 0 || in.Amount > 100_000_000_00 {
			return nil, ErrValidation("enter what is paid")
		}
		switch {
		case in.Method == "balance":
			in.OfflineWay = ""
		case in.Method == "offline" && slices.Contains([]string{"cash", "transfer", "other"}, in.OfflineWay):
		default:
			return nil, ErrValidation("into the balance, or outside the system: cash, transfer or other")
		}
	} else if in.Reason == "" {
		return nil, ErrValidation("say why the claim is refused")
	}
	if in.IdemKey == "" || len(in.IdemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("parcel_claim:%d", claimID)
		var rec claimRecord
		if done, err := idemBegin(ctx, tx, scope, in.IdemKey, hashJSON(in), &rec); err != nil || done {
			return err
		}
		var orderID, cust int64
		var status, kind, currency string
		var suggested int64
		// the order first, then the customer's balance: the order every
		// order's own action keeps, so paying a claim while the order is
		// refunded does not deadlock (review 5b80f72 B15a-12)
		if err := tx.QueryRow(ctx, `SELECT order_id FROM parcel_claims WHERE id=$1 AND branch_id=$2`, claimID, branchID).Scan(&orderID); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT order_id, COALESCE(customer_id, 0), status, kind, currency, suggested FROM parcel_claims
			WHERE id=$1 AND branch_id=$2 FOR UPDATE`, claimID, branchID).Scan(&orderID, &cust, &status, &kind, &currency, &suggested); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		if status != "open" {
			return ErrInvalidState("the claim is decided already")
		}
		if in.Pay && in.Amount != suggested && in.Reason == "" {
			return ErrValidation("say why it is not the amount suggested")
		}
		var by *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		event := "parcel_claim_declined"
		if !in.Pay {
			if _, err := tx.Exec(ctx, `UPDATE parcel_claims SET status='refused', reason=$2, decided_at=now(), decided_by=$3 WHERE id=$1`,
				claimID, in.Reason, by); err != nil {
				return err
			}
		} else {
			var journalID *int64
			if in.Method == "balance" {
				if cust == 0 {
					return Err(http.StatusConflict, "NO_ACCOUNT", "the customer has no account here: pay outside the system")
				}
				acct, err := claimCreditAccount(ctx, tx, branchID, cust, currency)
				if err != nil {
					return err
				}
				if acct.Frozen {
					return Err(http.StatusConflict, "CREDIT_FROZEN", "this store balance is frozen")
				}
				store, err := walletAccount(ctx, tx, acctClaim, branchID, 0, currency)
				if err != nil {
					return err
				}
				id, _, err := postJournal(ctx, tx, journal{Kind: "claim_credit", Idem: fmt.Sprintf("claim_credit:%d", claimID),
					BranchID: branchID, Currency: currency, OrderID: orderID, Actor: actor, Note: in.Reason},
					posting{acct.ID, in.Amount}, posting{store.ID, -in.Amount})
				if err != nil {
					return err
				}
				journalID = &id
			}
			if _, err := tx.Exec(ctx, `UPDATE parcel_claims SET status='paid', amount=$2, method=$3, offline_way=$4, reason=$5,
				journal_id=$6, decided_at=now(), decided_by=$7 WHERE id=$1`, claimID, in.Amount, in.Method, in.OfflineWay, in.Reason,
				journalID, by); err != nil {
				return err
			}
			event = "parcel_claim_paid"
			// lost before it was paid for: the order ends, nothing to collect
			if kind == "lost" {
				if o.Acceptance == "accepted" && o.Payment != "paid" {
					if err := a.closeOrder(ctx, tx, o, "cancelled", "parcel_lost", actor); err != nil {
						return err
					}
				}
			}
		}
		if err := parcelEvent(ctx, tx, branchID, "order", orderID, "claim", map[bool]string{true: "paid", false: "refused"}[in.Pay],
			actor); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, orderID, actor, "parcel.claim_decided", map[string]any{"claim": claimID, "pay": in.Pay,
			"amount": in.Amount, "method": in.Method, "way": in.OfflineWay, "suggested": suggested, "reason": in.Reason}); err != nil {
			return err
		}
		if err := a.notifyCustomer(ctx, tx, orderID, event); err != nil {
			return err
		}
		if err := idemSave(ctx, tx, scope, in.IdemKey, claimRecord{ClaimID: claimID}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID})
	})
	if err != nil {
		return nil, err
	}
	return a.claimOf(ctx, a.DB, claimID)
}

// ClaimRevoke turns some of a claim paid into the balance into money given
// outside the system: what the customer has not spent of it.
type ClaimRevoke struct {
	Amount  int64  `json:"amount"`
	Way     string `json:"way"`
	IdemKey string `json:"-"`
}

type revokeRecord struct {
	RevokeID int64 `json:"revoke_id"`
}

// RevokeClaim takes back from the customer's balance what of a claim paid
// into it the store gave in cash after all (journal claim_revoke: the
// balance −y, the store's claims +y).
func (a *App) RevokeClaim(ctx context.Context, branchID, claimID int64, in ClaimRevoke, actor Actor) (*ParcelClaim, error) {
	if in.Amount <= 0 || !slices.Contains([]string{"cash", "transfer", "other"}, in.Way) {
		return nil, ErrValidation("enter how much was given back, and how: cash, transfer or other")
	}
	if in.IdemKey == "" || len(in.IdemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("parcel_claim_revoke:%d", claimID)
		var rec revokeRecord
		if done, err := idemBegin(ctx, tx, scope, in.IdemKey, hashJSON(in), &rec); err != nil || done {
			return err
		}
		var orderID, cust, amount, revoked int64
		var status, method, currency string
		if err := tx.QueryRow(ctx, `SELECT order_id, COALESCE(customer_id, 0), amount, revoked, status, method, currency
			FROM parcel_claims WHERE id=$1 AND branch_id=$2`, claimID, branchID).
			Scan(&orderID, &cust, &amount, &revoked, &status, &method, &currency); err != nil {
			if isNoRows(err) {
				return ErrNotFound
			}
			return err
		}
		if status != "paid" || method != "balance" {
			return ErrInvalidState("only a claim paid into the balance")
		}
		// the customer's balance first, then the claim (as every change
		// to a balance queues on the customer)
		acct, err := claimCreditAccount(ctx, tx, branchID, cust, currency)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT amount, revoked FROM parcel_claims WHERE id=$1 FOR UPDATE`, claimID).Scan(&amount, &revoked); err != nil {
			return err
		}
		if in.Amount > amount-revoked {
			return Err(http.StatusUnprocessableEntity, "REVOKE_TOO_MUCH", "more than is left of the claim paid into the balance")
		}
		store, err := walletAccount(ctx, tx, acctClaim, branchID, 0, currency)
		if err != nil {
			return err
		}
		var rid int64
		if err := tx.QueryRow(ctx, `SELECT nextval(pg_get_serial_sequence('parcel_claim_revokes', 'id'))`).Scan(&rid); err != nil {
			return err
		}
		jid, _, err := postJournal(ctx, tx, journal{Kind: "claim_revoke", Idem: fmt.Sprintf("claim_revoke:%d", rid), BranchID: branchID,
			Currency: currency, OrderID: orderID, Actor: actor, Note: in.Way}, posting{acct.ID, -in.Amount}, posting{store.ID, in.Amount})
		if err != nil {
			return err
		}
		var by *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		if _, err := tx.Exec(ctx, `INSERT INTO parcel_claim_revokes (id, claim_id, amount, way, journal_id, created_by)
			VALUES ($1,$2,$3,$4,$5,$6)`, rid, claimID, in.Amount, in.Way, jid, by); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE parcel_claims SET revoked = revoked + $2 WHERE id=$1`, claimID, in.Amount); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, orderID, actor, "parcel.claim_revoked", map[string]any{"claim": claimID, "revoke": rid,
			"amount": in.Amount, "way": in.Way}); err != nil {
			return err
		}
		if err := idemSave(ctx, tx, scope, in.IdemKey, revokeRecord{RevokeID: rid}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID})
	})
	if err != nil {
		return nil, err
	}
	return a.claimOf(ctx, a.DB, claimID)
}

// ---- the books (BALANCE_CHECK.md W26, W27) and the money (JY12) ----

// checkClaims checks the claims against the books: each claim paid into a
// balance has exactly one claim_credit of its amount, from the store's
// claims to the customer's balance at the store; what was turned into cash
// has its claim_revoke each and is not more than was paid (W26); and each
// store's claims account is what its claims paid into balances less what
// was turned into cash (W27).
func checkClaims(ctx context.Context, q Querier) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	if err := rowsEach(ctx, q, `SELECT c.id, c.status, c.method, c.amount, c.revoked, COALESCE(c.customer_id, 0),
			(SELECT count(*) FROM wallet_journals j WHERE j.kind = 'claim_credit' AND j.idem_key = 'claim_credit:' || c.id),
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = c.journal_id AND w.kind = 'store_credit' AND w.customer_id = c.customer_id
					AND w.branch_id = c.branch_id), 0),
			COALESCE((SELECT sum(p.amount) FROM wallet_postings p JOIN wallet_accounts w ON w.id = p.account_id
				WHERE p.journal_id = c.journal_id AND w.kind = 'store_claim'), 0),
			COALESCE((SELECT sum(r.amount) FROM parcel_claim_revokes r WHERE r.claim_id = c.id), 0),
			COALESCE((SELECT sum(p.amount) FROM parcel_claim_revokes r JOIN wallet_journals j ON j.id = r.journal_id AND j.kind = 'claim_revoke'
				JOIN wallet_postings p ON p.journal_id = j.id JOIN wallet_accounts w ON w.id = p.account_id
				WHERE r.claim_id = c.id AND w.kind = 'store_credit' AND w.customer_id = c.customer_id), 0),
			(SELECT j.kind FROM wallet_journals j WHERE j.id = c.journal_id)
		FROM parcel_claims c`, nil, func(r pgx.Rows) error {
		var id, amount, revoked, cust, n, credit, claim, revokes, back int64
		var status, method string
		var jkind *string
		if err := r.Scan(&id, &status, &method, &amount, &revoked, &cust, &n, &credit, &claim, &revokes, &back, &jkind); err != nil {
			return err
		}
		paidIn := status == "paid" && method == "balance"
		switch {
		case paidIn && (n != 1 || jkind == nil || *jkind != "claim_credit" || credit != amount || claim != -amount):
			fail("W26 claim %d paid %d into the balance: %d journals, the balance got %d, the store's claims %d", id, amount, n, credit, claim)
		case !paidIn && (n != 0 || jkind != nil):
			fail("W26 claim %d (%s, %s) has %d claim_credit journals", id, status, method, n)
		}
		if revoked != revokes || back != -revokes || revoked > amount || (revoked > 0 && !paidIn) {
			fail("W26 claim %d: %d of %d turned into cash, %d written down, the balance gave back %d", id, revoked, amount, revokes, -back)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, q, `SELECT COALESCE(w.branch_id, c.branch_id), COALESCE(w.currency, c.currency), COALESCE(w.balance, 0),
			COALESCE(c.net, 0)
		FROM (SELECT branch_id, currency, balance FROM wallet_accounts WHERE kind = 'store_claim') w
		FULL JOIN (SELECT branch_id, currency, sum(amount - revoked) AS net FROM parcel_claims
			WHERE status = 'paid' AND method = 'balance' GROUP BY 1, 2) c ON c.branch_id = w.branch_id AND c.currency = w.currency
		WHERE COALESCE(w.balance, 0) <> -COALESCE(c.net, 0)`, nil, func(r pgx.Rows) error {
		var branch, bal, net int64
		var cur string
		if err := r.Scan(&branch, &cur, &bal, &net); err != nil {
			return err
		}
		fail("W27 store %d (%s): claims account %d, its claims paid into balances %d", branch, cur, bal, net)
		return nil
	}); err != nil {
		return nil, err
	}
	// the journals of these kinds are all a claim's
	if err := rowsEach(ctx, q, `SELECT j.id, j.kind FROM wallet_journals j WHERE (j.kind = 'claim_credit'
			AND NOT EXISTS (SELECT 1 FROM parcel_claims c WHERE c.journal_id = j.id))
		OR (j.kind = 'claim_revoke' AND NOT EXISTS (SELECT 1 FROM parcel_claim_revokes r WHERE r.journal_id = j.id))`, nil,
		func(r pgx.Rows) error {
			var id int64
			var kind string
			if err := r.Scan(&id, &kind); err != nil {
				return err
			}
			fail("W26 journal %d (%s) belongs to no claim", id, kind)
			return nil
		}); err != nil {
		return nil, err
	}
	return bad, nil
}

// checkClaimSuggestions is JY12 on one order: each claim's suggestion is
// worked out again from what it kept, and what it kept is the shipment's.
func checkClaimSuggestions(ctx context.Context, q Querier, orderID int64) []string {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	rows, err := q.Query(ctx, `SELECT id, suggested, suggest_calc, parcel_ids FROM parcel_claims WHERE order_id=$1`, orderID)
	if err != nil {
		return []string{"JY12 read: " + err.Error()}
	}
	type claim struct {
		id, suggested int64
		calc          []byte
		parcels       []int64
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (claim, error) {
		var c claim
		return c, r.Scan(&c.id, &c.suggested, &c.calc, &c.parcels)
	})
	if err != nil {
		return []string{"JY12 read: " + err.Error()}
	}
	for _, c := range list {
		var k struct {
			Insured     bool  `json:"insured"`
			DeclaredCny int64 `json:"declared_cny"`
			Rate        int64 `json:"cny_rate"`
			Declared    int64 `json:"declared"`
			Freight     int64 `json:"freight"`
			Times       int   `json:"times"`
		}
		if err := json.Unmarshal(c.calc, &k); err != nil {
			fail("JY12 claim %d keeps no working", c.id)
			continue
		}
		declared := int64(0)
		if k.Rate > 0 {
			declared, _ = pricing.Convert(k.DeclaredCny, k.Rate)
		}
		s, err := pricing.ClaimSuggest(k.Insured, declared, k.Freight, k.Times)
		if err != nil || s != c.suggested || declared != k.Declared {
			fail("JY12 claim %d suggests %d, its working (%+v) comes to %d", c.id, c.suggested, k, s)
		}
		var freight, cny int64
		var insured bool
		if err := q.QueryRow(ctx, `SELECT s.insure,
			COALESCE((SELECT sum(i.line_total) FROM order_items i WHERE i.order_id = s.order_id AND i.fee_kind = 'freight'), 0),
			(SELECT COALESCE(sum(p.value_cny), 0) FROM parcels p WHERE p.shipment_id = s.order_id AND p.id = ANY($2))
			FROM parcel_shipments s WHERE s.order_id=$1`, orderID, c.parcels).Scan(&insured, &freight, &cny); err != nil {
			fail("JY12 claim %d: %v", c.id, err)
			continue
		}
		if insured != k.Insured || freight != k.Freight || cny != k.DeclaredCny {
			fail("JY12 claim %d worked on insured %v freight %d ¥%d, the shipment is %v %d ¥%d", c.id, k.Insured, k.Freight,
				k.DeclaredCny, insured, freight, cny)
		}
	}
	return bad
}

// claimCreditAccount is the customer's refund balance at a parcel store, the
// store's own: a claim paid into it is the store's claims account's
// (claim_credit), which a chain's shared wallet cannot take (W47; a parcel
// store keeps the merchant's wallet one per store, WALLET_PARCEL).
func claimCreditAccount(ctx context.Context, tx pgx.Tx, branchID, customerID int64, currency string) (*walletAcct, error) {
	if _, chain, err := walletBook(ctx, tx, branchID, currency); err != nil {
		return nil, err
	} else if chain {
		return nil, errWalletParcel
	}
	return walletAccount(ctx, tx, acctCredit, branchID, customerID, currency)
}
