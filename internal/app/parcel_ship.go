package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// Shipments (集运单, docs/PARCEL_DESIGN.md §4.6–4.7, §5.4): the customer
// (or the store for them) asks for parcels to be packed and sent on a line;
// the order (kind parcel, P-1024) is made then, without lines. The warehouse
// packs the boxes and quotes: the freight and the other fees become the
// order's fee lines, priced like any lines (§10.1). A quote holds its prices
// (JY9) until it expires; the customer may move to another line meanwhile.

// lineSnap is the line as a shipment was quoted on it (JY9).
type lineSnap struct {
	LineID      int64            `json:"line_id"`
	Version     int              `json:"version"`
	Name        string           `json:"name"`
	NameEn      string           `json:"name_en"`
	Mode        string           `json:"mode"`
	DaysMin     int              `json:"days_min"`
	DaysMax     int              `json:"days_max"`
	TaxIncluded bool             `json:"tax_included"`
	Customs     string           `json:"customs"`
	Plan        pricing.LinePlan `json:"plan"`
	FixedFee    int64            `json:"fixed_fee"`
	FixedName   string           `json:"fixed_name"`
	InsureBP    int              `json:"insure_bp"`
	InsureMin   int64            `json:"insure_min"`
	LostTimes   int              `json:"lost_times"`
}

func snapOf(l *ParcelLine) lineSnap {
	return lineSnap{LineID: l.ID, Version: l.Version, Name: l.Name, NameEn: l.NameEn, Mode: l.Mode, DaysMin: l.DaysMin,
		DaysMax: l.DaysMax, TaxIncluded: l.TaxIncluded, Customs: l.Customs, Plan: l.Plan, FixedFee: l.FixedFee,
		FixedName: l.FixedName, InsureBP: l.InsureBP, InsureMin: l.InsureMin, LostTimes: l.LostTimes}
}

// pickedExtra is an extra the customer asked for, at its price then; Done
// says the warehouse did it (only what was done is charged, JY6).
type pickedExtra struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	NameEn string `json:"name_en"`
	Price  int64  `json:"price"`
	Per    string `json:"per"`
	Done   bool   `json:"done"`
}

// shipRow is a shipment as read under its order's lock. Kind is ship, or
// return: a parcel sent back to its seller (退回卖家, no line, LineID 0).
type shipRow struct {
	OrderID, BranchID, MemberID, LineID int64
	Kind, Status                        string
	PointID                             *int64
	Extras                              []pickedExtra
	Insure                              bool
	DeclaredCny                         int64
	StorageTo                           time.Time
	QuotedAt, QuoteUntil, CommittedAt   *time.Time
	PayClaim                            []byte
	BatchID                             *int64
	Snap                                *lineSnap
	Phone                               string
}

func lockShipment(ctx context.Context, tx pgx.Tx, orderID int64) (*lockedOrder, *shipRow, error) {
	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return nil, nil, err
	}
	if o.Kind != KindParcel {
		return nil, nil, ErrNotFound
	}
	s := &shipRow{}
	var extras, snap []byte
	if err := tx.QueryRow(ctx, `SELECT s.order_id, s.branch_id, s.member_id, COALESCE(s.line_id, 0), s.kind, s.status, s.point_id,
		s.extras, s.insure, s.declared_cny, s.storage_to, s.quoted_at, s.quote_until, s.committed_at, s.pay_claim, s.batch_id, s.line_snap,
		o.customer_phone
		FROM parcel_shipments s JOIN orders o ON o.id = s.order_id WHERE s.order_id=$1 FOR UPDATE OF s`, orderID).Scan(
		&s.OrderID, &s.BranchID, &s.MemberID, &s.LineID, &s.Kind, &s.Status, &s.PointID, &extras, &s.Insure, &s.DeclaredCny, &s.StorageTo,
		&s.QuotedAt, &s.QuoteUntil, &s.CommittedAt, &s.PayClaim, &s.BatchID, &snap, &s.Phone); err != nil {
		if isNoRows(err) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, err
	}
	_ = json.Unmarshal(extras, &s.Extras)
	if len(snap) > 0 {
		s.Snap = &lineSnap{}
		if err := json.Unmarshal(snap, s.Snap); err != nil {
			return nil, nil, err
		}
	}
	return o, s, nil
}

// expired says the quote no longer holds: not paid (or promised) in time.
func (s *shipRow) expired(now time.Time) bool {
	return s.Status == "quoted" && s.CommittedAt == nil && s.QuoteUntil != nil && now.After(*s.QuoteUntil)
}

// ---- asking for packing ----

// PackRequest is a customer's request to pack parcels (§4.6).
type PackRequest struct {
	ParcelIDs []int64 `json:"parcel_ids"`
	LineID    int64   `json:"line_id"`
	// How is "pickup" at PointID, or "delivery" to the customer's AddressID
	// (staff: to the address typed, with its pin).
	How       string   `json:"how"`
	PointID   int64    `json:"point_id"`
	AddressID int64    `json:"address_id"`
	Address   string   `json:"address"`
	Unit      string   `json:"unit"`
	Lat       *float64 `json:"lat"`
	Lng       *float64 `json:"lng"`
	ExtraIDs  []int64  `json:"extra_ids"`
	Insure    bool     `json:"insure"`
	// Declared is what each parcel is said to hold and is worth (yuan cents);
	// a parcel left out keeps what was forecast.
	Declared []DeclaredInput `json:"declared"`
	Note     string          `json:"note"`
	Name     string          `json:"name"`
	Lang     string          `json:"lang"`
	// StaffNote and Source: the store asking for the customer (代客).
	StaffNote string `json:"staff_note"`
	Source    string `json:"source"`
	// Receiver is the receiver's name and ID number, for a line that needs
	// them (Q18): kept sealed.
	Receiver *ReceiverID `json:"receiver"`
	// OwnSite: asked for on the store's own page, set by the server. The
	// order's type says so either way (§21.2); the platform's fee goes by
	// where it really was (FW1).
	OwnSite bool `json:"-"`
}

// DeclaredInput is what one parcel is declared as.
type DeclaredInput struct {
	ParcelID int64  `json:"parcel_id"`
	Goods    string `json:"goods"`
	ValueCny int64  `json:"value_cny"`
}

// ParcelPlaced is a shipment just asked for: the customer gets its order
// number, the store's staff our running number too (ForCustomer,
// docs/ORDER_NO_DESIGN.md §5.2).
type ParcelPlaced struct {
	OrderID     int64  `json:"order_id,omitempty"`
	OrderNo     string `json:"order_no"`
	PublicNo    string `json:"public_no"`
	AccessToken string `json:"access_token"`
}

// ForCustomer leaves our running number of the order out.
func (p *ParcelPlaced) ForCustomer() *ParcelPlaced {
	if p != nil {
		p.OrderID = 0
	}
	return p
}

type parcelPlacedRecord struct {
	OrderID int64 `json:"order_id"`
}

// RequestPacking is the customer asking for parcels to be packed. A retry
// with the same key answers the same shipment.
func (a *App) RequestPacking(ctx context.Context, slug, try, phone, idemKey string, in PackRequest) (*ParcelPlaced, error) {
	if idemKey == "" || len(idemKey) > 100 {
		return nil, ErrValidation("Idempotency-Key header is required")
	}
	var out *ParcelPlaced
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, br, err := a.parcelStore(ctx, tx, slug, try)
		if err != nil {
			return err
		}
		scope := fmt.Sprintf("parcel:%d:%s", b.ID, phone)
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
		id, err := a.requestPacking(ctx, tx, b, br, m, phone, in, Actor{Type: "customer"})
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

// StaffRequestPacking asks for packing for a member (代客, §5.5).
func (a *App) StaffRequestPacking(ctx context.Context, branchID, memberID int64, in PackRequest, actor Actor) (*ParcelPlaced, error) {
	var out *ParcelPlaced
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, err := readBranch(ctx, tx, branchID)
		if err != nil {
			return err
		}
		m, err := scanMember(tx.QueryRow(ctx, `SELECT `+memberCols+` FROM store_members WHERE id=$1 AND branch_id=$2 AND status='active'`,
			memberID, branchID))
		if err != nil {
			return err
		}
		br, err := loadBrand(ctx, tx, branchID, m.BrandID)
		if err != nil {
			return err
		}
		if m.Phone == "" {
			return Err(http.StatusUnprocessableEntity, "PHONE_EMPTY", "the member needs a phone number")
		}
		id, err := a.requestPacking(ctx, tx, b, br, m, m.Phone, in, actor)
		if err != nil {
			return err
		}
		out, err = a.placedOut(ctx, tx, id)
		return err
	})
	return out, err
}

func (a *App) placedOut(ctx context.Context, q Querier, orderID int64) (*ParcelPlaced, error) {
	out := &ParcelPlaced{OrderID: orderID}
	var nonce []byte
	if err := q.QueryRow(ctx, `SELECT order_no, public_no, token_nonce FROM orders WHERE id=$1`, orderID).Scan(&out.OrderNo, &out.PublicNo, &nonce); err != nil {
		return nil, err
	}
	out.AccessToken = a.orderToken(nonce)
	return out, nil
}

func (a *App) requestPacking(ctx context.Context, tx pgx.Tx, b *Branch, br *Brand, m *Member, phone string, in PackRequest,
	actor Actor) (int64, error) {
	customer := actor.Type == "customer"
	// no new shipment while the merchant can only look for its fees (FW13);
	// the customer is not told why
	if b.FeeLocked {
		return 0, errStoreClosed
	}
	in.Note, in.Name, in.StaffNote = strings.TrimSpace(in.Note), strings.TrimSpace(in.Name), strings.TrimSpace(in.StaffNote)
	if len([]rune(in.Note)) > 300 || len([]rune(in.Name)) > 80 || len([]rune(in.StaffNote)) > 300 {
		return 0, ErrValidation("text too long")
	}
	if len(in.ParcelIDs) == 0 || len(in.ParcelIDs) > 200 {
		return 0, ErrValidation("choose the parcels to pack")
	}
	ids := slices.Compact(slices.Sorted(slices.Values(in.ParcelIDs)))
	set, err := parcelSettings(ctx, tx, b.ID)
	if err != nil {
		return 0, err
	}
	line, err := lineOf(ctx, tx, b.ID, in.LineID)
	if err == ErrNotFound || (err == nil && !line.Active) {
		return 0, ErrValidation("choose one of the store's lines")
	}
	if err != nil {
		return 0, err
	}
	if line.NeedsID {
		if in.Receiver == nil {
			return 0, Err(http.StatusUnprocessableEntity, "ID_NEEDED", "this line needs the receiver's name and ID number")
		}
		if err := in.Receiver.clean(); err != nil {
			return 0, err
		}
	}
	w, err := warehouseOf(ctx, tx, b.ID, line.WarehouseID)
	if err != nil {
		return 0, err
	}
	// a line of a warehouse the store closed is not offered (review
	// 5b80f72 B15a-17)
	if !w.Active {
		return 0, ErrValidation("choose one of the store's lines")
	}
	// the parcels, locked
	rows, err := tx.Query(ctx, `SELECT id, COALESCE(warehouse_id, 0), goods_type, weight_g, value_cny FROM parcels
		WHERE id = ANY($1) AND member_id=$2 AND status='stored' ORDER BY id FOR UPDATE`, ids, m.ID)
	if err != nil {
		return 0, err
	}
	var weight int64
	n := 0
	for rows.Next() {
		var id, wh, g int64
		var kind string
		var v int64
		if err := rows.Scan(&id, &wh, &kind, &g, &v); err != nil {
			rows.Close()
			return 0, err
		}
		n++
		weight += g
		if wh != line.WarehouseID {
			rows.Close()
			return 0, Err(http.StatusUnprocessableEntity, "OTHER_WAREHOUSE", "the line leaves from another warehouse than a parcel is in")
		}
		if !slices.Contains(line.Goods, kind) {
			rows.Close()
			return 0, Err(http.StatusUnprocessableEntity, "LINE_REFUSES_GOODS", "the line does not take one of the parcels' kind of goods")
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if n != len(ids) {
		return 0, Err(http.StatusConflict, "PARCEL_NOT_STORED", "a parcel is not at the warehouse, or is packed already")
	}
	if n < set.MinParcels || weight < set.MinWeightG {
		return 0, ErrD(http.StatusUnprocessableEntity, "BELOW_LEAST", "the store packs at least so many parcels or so much weight",
			map[string]any{"min_parcels": set.MinParcels, "min_weight_g": set.MinWeightG})
	}
	// what each parcel holds and is worth (§4.6 5.)
	for _, d := range in.Declared {
		d.Goods = strings.TrimSpace(d.Goods)
		if !slices.Contains(ids, d.ParcelID) || len([]rune(d.Goods)) > 60 || d.ValueCny < 0 || d.ValueCny > 10_000_000_000 {
			return 0, ErrValidation("invalid declaration")
		}
		if _, err := tx.Exec(ctx, `UPDATE parcels SET goods=COALESCE(NULLIF($2, ''), goods), value_cny=$3, updated_at=now() WHERE id=$1`,
			d.ParcelID, d.Goods, d.ValueCny); err != nil {
			return 0, err
		}
	}
	var declared int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(value_cny), 0) FROM parcels WHERE id = ANY($1)`, ids).Scan(&declared); err != nil {
		return 0, err
	}
	if in.Insure {
		if line.InsureBP == 0 || set.CnyRate == 0 {
			return 0, Err(http.StatusUnprocessableEntity, "NO_INSURANCE", "this line does not insure")
		}
		if declared == 0 {
			return 0, Err(http.StatusUnprocessableEntity, "DECLARE_VALUE", "say what the parcels are worth to insure them")
		}
	}
	// extras, at their prices now
	extras := []pickedExtra{}
	if len(in.ExtraIDs) > 0 {
		all, err := extrasOf(ctx, tx, b.ID, true)
		if err != nil {
			return 0, err
		}
		for _, id := range slices.Compact(slices.Sorted(slices.Values(in.ExtraIDs))) {
			i := slices.IndexFunc(all, func(x *ParcelExtra) bool { return x.ID == id })
			if i < 0 || (len(all[i].LineIDs) > 0 && !slices.Contains(all[i].LineIDs, line.ID)) {
				return 0, ErrValidation("choose the store's extras for this line")
			}
			x := all[i]
			extras = append(extras, pickedExtra{ID: x.ID, Name: x.Name, NameEn: x.NameEn, Price: x.Price, Per: x.Per})
		}
	}
	// how the customer gets the boxes
	var home *homePlace
	var pointID *int64
	serviceType, payMethod := "pickup", "pay_at_pickup"
	switch in.How {
	case "pickup":
		p, err := scanPoint(tx.QueryRow(ctx, `SELECT `+pointCols+` FROM parcel_points WHERE id=$1 AND branch_id=$2 AND active`, in.PointID, b.ID))
		if err == ErrNotFound {
			return 0, ErrValidation("choose one of the pickup points")
		}
		if err != nil {
			return 0, err
		}
		pointID = &p.ID
	case "delivery":
		bin := &BookingInput{AddressLine: in.Address, AddressUnit: in.Unit, Lat: in.Lat, Lng: in.Lng}
		if in.AddressID != 0 {
			bin.AddressID = &in.AddressID
		}
		if home, err = findHome(ctx, tx, b, phone, bin, customer); err != nil {
			return 0, err
		}
		serviceType, payMethod = "delivery", "cod"
	default:
		return 0, ErrValidation("say how the boxes are fetched: pickup or delivery")
	}
	if in.Name == "" {
		in.Name = m.Name
	}
	seq, err := counter(ctx, tx, b.ID, "parcel", "2000-01-01")
	if err != nil {
		return 0, err
	}
	publicNo := fmt.Sprintf("P-%d", seq)
	nonce := randomBytes(16)
	tax := b.taxConfig()
	channel, typ := "web", TypeWeb
	var placedBy *int64
	if !customer {
		channel, typ = "staff", TypeStaff
		if actor.ID != 0 {
			placedBy = &actor.ID
		}
	}
	source := ""
	if !customer {
		source = in.Source
		if !slices.Contains(OrderSources, source) {
			source = "other"
		}
	}
	var lat, lng *float64
	var fee int64
	if home != nil {
		lat, lng, fee = &home.Lat, &home.Lng, home.Fee
	}
	var orderID int64
	if err := tx.QueryRow(ctx, `INSERT INTO orders (merchant_id, branch_id, public_no, access_token_hash, token_nonce,
		channel, service_type, kind, customer_name, customer_phone, note, currency, subtotal, packaging_fee, delivery_fee,
		service_charge, tax_amount, tax_inclusive, tax_rate_bp, total, payment_method, acceptance_status, accepted_at,
		accept_deadline, service_charge_bp, brand_id, customer_lang, member_id, order_source, placed_by, staff_note, dest_lat, dest_lng)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'parcel',$8,$9,$10,$11,0,0,$12,0,0,$13,$14,$12,$15,'accepted',now(),now(),0,$16,$17,$18,$19,$20,$21,$22,$23)
		RETURNING id`,
		b.MerchantID, b.ID, publicNo, hashToken(a.orderToken(nonce)), nonce, channel, serviceType,
		in.Name, phone, in.Note, b.Currency, fee, tax.TaxInclusive, tax.TaxRateBP, payMethod, br.ID, langOrEmpty(in.Lang),
		m.ID, source, placedBy, in.StaffNote, lat, lng).Scan(&orderID); err != nil {
		return 0, wrap("insert parcel order", err)
	}
	if err := saveHome(ctx, tx, orderID, home); err != nil {
		return 0, err
	}
	if err := stampOrder(ctx, tx, orderID, orderNo{Type: typ, BizDate: time.Now().In(b.location()).Format("2006-01-02")}, ""); err != nil {
		return 0, err
	}
	if customer {
		// the customer's own shipment: in the mall or on the store's page (FW1)
		if err := snapOrderFee(ctx, tx, orderID, feeSource(in.OwnSite)); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE orders o SET customer_id = c.id FROM customers c WHERE o.id=$1 AND c.phone=$2`, orderID, phone); err != nil {
		return 0, err
	}
	src := "web"
	if !customer {
		src = "staff"
	}
	if _, err := tx.Exec(ctx, `INSERT INTO order_batches (order_id, seq, source, placed_by) VALUES ($1, 1, $2, $3)`,
		orderID, src, placedBy); err != nil {
		return 0, err
	}
	xs, _ := json.Marshal(extras)
	if _, err := tx.Exec(ctx, `INSERT INTO parcel_shipments (order_id, branch_id, member_id, line_id, point_id, extras, insure,
		declared_cny, note, storage_to) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, orderID, b.ID, m.ID, line.ID, pointID, xs,
		in.Insure, declared, in.Note, warehouseDay(w.Timezone, time.Now())); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE parcels SET status='packing', shipment_id=$2, updated_at=now() WHERE id = ANY($1)`, ids, orderID); err != nil {
		return 0, err
	}
	if line.NeedsID {
		if err := a.sealReceiver(ctx, tx, orderID, *in.Receiver); err != nil {
			return 0, err
		}
	}
	// the home fee alone until the boxes are packed
	if err := moneyEvent(ctx, tx, "parcel_requested", 0, actor); err != nil {
		return 0, err
	}
	if _, err := repriceParcel(ctx, tx, b, orderID, promoPolicy{at: time.Now()}, true); err != nil {
		return 0, err
	}
	if err := parcelEvent(ctx, tx, b.ID, "order", orderID, "requested", "", actor); err != nil {
		return 0, err
	}
	if err := audit(ctx, tx, b.ID, orderID, actor, "parcel.requested", map[string]any{"parcels": ids, "line": line.ID,
		"how": in.How, "extras": in.ExtraIDs, "insure": in.Insure, "declared_cny": declared}); err != nil {
		return 0, err
	}
	return orderID, notify(ctx, tx, Event{BranchID: b.ID, OrderID: orderID})
}

// repriceParcel prices a parcel order by pol and saves it; dropPromo lets
// it choose its promotion afresh.
func repriceParcel(ctx context.Context, tx pgx.Tx, b *Branch, orderID int64, pol promoPolicy, dropPromo bool) (Totals, error) {
	m, err := loadMoney(ctx, tx, orderID)
	if err != nil {
		return Totals{}, err
	}
	if dropPromo {
		m.Promo, m.PromoAmount = nil, 0
	}
	p, _, err := m.reprice(ctx, tx, b, nil, pol)
	if err != nil {
		return Totals{}, err
	}
	return p.Totals, saveMoney(ctx, tx, b, orderID, p, true)
}

// quotePolicy is a quote's (JY9, JY10): the best parcel promotion running
// now, chosen afresh.
func quotePolicy() promoPolicy { return promoPolicy{at: time.Now(), pick: true} }

// ---- the fee lines ----

// feeLine is one fee line of a shipment, and how it was worked out.
type feeLine struct {
	Kind   string
	Name   string
	NameEn string
	Unit   int64
	Qty    int
	Calc   map[string]any
}

func (f feeLine) total() int64 { return f.Unit * int64(f.Qty) }

// kg is grams as kilograms, without trailing zeros.
func kg(g int64) string { return strconv.FormatFloat(float64(g)/1000, 'f', -1, 64) }

// freightLines are the freight, the surcharge and the fixed fee of boxes on
// a line (JY1–JY6); the freight at the member's level's price when they are
// on one (JY13; lv nil: none).
func freightLines(snap lineSnap, boxes []pricing.Box, lv *ParcelLevel) ([]feeLine, pricing.FreightResult, error) {
	r, err := pricing.Freight(snap.Plan, boxes)
	if err != nil {
		return nil, r, freightErr(err)
	}
	if r.TooBig {
		return nil, r, Err(http.StatusUnprocessableEntity, "BOX_TOO_BIG", "a box is over the line's limits: split it or choose another line")
	}
	en := firstNonEmpty(snap.NameEn, snap.Name)
	what, whatEn := "计费 "+kg(r.ChargeG)+" kg", kg(r.ChargeG)+" kg charged"
	if snap.Plan.Calc == pricing.CalcVolume {
		m3 := strconv.FormatFloat(float64(r.CC)/1_000_000, 'f', -1, 64)
		what, whatEn = m3+" m³", m3+" m³"
	}
	calc := map[string]any{"plan": snap.Plan, "boxes": boxes, "charge_g": r.ChargeG, "cc": r.CC,
		"tier": r.Tier, "line_id": snap.LineID, "line_version": snap.Version}
	price := r.Freight
	if lv != nil {
		if price, err = pricing.LevelFreight(r.Freight, lv.RateBP); err != nil {
			return nil, r, freightErr(err)
		}
		calc["level"], calc["level_bp"], calc["list_freight"] = lv.Name, lv.RateBP, r.Freight
		what += "，" + lv.Name + " " + rateText(lv.RateBP) + "折"
		whatEn += fmt.Sprintf(", %s %s%% off", lv.Name, strconv.FormatFloat(float64(10000-lv.RateBP)/100, 'f', -1, 64))
	}
	out := []feeLine{{Kind: "freight", Name: "运费（" + snap.Name + "，" + what + "）", NameEn: "Freight (" + en + ", " + whatEn + ")",
		Unit: price, Qty: 1, Calc: calc}}
	if r.OverBoxes > 0 && snap.Plan.OverFee > 0 {
		out = append(out, feeLine{Kind: "over", Name: fmt.Sprintf("超重超长附加费 × %d 箱", r.OverBoxes),
			NameEn: fmt.Sprintf("Oversize surcharge × %d boxes", r.OverBoxes), Unit: snap.Plan.OverFee, Qty: r.OverBoxes,
			Calc: map[string]any{"over_boxes": r.OverBoxes, "over_fee": snap.Plan.OverFee}})
	}
	if snap.FixedFee > 0 {
		out = append(out, feeLine{Kind: "fixed", Name: snap.FixedName, NameEn: snap.FixedName, Unit: snap.FixedFee, Qty: 1,
			Calc: map[string]any{"fixed_fee": snap.FixedFee}})
	}
	return out, r, nil
}

// extraLines are the extras the warehouse did (JY6): per shipment once, per
// box for each box, per parcel for each parcel.
func extraLines(extras []pickedExtra, boxes, parcels int) []feeLine {
	out := []feeLine{}
	for _, x := range extras {
		if !x.Done || x.Price == 0 {
			continue
		}
		q := 1
		switch x.Per {
		case "box":
			q = boxes
		case "parcel":
			q = parcels
		}
		out = append(out, feeLine{Kind: "extra", Name: x.Name, NameEn: firstNonEmpty(x.NameEn, x.Name), Unit: x.Price, Qty: q,
			Calc: map[string]any{"extra_id": x.ID, "per": x.Per, "price": x.Price, "qty": q}})
	}
	return out
}

// storedParcel is a parcel of a shipment as storage is counted.
type storedParcel struct {
	ID     int64     `json:"id"`
	Stored time.Time `json:"stored"`
	Days   int       `json:"days"`
}

// storageLine is the storage past the free days (JY7), nil when none: each
// parcel's days from the day it came in to the day the shipment counts to,
// on the warehouse's clock.
func storageLine(set ParcelSettings, tz string, parcels []storedParcel, to time.Time) *feeLine {
	days := make([]int, len(parcels))
	for i := range parcels {
		parcels[i].Stored = warehouseDay(tz, parcels[i].Stored)
		parcels[i].Days = int(to.Sub(parcels[i].Stored).Hours() / 24)
		days[i] = parcels[i].Days
	}
	n := pricing.StorageDays(days, set.FreeDays)
	if n == 0 || set.PerDay == 0 {
		return nil
	}
	return &feeLine{Kind: "storage", Name: fmt.Sprintf("仓储超期费（共 %d 天）", n),
		NameEn: fmt.Sprintf("Storage past the free days (%d days)", n), Unit: set.PerDay, Qty: n,
		Calc: map[string]any{"free_days": set.FreeDays, "per_day": set.PerDay, "to": to.Format("2006-01-02"), "parcels": parcels}}
}

// insuranceLine is the insurance of the declared value (JY8), nil when not insured.
func insuranceLine(set ParcelSettings, snap lineSnap, insure bool, declaredCny int64) (*feeLine, error) {
	if !insure {
		return nil, nil
	}
	if snap.InsureBP == 0 || set.CnyRate == 0 {
		return nil, Err(http.StatusUnprocessableEntity, "NO_INSURANCE", "this line does not insure")
	}
	declared, err := pricing.Convert(declaredCny, set.CnyRate)
	if err != nil {
		return nil, err
	}
	fee, err := pricing.Insurance(declared, snap.InsureBP, snap.InsureMin)
	if err != nil {
		return nil, err
	}
	return &feeLine{Kind: "insurance", Name: "保价费", NameEn: "Insurance", Unit: fee, Qty: 1,
		Calc: map[string]any{"declared_cny": declaredCny, "cny_rate": set.CnyRate, "declared": declared, "bp": snap.InsureBP,
			"min": snap.InsureMin}}, nil
}

// parcelFeeItem is the store's hidden item parcel fee lines are lines of.
func parcelFeeItem(ctx context.Context, tx pgx.Tx, branchID int64) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `SELECT id FROM menu_items WHERE branch_id=$1 AND kind='fee' AND name='集运费用' ORDER BY id LIMIT 1`,
		branchID).Scan(&id)
	if err == nil || !isNoRows(err) {
		return id, err
	}
	var cat int64
	if err := tx.QueryRow(ctx, `INSERT INTO menu_categories (branch_id, name, name_en, sort, archived)
		VALUES ($1, '集运费用', 'Parcel fees', 9999, true) RETURNING id`, branchID).Scan(&cat); err != nil {
		return 0, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO menu_items (branch_id, category_id, name, name_en, price, published, archived, kind,
		needs_prep, delivery_available, pickup_available, dine_in_available, staff_need)
		VALUES ($1, $2, '集运费用', 'Parcel fees', 0, false, true, 'fee', false, false, false, false, 0) RETURNING id`, branchID, cat).Scan(&id)
	return id, err
}

// writeFeeLines replaces the shipment's fee lines of kinds with lines.
func writeFeeLines(ctx context.Context, tx pgx.Tx, branchID, orderID int64, kinds []string, lines []feeLine) error {
	if _, err := tx.Exec(ctx, `DELETE FROM order_items WHERE order_id=$1 AND fee_kind = ANY($2)`, orderID, kinds); err != nil {
		return err
	}
	if len(lines) == 0 {
		return nil
	}
	item, err := parcelFeeItem(ctx, tx, branchID)
	if err != nil {
		return err
	}
	var batch int64
	if err := tx.QueryRow(ctx, `SELECT id FROM order_batches WHERE order_id=$1 ORDER BY seq LIMIT 1`, orderID).Scan(&batch); err != nil {
		return err
	}
	for _, l := range lines {
		calc, _ := json.Marshal(l.Calc)
		if _, err := tx.Exec(ctx, `INSERT INTO order_items (order_id, branch_id, batch_id, item_id, name, name_en, unit_price, qty,
			line_total, needs_prep, prep_status, line_kind, fee_kind, fee_calc)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,false,'ready','fee',$10,$11)`, orderID, branchID, batch, item, l.Name, l.NameEn,
			l.Unit, l.Qty, l.total(), l.Kind, calc); err != nil {
			return wrap("insert fee line", err)
		}
	}
	return nil
}

// shipmentParcels reads a shipment's parcels for storage.
func shipmentParcels(ctx context.Context, q Querier, orderID int64) ([]storedParcel, error) {
	rows, err := q.Query(ctx, `SELECT id, stored_at FROM parcels WHERE shipment_id=$1 ORDER BY id`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []storedParcel{}
	for rows.Next() {
		var p storedParcel
		if err := rows.Scan(&p.ID, &p.Stored); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// shipmentBoxes reads a shipment's boxes as measured.
func shipmentBoxes(ctx context.Context, q Querier, orderID int64) ([]pricing.Box, error) {
	rows, err := q.Query(ctx, `SELECT weight_g, l, w, h FROM parcel_boxes WHERE order_id=$1 ORDER BY no`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []pricing.Box{}
	for rows.Next() {
		var b pricing.Box
		if err := rows.Scan(&b.WeightG, &b.L, &b.W, &b.H); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// writeBoxes keeps the boxes as charged on a line.
func writeBoxes(ctx context.Context, tx pgx.Tx, orderID int64, boxes []pricing.Box, r pricing.FreightResult) error {
	for i, b := range boxes {
		c := r.Boxes[i]
		if _, err := tx.Exec(ctx, `INSERT INTO parcel_boxes (order_id, no, weight_g, l, w, h, volume_g, charge_g, over)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
			ON CONFLICT (order_id, no) DO UPDATE SET weight_g=EXCLUDED.weight_g, l=EXCLUDED.l, w=EXCLUDED.w, h=EXCLUDED.h,
				volume_g=EXCLUDED.volume_g, charge_g=EXCLUDED.charge_g, over=EXCLUDED.over`,
			orderID, i+1, b.WeightG, b.L, b.W, b.H, c.VolumeG, c.ChargeG, c.Over); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `DELETE FROM parcel_boxes WHERE order_id=$1 AND no > $2`, orderID, len(boxes))
	return err
}

// ---- packing and the quote ----

// PackInput is the boxes the warehouse packed a shipment into (§5.4) and
// the extras it did.
type PackInput struct {
	Boxes []pricing.Box `json:"boxes"`
	// Done are the ids of the extras done; what was asked for and not done
	// is not charged.
	Done            []int64 `json:"done"`
	ExpectedVersion int     `json:"expected_version"`
}

// PackShipment packs a shipment and quotes it: its fee lines are written,
// it is priced and the customer is told. Packing again (a box weighed
// wrong) quotes again, until the customer paid.
func (a *App) PackShipment(ctx context.Context, branchID, orderID int64, in PackInput, actor Actor) (*Order, error) {
	if len(in.Boxes) == 0 || len(in.Boxes) > 200 {
		return nil, ErrValidation("enter the boxes")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		o, s, err := lockShipment(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if s.BranchID != branchID {
			return ErrNotFound
		}
		if s.Kind == shipReturn {
			return errReturnOnly
		}
		if o.Acceptance != "accepted" || !(s.Status == "requested" || (s.Status == "quoted" && s.CommittedAt == nil)) {
			return ErrInvalidState("the shipment is paid or gone already")
		}
		if in.ExpectedVersion != 0 && in.ExpectedVersion != o.Version {
			return ErrVersion
		}
		b, err := readBranch(ctx, tx, branchID)
		if err != nil {
			return err
		}
		set, err := parcelSettings(ctx, tx, branchID)
		if err != nil {
			return err
		}
		line, err := lineOf(ctx, tx, branchID, s.LineID)
		if err != nil {
			return err
		}
		w, err := warehouseOf(ctx, tx, branchID, line.WarehouseID)
		if err != nil {
			return err
		}
		snap := snapOf(line)
		lv, err := memberLevel(ctx, tx, &set, s.MemberID)
		if err != nil {
			return err
		}
		fees, r, err := freightLines(snap, in.Boxes, lv)
		if err != nil {
			return err
		}
		for i := range s.Extras {
			s.Extras[i].Done = slices.Contains(in.Done, s.Extras[i].ID)
		}
		ps, err := shipmentParcels(ctx, tx, orderID)
		if err != nil {
			return err
		}
		fees = append(fees, extraLines(s.Extras, len(in.Boxes), len(ps))...)
		if l := storageLine(set, w.Timezone, ps, s.StorageTo); l != nil {
			fees = append(fees, *l)
		}
		ins, err := insuranceLine(set, snap, s.Insure, s.DeclaredCny)
		if err != nil {
			return err
		}
		if ins != nil {
			fees = append(fees, *ins)
		}
		if err := writeBoxes(ctx, tx, orderID, in.Boxes, r); err != nil {
			return err
		}
		if err := writeFeeLines(ctx, tx, branchID, orderID, []string{"freight", "over", "fixed", "extra", "storage", "insurance"}, fees); err != nil {
			return err
		}
		if err := moneyEvent(ctx, tx, "parcel_quote", 0, actor); err != nil {
			return err
		}
		t, err := repriceParcel(ctx, tx, b, orderID, quotePolicy(), true)
		if err != nil {
			return err
		}
		snapJSON, _ := json.Marshal(snap)
		xs, _ := json.Marshal(s.Extras)
		var by *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		if _, err := tx.Exec(ctx, `UPDATE parcel_shipments SET status='quoted', line_snap=$2, extras=$3, quoted_at=now(),
			quote_until=now() + make_interval(days => $4), packed_by=$5, packed_at=now() WHERE order_id=$1`,
			orderID, snapJSON, xs, set.QuoteDays, by); err != nil {
			return err
		}
		if err := parcelEvent(ctx, tx, branchID, "order", orderID, "packed", fmt.Sprintf("%d", len(in.Boxes)), actor); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, orderID, actor, "parcel.packed", map[string]any{"boxes": in.Boxes, "charge_g": r.ChargeG,
			"freight": r.Freight, "done": in.Done, "total": t.Total, "again": s.Status == "quoted"}); err != nil {
			return err
		}
		if err := a.notifyCustomer(ctx, tx, orderID, "parcel_quoted"); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID, OrderID: orderID})
	})
}

// ChangeLine moves a quoted shipment to another line (JY9): the boxes as
// measured, at the new line's prices now; the extras, storage and insurance
// stay; the promotion is chosen again.
func (a *App) ChangeLine(ctx context.Context, orderID, lineID int64, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		o, s, err := lockShipment(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if s.Kind == shipReturn {
			return errReturnOnly
		}
		if o.Acceptance != "accepted" || s.Status != "quoted" || s.CommittedAt != nil {
			return ErrInvalidState("only a quote not yet paid can move to another line")
		}
		if lineID == s.LineID && !s.expired(time.Now()) {
			return nil
		}
		line, err := lineFor(ctx, tx, s, lineID)
		if err != nil {
			return err
		}
		if s.expired(time.Now()) {
			// an expired quote moves by being quoted again on the new line:
			// its line may have closed, which Requote refuses (review 5b80f72
			// B15a-4)
			return a.requote(ctx, tx, s, line, actor)
		}
		boxes, err := shipmentBoxes(ctx, tx, orderID)
		if err != nil {
			return err
		}
		b, err := readBranch(ctx, tx, s.BranchID)
		if err != nil {
			return err
		}
		snap := snapOf(line)
		// the insurance stays as quoted (JY9): the old line's rate in the snapshot
		if s.Snap != nil {
			snap.InsureBP, snap.InsureMin = s.Snap.InsureBP, s.Snap.InsureMin
		}
		lv, err := memberLevel(ctx, tx, nil, s.MemberID)
		if err != nil {
			return err
		}
		fees, r, err := freightLines(snap, boxes, lv)
		if err != nil {
			return err
		}
		if err := writeBoxes(ctx, tx, orderID, boxes, r); err != nil {
			return err
		}
		if err := writeFeeLines(ctx, tx, s.BranchID, orderID, []string{"freight", "over", "fixed"}, fees); err != nil {
			return err
		}
		if err := moneyEvent(ctx, tx, "parcel_line", lineID, actor); err != nil {
			return err
		}
		// the new line first: the promotion is chosen for the line the shipment is
		// on (loadMoney reads it), so one for sea lines only comes with a move to
		// sea and goes with a move to air (JY10; review 5b80f72 B15a-1)
		snapJSON, _ := json.Marshal(snap)
		if _, err := tx.Exec(ctx, `UPDATE parcel_shipments SET line_id=$2, line_snap=$3 WHERE order_id=$1`, orderID, lineID, snapJSON); err != nil {
			return err
		}
		t, err := repriceParcel(ctx, tx, b, orderID, quotePolicy(), true)
		if err != nil {
			return err
		}
		if err := parcelEvent(ctx, tx, s.BranchID, "order", orderID, "note", "line:"+line.Name, actor); err != nil {
			return err
		}
		if err := audit(ctx, tx, s.BranchID, orderID, actor, "parcel.line_changed", map[string]any{"from": s.LineID, "to": lineID,
			"freight": r.Freight, "total": t.Total}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: orderID})
	})
}

// lineFor is line lineID if shipment s may move to it: the store's, open,
// from an open warehouse (review 5b80f72 B15a-17) and the one the boxes
// are at, taking the parcels' goods, insuring them if they are insured, and
// with the receiver's ID when it needs it.
func lineFor(ctx context.Context, tx pgx.Tx, s *shipRow, lineID int64) (*ParcelLine, error) {
	line, err := lineOf(ctx, tx, s.BranchID, lineID)
	if err == ErrNotFound || (err == nil && !line.Active) {
		return nil, ErrValidation("choose one of the store's lines")
	}
	if err != nil {
		return nil, err
	}
	w, err := warehouseOf(ctx, tx, s.BranchID, line.WarehouseID)
	if err != nil {
		return nil, err
	}
	if !w.Active {
		return nil, ErrValidation("choose one of the store's lines")
	}
	if s.Snap != nil {
		old, err := lineOf(ctx, tx, s.BranchID, s.LineID)
		if err != nil {
			return nil, err
		}
		if old.WarehouseID != line.WarehouseID {
			return nil, Err(http.StatusUnprocessableEntity, "OTHER_WAREHOUSE", "the line leaves from another warehouse")
		}
	}
	var kinds []string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(array_agg(DISTINCT goods_type), '{}') FROM parcels WHERE shipment_id=$1`, s.OrderID).Scan(&kinds); err != nil {
		return nil, err
	}
	for _, k := range kinds {
		if !slices.Contains(line.Goods, k) {
			return nil, Err(http.StatusUnprocessableEntity, "LINE_REFUSES_GOODS", "the line does not take one of the parcels' kind of goods")
		}
	}
	if s.Insure && line.InsureBP == 0 {
		return nil, Err(http.StatusUnprocessableEntity, "NO_INSURANCE", "this line does not insure")
	}
	if line.NeedsID {
		var has bool
		if err := tx.QueryRow(ctx, `SELECT id_sealed IS NOT NULL FROM parcel_shipments WHERE order_id=$1`, s.OrderID).Scan(&has); err != nil {
			return nil, err
		}
		if !has {
			return nil, Err(http.StatusUnprocessableEntity, "ID_NEEDED", "this line needs the receiver's ID: cancel and ask again on it")
		}
	}
	return line, nil
}

// Requote quotes an expired quote again (JY9): today's prices of the line
// and the extras, storage counted to today, the promotion chosen again.
// A line closed since is quoted again on another (ChangeLine).
func (a *App) Requote(ctx context.Context, orderID int64, actor Actor) (*Order, error) {
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		o, s, err := lockShipment(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if s.Kind == shipReturn {
			return errReturnOnly
		}
		if o.Acceptance != "accepted" || !s.expired(time.Now()) {
			return ErrInvalidState("only an expired quote is quoted again")
		}
		line, err := lineOf(ctx, tx, s.BranchID, s.LineID)
		if err != nil {
			return err
		}
		if !line.Active {
			return Err(http.StatusConflict, "LINE_CLOSED", "the line is closed: ask the store to choose another")
		}
		// nor from a warehouse closed since, as a line chosen is (lineFor):
		// a new price was worked out and the member asked to pay for boxes
		// a warehouse that sends nothing any more holds (review 21f1e0c
		// B12b…B16-14)
		w, err := warehouseOf(ctx, tx, s.BranchID, line.WarehouseID)
		if err != nil {
			return err
		}
		if !w.Active {
			return Err(http.StatusConflict, "LINE_CLOSED", "the line's warehouse is closed: ask the store to choose another")
		}
		return a.requote(ctx, tx, s, line, actor)
	})
}

// requote quotes shipment s again on line (its own, or the one it moves to).
func (a *App) requote(ctx context.Context, tx pgx.Tx, s *shipRow, line *ParcelLine, actor Actor) error {
	orderID := s.OrderID
	{
		b, err := readBranch(ctx, tx, s.BranchID)
		if err != nil {
			return err
		}
		set, err := parcelSettings(ctx, tx, s.BranchID)
		if err != nil {
			return err
		}
		w, err := warehouseOf(ctx, tx, s.BranchID, line.WarehouseID)
		if err != nil {
			return err
		}
		boxes, err := shipmentBoxes(ctx, tx, orderID)
		if err != nil {
			return err
		}
		snap := snapOf(line)
		lv, err := memberLevel(ctx, tx, nil, s.MemberID)
		if err != nil {
			return err
		}
		fees, r, err := freightLines(snap, boxes, lv)
		if err != nil {
			return err
		}
		// the boxes as charged now: the line's divisor may have changed (B15a-13)
		if err := writeBoxes(ctx, tx, orderID, boxes, r); err != nil {
			return err
		}
		// the extras at their prices today (one the store took away keeps its own)
		all, err := extrasOf(ctx, tx, s.BranchID, false)
		if err != nil {
			return err
		}
		for i, x := range s.Extras {
			if j := slices.IndexFunc(all, func(e *ParcelExtra) bool { return e.ID == x.ID }); j >= 0 && all[j].Active {
				s.Extras[i].Price, s.Extras[i].Name, s.Extras[i].NameEn = all[j].Price, all[j].Name, all[j].NameEn
			}
		}
		ps, err := shipmentParcels(ctx, tx, orderID)
		if err != nil {
			return err
		}
		fees = append(fees, extraLines(s.Extras, len(boxes), len(ps))...)
		to := warehouseDay(w.Timezone, time.Now())
		if l := storageLine(set, w.Timezone, ps, to); l != nil {
			fees = append(fees, *l)
		}
		ins, err := insuranceLine(set, snap, s.Insure, s.DeclaredCny)
		if err != nil {
			return err
		}
		if ins != nil {
			fees = append(fees, *ins)
		}
		if err := writeFeeLines(ctx, tx, s.BranchID, orderID, []string{"freight", "over", "fixed", "extra", "storage", "insurance"}, fees); err != nil {
			return err
		}
		if err := moneyEvent(ctx, tx, "parcel_requote", 0, actor); err != nil {
			return err
		}
		// the line first: the promotion is chosen for the line the shipment
		// is on (B15a-1)
		snapJSON, _ := json.Marshal(snap)
		xs, _ := json.Marshal(s.Extras)
		if _, err := tx.Exec(ctx, `UPDATE parcel_shipments SET line_id=$6, line_snap=$2, extras=$3, storage_to=$4, quoted_at=now(),
			quote_until=now() + make_interval(days => $5) WHERE order_id=$1`, orderID, snapJSON, xs, to, set.QuoteDays, line.ID); err != nil {
			return err
		}
		t, err := repriceParcel(ctx, tx, b, orderID, quotePolicy(), true)
		if err != nil {
			return err
		}
		if line.ID != s.LineID {
			if err := parcelEvent(ctx, tx, s.BranchID, "order", orderID, "note", "line:"+line.Name, actor); err != nil {
				return err
			}
		}
		if err := parcelEvent(ctx, tx, s.BranchID, "order", orderID, "note", "requoted", actor); err != nil {
			return err
		}
		if err := audit(ctx, tx, s.BranchID, orderID, actor, "parcel.requoted", map[string]any{"total": t.Total, "storage_to": to,
			"line": line.ID, "from_line": s.LineID}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: s.BranchID, OrderID: orderID})
	}
}

// CancelShipment cancels a shipment that has not left: its parcels go back
// to the warehouse shelf, a store balance it used gets it all back, a
// promotion and coupons are freed (closeOrder). A customer may withdraw
// only before they paid.
func (a *App) CancelShipment(ctx context.Context, orderID int64, reason string, actor Actor) (*Order, error) {
	reason = strings.TrimSpace(reason)
	if len([]rune(reason)) > 200 {
		return nil, ErrValidation("reason too long")
	}
	return a.command(ctx, orderID, func(tx pgx.Tx, o *lockedOrder) error {
		o, s, err := lockShipment(ctx, tx, orderID)
		if err != nil {
			return err
		}
		if o.Acceptance == "cancelled" {
			return nil
		}
		switch {
		case actor.Type == "customer" && !(s.Status == "requested" || (s.Status == "quoted" && s.CommittedAt == nil)):
			return ErrInvalidState("the shipment is paid already: contact the store to cancel it")
		case s.Status != "requested" && s.Status != "quoted" && s.Status != "ready":
			return ErrInvalidState("the shipment left already")
		case s.BatchID != nil:
			return ErrInvalidState("take the boxes out of the batch first")
		}
		if reason == "" {
			reason = "cancelled"
			if actor.Type == "customer" {
				reason = "customer_cancelled"
			}
		}
		// the parcels go back to the warehouse; one that was to go back to
		// its seller is again what it was, a problem waiting for the
		// customer (the days to decide start again) or a parcel stored
		if _, err := tx.Exec(ctx, `UPDATE parcels SET status = CASE WHEN problem <> '' AND $2 THEN 'problem' ELSE 'stored' END,
			problem_at = CASE WHEN problem <> '' AND $2 THEN now() END, problem_reminded = false, shipment_id=NULL, updated_at=now()
			WHERE shipment_id=$1`, orderID, s.Kind == shipReturn); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE parcel_shipments SET status='cancelled',
			id_sealed=NULL, id_deleted_at = CASE WHEN id_sealed IS NOT NULL THEN now() END WHERE order_id=$1`, orderID); err != nil {
			return err
		}
		if err := parcelEvent(ctx, tx, s.BranchID, "order", orderID, "cancelled", reason, actor); err != nil {
			return err
		}
		return a.closeOrder(ctx, tx, o, "cancelled", reason, actor)
	})
}

// ---- the shipment on its order ----

// ParcelInfo is what a parcel order has more than a goods order.
type ParcelInfo struct {
	// Kind is ship, or return: a parcel going back to its seller (no line,
	// no boxes; ReturnTo is where, ReturnCourier and ReturnTracking how it
	// went).
	Kind           string    `json:"kind"`
	ReturnTo       *ReturnTo `json:"return_to"`
	ReturnCourier  string    `json:"return_courier"`
	ReturnTracking string    `json:"return_tracking"`
	// Status is requested, quoted, ready, departed, arrived, returned or
	// cancelled; Expired says a quote no longer holds.
	Status  string `json:"status"`
	Expired bool   `json:"expired"`
	Mark    string `json:"mark"`
	LineID  int64  `json:"line_id"`
	// Line is the line as quoted (before: as it is now).
	Line        *lineSnap       `json:"line"`
	Point       *ParcelPoint    `json:"point"`
	Extras      []pickedExtra   `json:"extras"`
	Insure      bool            `json:"insure"`
	DeclaredCny int64           `json:"declared_cny"`
	Note        string          `json:"note"`
	RequestedAt time.Time       `json:"requested_at"`
	StorageTo   string          `json:"storage_to"`
	QuotedAt    *time.Time      `json:"quoted_at"`
	QuoteUntil  *time.Time      `json:"quote_until"`
	CommittedAt *time.Time      `json:"committed_at"`
	PayClaim    *ParcelPayClaim `json:"pay_claim"`
	PackedAt    *time.Time      `json:"packed_at"`
	DepartedAt  *time.Time      `json:"departed_at"`
	ArrivedAt   *time.Time      `json:"arrived_at"`
	BatchID     int64           `json:"batch_id"`
	BatchNo     string          `json:"batch_no"`
	PickupCode  string          `json:"pickup_code"`
	LastMile    string          `json:"last_mile"`
	LastMileURL string          `json:"last_mile_url"`
	// TrackStatus and TrackEvents are what the last mile's courier says
	// through 17TRACK (§20; newest first): rejected when the number could
	// not be followed, "" before it is asked after.
	TrackStatus    string            `json:"track_status"`
	TrackEvents    []TrackEvent      `json:"track_events"`
	TrackCheckedAt *time.Time        `json:"track_checked_at"`
	Boxes          []ParcelBox       `json:"boxes"`
	Parcels        []*ParcelView     `json:"parcels"`
	Events         []ParcelEventView `json:"events"`
	COD            bool              `json:"cod"`
	// Claim is the shipment's claim (理赔) being handled or paid, or the
	// last one decided; ClaimOpen says one may be asked for now (the
	// customer's view).
	Claim     *ParcelClaim `json:"claim"`
	ClaimOpen bool         `json:"claim_open"`
	// HasID says the receiver's ID was given for the line (Q18): the
	// store reads it apart (ReceiverIDOf); IDDeleted that it was deleted.
	HasID     bool `json:"has_id"`
	IDDeleted bool `json:"id_deleted"`
	// Level is the number of the member's level in the store now (JY13; 0 none):
	// the next quote's freight is at its price.
	Level int `json:"level"`
	// MemberID is the store's member (for the store only: letting them pay
	// on delivery).
	MemberID     int64 `json:"member_id,omitempty"`
	memberID     int64
	warehouseTZ  string
	lineWarehose int64
}

// ParcelPayClaim is the customer saying they paid by transfer, waiting for
// the store to see the money.
type ParcelPayClaim struct {
	ChannelID int64     `json:"channel_id"`
	Method    string    `json:"method"`
	Ref       string    `json:"ref"`
	Amount    int64     `json:"amount"`
	At        time.Time `json:"at"`
}

// ParcelBox is a packed box.
type ParcelBox struct {
	ID        int64      `json:"id"`
	No        int        `json:"no"`
	Code      string     `json:"code"`
	WeightG   int64      `json:"weight_g"`
	L         int        `json:"l"`
	W         int        `json:"w"`
	H         int        `json:"h"`
	VolumeG   int64      `json:"volume_g"`
	ChargeG   int64      `json:"charge_g"`
	Over      bool       `json:"over"`
	LoadedAt  *time.Time `json:"loaded_at"`
	ArrivedAt *time.Time `json:"arrived_at"`
	Shelf     string     `json:"shelf,omitempty"`
	Photos    []int64    `json:"photos"`
}

// ParcelEventView is a step on the way.
type ParcelEventView struct {
	Node string    `json:"node"`
	At   time.Time `json:"at"`
	Note string    `json:"note"`
}

// boxCode is what a box's label says and its code holds: P-1024-1.
func boxCode(publicNo string, no int) string { return fmt.Sprintf("%s-%d", publicNo, no) }

// ForCustomer leaves out what only the store sees.
func (p *ParcelInfo) ForCustomer() {
	p.MemberID = 0
	for i := range p.Boxes {
		p.Boxes[i].Shelf = ""
	}
	for _, x := range p.Parcels {
		x.forCustomer()
	}
}

// loadParcelInfo puts their shipments on parcel orders.
func loadParcelInfo(ctx context.Context, q Querier, byID map[int64]*Order, ids []int64) error {
	var pids []int64
	for _, id := range ids {
		if byID[id].Kind == KindParcel {
			pids = append(pids, id)
		}
	}
	if len(pids) == 0 {
		return nil
	}
	rows, err := q.Query(ctx, `SELECT s.order_id, s.kind, s.status, s.member_id, COALESCE(s.line_id, 0), s.line_snap, s.point_id,
			s.extras, s.insure, s.declared_cny, s.note, s.requested_at, s.storage_to, s.quoted_at, s.quote_until, s.committed_at, s.pay_claim,
			s.packed_at, s.departed_at, s.arrived_at, COALESCE(s.batch_id, 0), COALESCE(bt.no, ''), s.pickup_code, s.last_mile,
			s.last_mile_url, m.parcel_cod AND COALESCE((b.parcel_settings->>'cod')::boolean, false), COALESCE(w.timezone, 'Asia/Shanghai'),
			COALESCE(w.id, 0), s.return_to, s.return_courier, s.return_tracking, s.id_sealed IS NOT NULL, s.id_deleted_at IS NOT NULL,
			m.parcel_level, s.track_status, s.track_events, s.track_checked_at
		FROM parcel_shipments s JOIN store_members m ON m.id = s.member_id JOIN branches b ON b.id = s.branch_id
		LEFT JOIN parcel_lines l ON l.id = s.line_id
		LEFT JOIN parcel_warehouses w ON w.id = COALESCE(l.warehouse_id,
			(SELECT p.warehouse_id FROM parcels p WHERE p.shipment_id = s.order_id ORDER BY p.id LIMIT 1))
		LEFT JOIN parcel_batches bt ON bt.id = s.batch_id WHERE s.order_id = ANY($1)`, pids)
	if err != nil {
		return err
	}
	byShip := map[int64]*ParcelInfo{}
	var members []int64
	var points []int64
	pointOf := map[int64]int64{}
	for rows.Next() {
		var id int64
		p := &ParcelInfo{Boxes: []ParcelBox{}, Parcels: []*ParcelView{}, Events: []ParcelEventView{}, Extras: []pickedExtra{}}
		var snap, extras, claim, back, track []byte
		var point *int64
		var to time.Time
		if err := rows.Scan(&id, &p.Kind, &p.Status, &p.memberID, &p.LineID, &snap, &point, &extras, &p.Insure, &p.DeclaredCny, &p.Note,
			&p.RequestedAt, &to, &p.QuotedAt, &p.QuoteUntil, &p.CommittedAt, &claim, &p.PackedAt, &p.DepartedAt, &p.ArrivedAt,
			&p.BatchID, &p.BatchNo, &p.PickupCode, &p.LastMile, &p.LastMileURL, &p.COD, &p.warehouseTZ, &p.lineWarehose,
			&back, &p.ReturnCourier, &p.ReturnTracking, &p.HasID, &p.IDDeleted, &p.Level, &p.TrackStatus, &track, &p.TrackCheckedAt); err != nil {
			rows.Close()
			return err
		}
		p.TrackEvents = []TrackEvent{}
		_ = json.Unmarshal(track, &p.TrackEvents)
		if len(back) > 0 {
			p.ReturnTo = &ReturnTo{}
			_ = json.Unmarshal(back, p.ReturnTo)
			p.COD = false
		}
		p.StorageTo = to.Format("2006-01-02")
		if len(snap) > 0 {
			p.Line = &lineSnap{}
			_ = json.Unmarshal(snap, p.Line)
		}
		_ = json.Unmarshal(extras, &p.Extras)
		if len(claim) > 0 && string(claim) != "null" {
			p.PayClaim = &ParcelPayClaim{}
			_ = json.Unmarshal(claim, p.PayClaim)
		}
		p.Expired = p.Status == "quoted" && p.CommittedAt == nil && p.QuoteUntil != nil && time.Now().After(*p.QuoteUntil)
		if point != nil {
			points = append(points, *point)
			pointOf[id] = *point
		}
		p.MemberID = p.memberID
		byShip[id] = p
		members = append(members, p.memberID)
		byID[id].Parcel = p
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	marks, err := marksOf(ctx, q, members)
	if err != nil {
		return err
	}
	for id, p := range byShip {
		p.Mark = marks[p.memberID]
		if p.Line == nil && p.LineID != 0 {
			// not quoted yet: the line as it is now
			var plan []byte
			l := &lineSnap{LineID: p.LineID}
			if err := q.QueryRow(ctx, `SELECT version, name, name_en, mode, days_min, days_max, tax_included, customs, plan,
				fixed_fee, fixed_name, insure_bp, insure_min, lost_times FROM parcel_lines WHERE id=$1`, p.LineID).Scan(&l.Version,
				&l.Name, &l.NameEn, &l.Mode, &l.DaysMin, &l.DaysMax, &l.TaxIncluded, &l.Customs, &plan, &l.FixedFee, &l.FixedName,
				&l.InsureBP, &l.InsureMin, &l.LostTimes); err != nil {
				return err
			}
			_ = json.Unmarshal(plan, &l.Plan)
			p.Line = l
		}
		_ = id
	}
	if len(points) > 0 {
		prow, err := q.Query(ctx, `SELECT `+pointCols+` FROM parcel_points WHERE id = ANY($1)`, points)
		if err != nil {
			return err
		}
		pts := map[int64]*ParcelPoint{}
		for prow.Next() {
			pt, err := scanPoint(prow)
			if err != nil {
				prow.Close()
				return err
			}
			pts[pt.ID] = pt
		}
		prow.Close()
		for id, pid := range pointOf {
			byShip[id].Point = pts[pid]
		}
	}
	brow, err := q.Query(ctx, `SELECT x.order_id, x.id, x.no, x.weight_g, x.l, x.w, x.h, x.volume_g, x.charge_g, x.over, x.loaded_at,
			x.arrived_at, x.shelf, COALESCE((SELECT array_agg(f.id ORDER BY f.id) FROM parcel_photos f WHERE f.box_id = x.id), '{}')
		FROM parcel_boxes x WHERE x.order_id = ANY($1) ORDER BY x.order_id, x.no`, pids)
	if err != nil {
		return err
	}
	for brow.Next() {
		var id int64
		var x ParcelBox
		if err := brow.Scan(&id, &x.ID, &x.No, &x.WeightG, &x.L, &x.W, &x.H, &x.VolumeG, &x.ChargeG, &x.Over, &x.LoadedAt,
			&x.ArrivedAt, &x.Shelf, &x.Photos); err != nil {
			brow.Close()
			return err
		}
		x.Code = boxCode(byID[id].PublicNo, x.No)
		byShip[id].Boxes = append(byShip[id].Boxes, x)
	}
	brow.Close()
	if err := brow.Err(); err != nil {
		return err
	}
	// each order's parcels (the branch is the same for all of a page)
	for id, p := range byShip {
		ps, err := queryParcels(ctx, q, byID[id].BranchID, `p.shipment_id=$1 ORDER BY p.id`, id)
		if err != nil {
			return err
		}
		p.Parcels = ps
	}
	erow, err := q.Query(ctx, `SELECT e.order_id, e.node, e.at, e.note FROM parcel_events e WHERE e.order_id = ANY($1)
		UNION ALL
		-- the batch's steps written once the shipment left with it, at the
		-- time they say even if before it left (review 5b80f72 B15a-6)
		SELECT s.order_id, e.node, e.at, e.note FROM parcel_events e JOIN parcel_shipments s ON s.batch_id = e.batch_id
		WHERE s.order_id = ANY($1) AND s.departed_at IS NOT NULL AND e.created_at >= s.departed_at - interval '1 minute'
		ORDER BY 3, 2`, pids)
	if err != nil {
		return err
	}
	defer erow.Close()
	for erow.Next() {
		var id int64
		var e ParcelEventView
		if err := erow.Scan(&id, &e.Node, &e.At, &e.Note); err != nil {
			return err
		}
		byShip[id].Events = append(byShip[id].Events, e)
	}
	if err := erow.Err(); err != nil {
		return err
	}
	erow.Close()
	return loadClaims(ctx, q, byID, byShip)
}

// parcelDisplay is a parcel order's single status for the pages.
func parcelDisplay(o *Order) string {
	p := o.Parcel
	if c := p.Claim; c != nil && c.Kind == "lost" && c.Status == "paid" {
		return "parcel_lost"
	}
	return parcelStatus(o.AcceptanceStatus, o.FulfillmentStatus, p.Status, p.PayClaim != nil, p.Expired)
}

// parcelStatus is a parcel order's state as its pages show it, from the
// order's and the shipment's (claimed: a transfer waits for the store).
func parcelStatus(acceptance, fulfillment, ship string, claimed, expired bool) string {
	switch {
	case acceptance == "cancelled" || ship == "cancelled":
		return "cancelled"
	case ship == "returned":
		return "parcel_returned"
	case fulfillment == "picked_up" || fulfillment == "delivered":
		return "parcel_done"
	case fulfillment == "out_for_delivery" || fulfillment == "arrived":
		return "parcel_delivering"
	case fulfillment == "awaiting_pickup":
		return "parcel_at_point"
	case fulfillment == "awaiting_handoff":
		return "parcel_arrived"
	case ship == "departed":
		return "parcel_transit"
	case ship == "ready":
		return "parcel_ready"
	case ship == "quoted" && claimed:
		return "parcel_checking"
	case expired:
		return "parcel_expired"
	case ship == "quoted":
		return "parcel_quoted"
	}
	return "parcel_requested"
}

// rateText is a level's rate as Chinese 折: 9500 → 95, 9750 → 97.5, 9000 → 9.
func rateText(bp int) string {
	if bp%1000 == 0 {
		return strconv.Itoa(bp / 1000)
	}
	return strconv.FormatFloat(float64(bp)/100, 'f', -1, 64)
}

// memberLevel is the level a member is on in their store now (JY13), nil for
// none; set is the store's settings when already read.
func memberLevel(ctx context.Context, q Querier, set *ParcelSettings, memberID int64) (*ParcelLevel, error) {
	var n int
	var branchID int64
	if err := q.QueryRow(ctx, `SELECT parcel_level, branch_id FROM store_members WHERE id=$1`, memberID).Scan(&n, &branchID); err != nil {
		if isNoRows(err) {
			return nil, nil
		}
		return nil, err
	}
	if n == 0 {
		return nil, nil
	}
	if set == nil {
		s, err := parcelSettings(ctx, q, branchID)
		if err != nil {
			return nil, err
		}
		set = &s
	}
	return set.level(n), nil
}
